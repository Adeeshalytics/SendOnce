package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Adeeshalytics/SendOnce/gateway"
)

type result struct {
	seed     uint64
	keys     bool
	final    gateway.Action
	charges  int
	problems []string
	trace    []string
}

func (w *world) submit(k *worker, payload string) {
	w.logf("n8n submits %s", payload)
	if _, err := k.Submit(context.Background(), gateway.Request{Caller: "n8n", Provider: "sim", Name: "charge",
		BusinessKey: "order-1", Payload: []byte(payload)}); err != nil {
		w.logf("submit: %v", err)
	}
}

func (w *world) recover(k *worker) {
	if _, err := k.Recover(context.Background()); err != nil {
		w.logf("recover: %v", err)
	}
}

// current returns the saved action. It is empty if every save crashed.
func (w *world) current() gateway.Action {
	a, err := w.store.Get(context.Background(), w.action)
	if err != nil && !errors.Is(err, gateway.ErrNotFound) {
		panic(err) // the harness itself is broken, so no result can be trusted
	}
	return a
}

func (w *world) release(k *worker, confirm bool) {
	if _, err := k.Release(context.Background(), w.action, "human", "simulated decision", confirm); err != nil {
		w.logf("release refused: %v", err)
		return
	}
	w.logf("human RELEASES (risk confirmed: %v)", confirm)
}

func (w *world) confirm(k *worker) {
	if _, err := k.Confirm(context.Background(), w.action, "human", "found the charge"); err != nil {
		w.logf("confirm refused: %v", err)
		return
	}
	w.logf("human CONFIRMS that it happened")
}

// event does one random thing that can happen in real life.
func (w *world) event(k *worker) {
	switch n := w.rng.IntN(20); {
	case n < 7:
		w.submit(k, `{"amount":1}`)
	case n < 8:
		w.submit(k, `{"amount":2}`)
	case n < 13:
		w.recover(k)
	case n < 17:
		w.advance(time.Duration(w.rng.Int64N(int64(90 * time.Second))))
	case n < 19:
		w.advance(time.Duration(w.rng.Int64N(int64(8 * time.Hour))))
	default:
		if w.action != "" {
			if w.rng.IntN(2) == 0 && len(w.charges) > 0 {
				w.confirm(k) // the person found the charge
			} else {
				w.release(k, w.rng.IntN(2) == 0)
			}
		}
	}
}

// simulate runs one seed from start to finish and checks the outcome.
func simulate(seed uint64, store gateway.Store, bug string) result {
	w := newWorld(seed, store, bug)
	k := w.newWorker()
	if w.rng.IntN(4) == 0 { // some workers freeze between the lease check and the send
		w.onPause = func() {
			until := w.now.Add(time.Duration(w.rng.Int64N(int64(maxLate))))
			other := w.newWorker()
			for i := w.rng.IntN(6); i > 0 && w.now.Before(until); i-- {
				w.advance(min(until.Sub(w.now), time.Duration(w.rng.Int64N(int64(time.Hour)))))
				if other.dead {
					other = w.newWorker()
				}
				if w.rng.IntN(3) == 0 {
					w.submit(other, `{"amount":1}`)
				} else {
					w.recover(other)
				}
			}
		}
	}

	w.submit(k, `{"amount":1}`)
	for i := 5 + w.rng.IntN(20); i > 0; i-- {
		if k.dead {
			w.logf("worker restarts")
			k = w.newWorker()
		}
		w.event(k)
	}

	// Let everything finish: no new faults, but time passes and recovery runs.
	w.calm, w.onPause = true, nil
	k = w.newWorker()
	for range 12 {
		w.advance(time.Hour)
		w.recover(k)
	}

	r := result{seed: seed, keys: w.keys, final: w.current(), charges: len(w.charges), trace: w.trace}
	r.problems = check(r.final, r.charges, r.keys)
	return r
}

// check compares what the gateway claims with what the provider really did.
func check(a gateway.Action, charges int, keys bool) (problems []string) {
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	// With provider keys, only a release that accepted the risk may add a charge.
	allowed := 1
	for _, r := range a.Releases {
		if !keys || r.RiskAccepted {
			allowed++
		}
	}
	if charges > allowed {
		bad("%d charges, at most %d allowed after %d human releases", charges, allowed, len(a.Releases))
	}
	switch {
	case a.State == "" && charges > 0:
		bad("charged without a record")
	case a.State == gateway.Pending || a.State == gateway.Sending:
		bad("stuck in %s", a.State)
	case a.State == gateway.Succeeded && charges == 0:
		bad("SUCCEEDED but nothing was charged")
	case a.State == gateway.Failed && a.Reason != gateway.ReleasedByHuman && charges > 0 && len(a.Releases) == 0:
		bad("FAILED/%s but %d charged", a.Reason, charges)
	}
	return problems
}
