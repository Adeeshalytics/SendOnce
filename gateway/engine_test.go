package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// stub is a provider whose answers are set by the test.
type stub struct {
	policy Policy
	send   func(ctx context.Context) SendResult
	found  bool

	mu   sync.Mutex
	keys []string // the key of every send
}

func (s *stub) Policy() Policy { return s.policy }
func (s *stub) Send(ctx context.Context, key, _ string) SendResult {
	s.mu.Lock()
	s.keys = append(s.keys, key)
	s.mu.Unlock()
	return s.send(ctx)
}
func (s *stub) Lookup(context.Context, string) (string, bool, error) {
	return `{"id":"x"}`, s.found, nil
}
func (s *stub) sends() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.keys) }

func always(r SendResult) func(context.Context) SendResult {
	return func(context.Context) SendResult { return r }
}

var (
	ok       = SendResult{Outcome: OutcomeSucceeded, Result: `{"id":"x"}`}
	lost     = SendResult{Outcome: OutcomeUnknown, Detail: "no reply after sending"}
	declined = SendResult{Outcome: OutcomeRejected}
	unsent   = SendResult{Outcome: OutcomeNotSent}
	withKeys = Policy{SupportsKeys: true, ResendWindow: 20 * time.Hour}
	noKeys   = Policy{}
)

type fixture struct {
	*Engine
	t     *testing.T
	clock *clock
	p     *stub
}

func setup(t *testing.T, policy Policy, r SendResult) *fixture {
	t.Helper()
	c := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	p := &stub{policy: policy, send: always(r)}
	e, err := NewEngine(NewMemStore(), map[string]Provider{"p": p}, DefaultConfig(), c.now)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{Engine: e, t: t, clock: c, p: p}
}

func request(payload string) Request {
	return Request{Caller: "n8n", Provider: "p", Name: "charge", BusinessKey: "order-1", Payload: []byte(payload)}
}

func (f *fixture) submit() Action {
	f.t.Helper()
	a, err := f.Submit(context.Background(), request(`{"amount":1}`))
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *fixture) recover() Action {
	f.t.Helper()
	if _, err := f.Recover(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	a, err := f.store.Get(context.Background(), actionID("n8n", "p", "charge", "order-1"))
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *fixture) want(a Action, s State, r Reason, sends int) {
	f.t.Helper()
	if a.State != s || a.Reason != r {
		f.t.Fatalf("state = %s/%s (%s), want %s/%s", a.State, a.Reason, a.Detail, s, r)
	}
	if n := f.p.sends(); n != sends {
		f.t.Fatalf("sends = %d, want %d", n, sends)
	}
}

func TestRepeatReturnsSavedResult(t *testing.T) {
	f := setup(t, withKeys, ok)
	f.want(f.submit(), Succeeded, "", 1)
	f.want(f.submit(), Succeeded, "", 1)
	// Same payload written differently is still the same payload.
	a, err := f.Submit(context.Background(), request("{ \"amount\" : 1 }"))
	if err != nil {
		t.Fatal(err)
	}
	f.want(a, Succeeded, "", 1)
}

func TestChangedPayload(t *testing.T) {
	for _, tt := range []struct {
		first   SendResult
		wantErr error
	}{{ok, ErrPayloadConflict}, {lost, ErrPayloadConflict}, {unsent, ErrPayloadConflict}, {declined, nil}} {
		f := setup(t, withKeys, tt.first)
		f.submit()
		if _, err := f.Submit(context.Background(), request(`{"amount":2}`)); !errors.Is(err, tt.wantErr) {
			t.Errorf("after outcome %d: err = %v, want %v", tt.first.Outcome, err, tt.wantErr)
		}
	}
}

func TestProviderKeyAfterFailure(t *testing.T) {
	for _, tt := range []struct {
		first  SendResult
		newKey bool
	}{{unsent, false}, {declined, true}} {
		f := setup(t, withKeys, tt.first)
		f.submit()
		f.p.send = always(ok)
		f.clock.add(48 * time.Hour) // the deadline must not block either case
		f.want(f.submit(), Succeeded, "", 2)
		if got := f.p.keys[0] != f.p.keys[1]; got != tt.newKey {
			t.Errorf("outcome %d: new key = %v, want %v", tt.first.Outcome, got, tt.newKey)
		}
	}
}

func TestConcurrentCallsSendOnce(t *testing.T) {
	f := setup(t, noKeys, ok)
	release := make(chan struct{})
	f.p.send = func(context.Context) SendResult { <-release; return ok }
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { f.submit() })
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	f.want(f.submit(), Succeeded, "", 1)
}

func TestCallerDisconnectDoesNotCancelTheSend(t *testing.T) {
	f := setup(t, noKeys, ok)
	sending, finish := make(chan struct{}), make(chan struct{})
	var sendErr error
	f.p.send = func(ctx context.Context) SendResult {
		close(sending)
		<-finish
		sendErr = ctx.Err()
		return ok
	}
	ctx, hangUp := context.WithCancel(context.Background())
	returned := make(chan struct{})
	go func() { defer close(returned); _, _ = f.Submit(ctx, request(`{"amount":1}`)) }()
	<-sending
	hangUp()
	<-returned
	close(finish)
	for range 100 {
		if f.submit().State == Succeeded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.want(f.submit(), Succeeded, "", 1)
	if sendErr != nil {
		t.Errorf("the provider call was cancelled: %v", sendErr)
	}
}

func TestUnknownWithKeysIsResentWithTheSameKey(t *testing.T) {
	f := setup(t, withKeys, lost)
	f.want(f.submit(), Unknown, "", 1)
	f.want(f.submit(), Unknown, "", 1) // a repeat call never sends
	f.p.send = always(ok)
	f.clock.add(time.Minute)
	f.want(f.recover(), Succeeded, "", 2)
	if f.p.keys[0] != f.p.keys[1] {
		t.Errorf("keys differ: %v", f.p.keys)
	}
}

func TestResendFailureDoesNotHideAnEarlierSend(t *testing.T) {
	for _, r := range []SendResult{unsent, declined} {
		f := setup(t, withKeys, lost)
		f.submit()
		f.p.send = always(r)
		f.clock.add(time.Minute)
		f.want(f.recover(), Unknown, "", 2)
	}
}

func TestNoResendAfterDeadline(t *testing.T) {
	f := setup(t, withKeys, lost)
	f.submit()
	f.clock.add(20 * time.Hour)
	a := f.recover()
	f.want(a, Unknown, "", 1)
	if a.NotFoundAt.IsZero() {
		t.Error("the lookup should be kept as evidence")
	}
	_, err := f.Release(context.Background(), a.ID, "ana", "checked the dashboard", false)
	if !errors.Is(err, ErrNeedsConfirm) {
		t.Fatalf("err = %v, want ErrNeedsConfirm", err)
	}
	a, err = f.Release(context.Background(), a.ID, "ana", "checked the dashboard", true)
	if err != nil {
		t.Fatal(err)
	}
	f.want(a, Failed, ReleasedByHuman, 1)
	if r := a.Releases[0]; r.By != "ana" || r.Why == "" || r.At.IsZero() || !r.RiskAccepted {
		t.Errorf("release record is incomplete: %+v", r)
	}
	f.p.send = always(ok)
	f.want(f.submit(), Succeeded, "", 2)
}

func TestReleaseThenDeadlineNeedsAHumanAgain(t *testing.T) {
	f := setup(t, withKeys, lost)
	a := f.submit()
	f.clock.add(2 * time.Minute)
	if _, err := f.Release(context.Background(), a.ID, "ana", "not on the dashboard", false); err != nil {
		t.Fatal(err)
	}
	f.clock.add(20 * time.Hour)
	f.want(f.submit(), Unknown, "", 1)
}

func TestNoKeysIsLookedUpAndNeverResent(t *testing.T) {
	f := setup(t, noKeys, lost)
	a := f.submit()
	if _, err := f.Release(context.Background(), a.ID, "ana", "why", true); !errors.Is(err, ErrTooEarly) {
		t.Fatalf("err = %v, want ErrTooEarly", err)
	}
	f.clock.add(10 * time.Second)
	if a := f.recover(); !a.NotFoundAt.IsZero() {
		t.Error("not found counted as evidence before the safety margin")
	}
	f.clock.add(72 * time.Hour)
	a = f.recover()
	f.want(a, Unknown, "", 1)
	if a.NotFoundAt.IsZero() {
		t.Error("not found should now be evidence")
	}
	f.p.found = true
	f.clock.add(72 * time.Hour)
	f.want(f.recover(), Succeeded, "", 1)
}

func TestConfirmSettlesAnUnknownForGood(t *testing.T) {
	for _, policy := range []Policy{noKeys, withKeys} {
		f := setup(t, policy, lost)
		a := f.submit()
		if _, err := f.Confirm(context.Background(), a.ID, "ana", "  "); err == nil {
			t.Fatal("a confirmation without a reason was accepted")
		}
		a, err := f.Confirm(context.Background(), a.ID, "ana", "receipt 42")
		if err != nil {
			t.Fatal(err)
		}
		f.want(a, Succeeded, "", 1)
		if c := a.Confirmation; c == nil || c.By != "ana" || c.Why != "receipt 42" || !c.At.Equal(f.clock.now()) {
			t.Errorf("confirmation record is incomplete: %+v", c)
		}
		// Neither recovery nor a repeat call may send it again.
		f.clock.add(72 * time.Hour)
		f.want(f.recover(), Succeeded, "", 1)
		f.want(f.submit(), Succeeded, "", 1)
	}
}

func TestOnlyUnknownCanBeConfirmed(t *testing.T) {
	for _, r := range []SendResult{ok, declined, unsent} {
		f := setup(t, noKeys, r)
		a := f.submit()
		if _, err := f.Confirm(context.Background(), a.ID, "ana", "why"); !errors.Is(err, ErrNotUnknown) {
			t.Errorf("state %s: err = %v, want ErrNotUnknown", a.State, err)
		}
	}
	f := setup(t, noKeys, ok)
	if _, err := f.Confirm(context.Background(), "missing", "ana", "why"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestConfirmBeatsARecoveryThatAlreadyReadTheAction(t *testing.T) {
	for _, policy := range []Policy{noKeys, withKeys} {
		f := setup(t, policy, lost)
		stale := f.submit() // recovery has read this version
		f.clock.add(time.Hour)
		if _, err := f.Confirm(context.Background(), stale.ID, "ana", "receipt"); err != nil {
			t.Fatal(err)
		}
		_ = f.recoverOne(context.Background(), stale)
		f.want(f.submit(), Succeeded, "", 1)
	}
}

// crashAfter makes the store fail once a number of updates have been saved, as
// if the process had died at that point.
type crashAfter struct {
	Store
	left int
}

func (c *crashAfter) Update(ctx context.Context, id string, fn func(Action, bool) (Action, error)) (Action, error) {
	if c.left == 0 {
		return Action{}, errors.New("crashed")
	}
	c.left--
	return c.Store.Update(ctx, id, fn)
}

func TestCrashPoints(t *testing.T) {
	for _, tt := range []struct {
		saved  int
		policy Policy
		state  State
		sends  int
	}{
		{1, noKeys, Succeeded, 1}, // died in PENDING: safe to send
		{2, noKeys, Unknown, 1},   // died in SENDING: must not send again
		{2, withKeys, Unknown, 1},
	} {
		t.Run(fmt.Sprintf("saved=%d keys=%v", tt.saved, tt.policy.SupportsKeys), func(t *testing.T) {
			f := setup(t, tt.policy, ok)
			healthy := f.store
			f.store = &crashAfter{Store: healthy, left: tt.saved}
			_, _ = f.Submit(context.Background(), request(`{"amount":1}`))
			f.store = healthy
			f.clock.add(time.Minute)
			f.want(f.recover(), tt.state, "", tt.sends)
		})
	}
}

func TestStaleWorkerIsRejected(t *testing.T) {
	f := setup(t, noKeys, ok)
	f.p.send = func(context.Context) SendResult {
		// While this worker is stuck, its lease expires and recovery steps in.
		f.clock.add(time.Hour)
		f.recover()
		return ok
	}
	f.want(f.submit(), Unknown, "", 1)
}

func TestActionIDIsUnambiguous(t *testing.T) {
	if actionID("a", "bc", "d", "e") == actionID("ab", "c", "d", "e") {
		t.Error("different fields produced the same ID")
	}
}

func TestBadInput(t *testing.T) {
	f := setup(t, noKeys, ok)
	for _, r := range []Request{
		{Caller: "c", Provider: "p", Name: "charge", BusinessKey: "  ", Payload: []byte(`{}`)},
		{Caller: "c", Provider: "nope", Name: "charge", BusinessKey: "k", Payload: []byte(`{}`)},
		{Caller: "c", Provider: "p", Name: "charge", BusinessKey: "k", Payload: []byte(`[1]`)},
		{Caller: "c", Provider: "p", Name: "charge", BusinessKey: "k", Payload: []byte(`null`)},
	} {
		var input InputError
		if _, err := f.Submit(context.Background(), r); !errors.As(err, &input) {
			t.Errorf("%+v: err = %v, want InputError", r, err)
		}
	}
	f.want(Action{}, "", "", 0)
}
