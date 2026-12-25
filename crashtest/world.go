// Command crashtest runs the real gateway engine against simulated crashes,
// pauses and network failures. A seed fully decides a run, so any failure can be
// replayed.
package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/Adeeshalytics/SendOnce/gateway"
)

const (
	keyLifetime = 24 * time.Hour // when the simulated provider forgets a key
	maxLate     = 3 * time.Hour  // longest simulated pause or network delay
)

var errCrashed = errors.New("simulated crash")

// world is everything outside the gateway: the clock, the provider and the
// workers that run the engine.
type world struct {
	rng    *rand.Rand
	now    time.Time
	store  gateway.Store
	keys   bool // the provider supports idempotency keys
	bug    string
	calm   bool // no new faults, used to let a run finish
	trace  []string
	action string // ID of the action under test

	charges []string             // key of every real charge
	seen    map[string]time.Time // provider's memory of keys
	late    []delivery           // requests still on their way

	// onPause runs while a worker is frozen just before its request leaves.
	onPause func()
	paused  bool // only one pause at a time
}

type delivery struct {
	at  time.Time
	key string
}

func newWorld(seed uint64, store gateway.Store, bug string) *world {
	rng := rand.New(rand.NewPCG(seed, 0))
	return &world{rng: rng, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), store: store,
		keys: rng.IntN(2) == 0, bug: bug, seen: map[string]time.Time{}}
}

func (w *world) logf(format string, args ...any) {
	w.trace = append(w.trace, w.now.Format("02 15:04:05 ")+fmt.Sprintf(format, args...))
}

// advance moves time forward and delivers late requests on the way.
func (w *world) advance(d time.Duration) {
	end := w.now.Add(d)
	var waiting []delivery
	for _, l := range w.late {
		if l.at.After(end) {
			waiting = append(waiting, l)
			continue
		}
		if l.at.After(w.now) {
			w.now = l.at
		}
		w.logf("late request arrives")
		w.charge(l.key)
	}
	w.late = waiting
	w.now = end
}

// charge is the provider doing its job. It ignores a key it still remembers.
func (w *world) charge(key string) {
	if at, ok := w.seen[key]; w.keys && ok && w.now.Before(at.Add(keyLifetime)) {
		w.logf("provider: repeated key, no new charge")
		return
	}
	w.seen[key] = w.now
	w.charges = append(w.charges, key)
	w.logf("provider: CHARGED (total %d)", len(w.charges))
}

// worker is one gateway process. After a crash every call it makes fails.
type worker struct {
	*gateway.Engine
	w       *world
	dead    bool
	crashIn int // operations left before it crashes; negative means never
}

func (w *world) newWorker() *worker {
	k := &worker{w: w, crashIn: -1}
	if !w.calm && w.rng.IntN(3) == 0 {
		k.crashIn = w.rng.IntN(6)
	}
	var s gateway.Store = &workerStore{k}
	var p gateway.Provider = &workerProvider{k}
	switch w.bug {
	case bugResend:
		s = resendBug{s, w}
	case bugTimeout:
		p = timeoutBug{p}
	}
	e, err := gateway.NewEngine(s, map[string]gateway.Provider{"sim": p}, gateway.DefaultConfig(),
		func() time.Time { return w.now })
	if err != nil {
		panic(err)
	}
	k.Engine = e
	return k
}

// step counts one operation. before means the process dies before it happens,
// after means it dies once it has happened.
func (k *worker) step() (before, after bool) {
	if k.dead {
		return true, true
	}
	if k.crashIn < 0 {
		return false, false
	}
	k.crashIn--
	if k.crashIn >= 0 {
		return false, false
	}
	k.dead = true
	k.w.logf("worker CRASHES")
	early := k.w.rng.IntN(2) == 0
	return early, !early
}

type workerStore struct{ k *worker }

func (s *workerStore) Update(ctx context.Context, id string, fn func(gateway.Action, bool) (gateway.Action, error)) (gateway.Action, error) {
	s.k.w.action = id // known even if this very save crashes
	before, after := s.k.step()
	if before {
		return gateway.Action{}, errCrashed
	}
	a, err := s.k.w.store.Update(ctx, id, fn)
	if err == nil {
		s.k.w.logf("saved %s %s (attempt %d, lease %d) %s", a.State, a.Reason, a.Attempt, a.LeaseVersion, a.Detail)
	}
	if after {
		return gateway.Action{}, errCrashed
	}
	return a, err
}

func (s *workerStore) Get(ctx context.Context, id string) (gateway.Action, error) {
	if s.k.dead {
		return gateway.Action{}, errCrashed
	}
	return s.k.w.store.Get(ctx, id)
}

func (s *workerStore) ListState(ctx context.Context, st gateway.State, n int) ([]gateway.Action, error) {
	if s.k.dead {
		return nil, errCrashed
	}
	return s.k.w.store.ListState(ctx, st, n)
}

func (s *workerStore) ListDue(ctx context.Context, now time.Time, n int) ([]gateway.Action, error) {
	if s.k.dead {
		return nil, errCrashed
	}
	return s.k.w.store.ListDue(ctx, now, n)
}

type workerProvider struct{ k *worker }

func (p *workerProvider) Policy() gateway.Policy {
	if !p.k.w.keys {
		return gateway.Policy{}
	}
	return gateway.Policy{SupportsKeys: true, ResendWindow: 20 * time.Hour}
}

func (p *workerProvider) Lookup(_ context.Context, key string) (string, bool, error) {
	w := p.k.w
	if p.k.dead {
		return "", false, errCrashed
	}
	for _, c := range w.charges {
		if c == key {
			return `{"found":true}`, true, nil
		}
	}
	return "", false, nil
}

func (p *workerProvider) Send(_ context.Context, key, _ string) gateway.SendResult {
	w := p.k.w
	before, after := p.k.step()
	if before {
		return gateway.SendResult{}
	}
	if w.onPause != nil && !w.paused {
		w.paused = true
		w.logf("worker PAUSES before sending")
		w.onPause()
		w.logf("worker WAKES and sends")
		w.paused = false
	}
	r := w.deliver(key)
	if after {
		return gateway.SendResult{} // the reply reached a dead process
	}
	return r
}

// deliver picks what the network and the provider do with one request.
func (w *world) deliver(key string) gateway.SendResult {
	unknown := func(d string) gateway.SendResult { w.logf("network: %s", d); return gateway.SendResult{Detail: d} }
	fate := w.rng.IntN(10)
	if w.calm {
		fate = 9
	}
	switch fate {
	case 0:
		w.logf("network: could not connect")
		return gateway.SendResult{Outcome: gateway.OutcomeNotSent, Detail: "could not connect"}
	case 1:
		if _, ok := w.seen[key]; !ok { // a provider that saw the key repeats its first answer
			w.logf("provider: rejected")
			return gateway.SendResult{Outcome: gateway.OutcomeRejected, Detail: "rejected"}
		}
	case 2:
		return unknown("request lost")
	case 3:
		w.charge(key)
		return unknown("reply lost")
	case 4:
		return unknown("500 before charging")
	case 5:
		w.charge(key)
		return unknown("500 after charging")
	case 6:
		w.late = append(w.late, delivery{w.now.Add(time.Duration(w.rng.Int64N(int64(maxLate)))), key})
		return unknown("request delayed")
	}
	w.charge(key)
	return gateway.SendResult{Outcome: gateway.OutcomeSucceeded, Result: `{"ok":true}`, Detail: "charged"}
}

// Planted bugs. The checker must catch both.
const (
	bugResend  = "resend-expired"     // treats an expired SENDING as if nothing was sent
	bugTimeout = "timeout-is-failure" // reports a lost reply as "never sent"
)

type resendBug struct {
	gateway.Store
	w *world
}

func (b resendBug) spoil(a gateway.Action) gateway.Action {
	if a.State == gateway.Sending && !b.w.now.Before(a.LeaseUntil) {
		a.State, a.FirstSendAt = gateway.Pending, time.Time{}
	}
	return a
}

func (b resendBug) Update(ctx context.Context, id string, fn func(gateway.Action, bool) (gateway.Action, error)) (gateway.Action, error) {
	return b.Store.Update(ctx, id, func(a gateway.Action, ok bool) (gateway.Action, error) { return fn(b.spoil(a), ok) })
}

func (b resendBug) ListDue(ctx context.Context, now time.Time, n int) ([]gateway.Action, error) {
	as, err := b.Store.ListDue(ctx, now, n)
	for i := range as {
		as[i] = b.spoil(as[i])
	}
	return as, err
}

type timeoutBug struct{ gateway.Provider }

func (b timeoutBug) Send(ctx context.Context, key, payload string) gateway.SendResult {
	r := b.Provider.Send(ctx, key, payload)
	if r.Outcome == gateway.OutcomeUnknown {
		r.Outcome = gateway.OutcomeNotSent
	}
	return r
}
