package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrPayloadConflict = errors.New("this key was already used with a different payload")
	ErrNotUnknown      = errors.New("only an UNKNOWN action can be released or confirmed")
	ErrTooEarly        = errors.New("the request could still arrive")
	ErrNeedsConfirm    = errors.New("a retry may repeat the action: confirm the duplicate risk")

	errStale     = errors.New("another worker took over")
	errUnchanged = errors.New("nothing to change")
)

// InputError is a mistake in the caller's request.
type InputError string

func (e InputError) Error() string { return string(e) }

type Config struct {
	SendTimeout time.Duration // hard limit on one provider call
	Lease       time.Duration // how long a worker owns an action; longer than SendTimeout
	Margin      time.Duration // extra wait before "not found" counts as evidence
	CheckEvery  time.Duration // first gap between checks of an UNKNOWN; it doubles
	CheckMax    time.Duration // largest gap between checks
}

func DefaultConfig() Config {
	return Config{SendTimeout: 10 * time.Second, Lease: 30 * time.Second, Margin: 30 * time.Second,
		CheckEvery: 5 * time.Second, CheckMax: time.Hour}
}

// Engine applies the gateway rules. It keeps no state of its own: everything
// needed after a crash is in the store.
type Engine struct {
	store     Store
	providers map[string]Provider
	cfg       Config
	now       func() time.Time
}

func NewEngine(s Store, providers map[string]Provider, cfg Config, now func() time.Time) (*Engine, error) {
	if cfg.Lease <= cfg.SendTimeout {
		return nil, errors.New("the lease must be longer than the send timeout")
	}
	return &Engine{store: s, providers: providers, cfg: cfg, now: now}, nil
}

type Request struct {
	Caller, Provider, Name, BusinessKey string
	Payload                             []byte
}

// Submit records an action and sends it, or returns what is already known.
func (e *Engine) Submit(ctx context.Context, r Request) (Action, error) {
	r.BusinessKey = strings.TrimSpace(r.BusinessKey)
	if r.BusinessKey == "" || r.Name == "" {
		return Action{}, InputError("key and action are required")
	}
	p, ok := e.providers[r.Provider]
	if !ok {
		return Action{}, InputError("unknown provider")
	}
	payload, hash, err := canonicalPayload(r.Payload)
	if err != nil {
		return Action{}, InputError(err.Error())
	}
	id := actionID(r.Caller, r.Provider, r.Name, r.BusinessKey)

	var mine bool // true when this call must do the sending
	a, err := e.store.Update(ctx, id, func(cur Action, exists bool) (Action, error) {
		now := e.now()
		mine = false
		if !exists {
			mine = true
			cur = Action{ID: id, Caller: r.Caller, Provider: r.Provider, Name: r.Name,
				BusinessKey: r.BusinessKey, Payload: payload, PayloadHash: hash, KeyNumber: 1, CreatedAt: now}
			return e.newAttempt(cur, now), nil
		}
		if cur.State == Failed && cur.Reason == Rejected {
			// Proven refused: safe to start fresh, even with a new payload.
			mine = true
			cur.Payload, cur.PayloadHash = payload, hash
			cur.KeyNumber++
			cur.FirstSendAt = time.Time{}
			return e.newAttempt(cur, now), nil
		}
		if cur.PayloadHash != hash {
			return cur, ErrPayloadConflict
		}
		expired := !now.Before(cur.LeaseUntil)
		switch {
		case cur.State == Failed && pastDeadline(cur, p, now) && !cur.RiskAccepted:
			return e.toUnknown(cur, "the resend deadline passed before the retry", now), nil
		case cur.State == Failed:
			mine = true
			return e.newAttempt(cur, now), nil
		case cur.State == Pending && expired:
			mine = true // SENDING is always saved first, so nothing was sent
			return e.lease(cur, now), nil
		case cur.State == Sending && expired:
			return e.toUnknown(cur, "the worker stopped while sending", now), nil
		}
		return cur, errUnchanged
	})
	if errors.Is(err, errUnchanged) {
		return a, nil
	}
	if err != nil || !mine {
		return a, err
	}

	// If the caller hangs up, the provider call still has to finish.
	done := make(chan Action, 1)
	go func() { done <- e.send(context.WithoutCancel(ctx), a) }()
	select {
	case sent := <-done:
		return sent, nil
	case <-ctx.Done():
		return a, nil
	}
}

// send makes one provider call for an action this worker has just read. It
// returns the newest known version of the action.
func (e *Engine) send(ctx context.Context, a Action) Action {
	p, ok := e.providers[a.Provider]
	if !ok {
		return a
	}
	var sentBefore bool // an earlier request with this key may have left
	s, err := e.store.Update(ctx, a.ID, func(cur Action, _ bool) (Action, error) {
		if cur.LeaseVersion != a.LeaseVersion || cur.State != a.State {
			return cur, errStale
		}
		now := e.now()
		sentBefore = !cur.FirstSendAt.IsZero()
		if !sentBefore {
			cur.FirstSendAt = now
		}
		cur = e.lease(cur, now)
		return cur.to(Sending, "", "", now), nil
	})
	if err != nil {
		return a // nothing was sent; recovery will pick it up
	}

	// Last check before the point of no return: the whole call must fit inside
	// the lease, or another worker could take over while it runs.
	var res SendResult
	if e.now().Add(e.cfg.SendTimeout).After(s.LeaseUntil) {
		res = SendResult{Outcome: OutcomeNotSent, Detail: "the lease was about to expire"}
	} else {
		sendCtx, cancel := context.WithTimeout(ctx, e.cfg.SendTimeout)
		res = p.Send(sendCtx, s.ProviderKey(), s.Payload)
		cancel()
	}

	out, err := e.store.Update(ctx, a.ID, func(cur Action, _ bool) (Action, error) {
		if cur.LeaseVersion != s.LeaseVersion || cur.State != Sending {
			return cur, errStale
		}
		return e.settle(cur, res, sentBefore), nil
	})
	if err != nil && !errors.Is(err, errStale) {
		return s // still SENDING; it becomes UNKNOWN when the lease expires
	}
	return out
}

// settle turns the result of a send into the next state.
func (e *Engine) settle(a Action, res SendResult, sentBefore bool) Action {
	now := e.now()
	switch {
	case res.Outcome == OutcomeSucceeded:
		return succeed(a, res.Result, res.Detail, now)
	case res.Outcome == OutcomeUnknown:
		return e.toUnknown(a, res.Detail, now)
	case sentBefore:
		// This request failed, but an earlier one may still have worked.
		return e.toUnknown(a, res.Detail+"; an earlier request is still unsettled", now)
	case res.Outcome == OutcomeRejected:
		a.DueAt = time.Time{}
		return a.to(Failed, Rejected, res.Detail, now)
	default: // OutcomeNotSent
		a.DueAt = time.Time{}
		a.FirstSendAt = time.Time{} // this key has never been used
		return a.to(Failed, NotSent, res.Detail, now)
	}
}

// Recover handles every action that is due. Run it regularly.
func (e *Engine) Recover(ctx context.Context) (int, error) {
	due, err := e.store.ListDue(ctx, e.now(), 100)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, a := range due {
		if err := e.recoverOne(ctx, a); err != nil && !errors.Is(err, errStale) {
			errs = append(errs, fmt.Errorf("action %s: %w", a.ID, err))
		}
	}
	return len(due), errors.Join(errs...)
}

func (e *Engine) recoverOne(ctx context.Context, a Action) error {
	p, ok := e.providers[a.Provider]
	if !ok {
		return errors.New("its provider is not configured")
	}
	switch a.State {
	case Pending:
		e.send(ctx, a)
		return nil
	case Sending:
		return e.change(ctx, a, func(cur Action, now time.Time) Action {
			return e.toUnknown(cur, "the worker stopped while sending", now)
		})
	case Unknown:
		if p.Policy().SupportsKeys && !pastDeadline(a, p, e.now()) {
			e.send(ctx, a) // safe: the provider ignores a key it has already used
			return nil
		}
		return e.lookup(ctx, a, p)
	}
	return nil
}

// lookup asks the provider about an UNKNOWN. Finding it settles it. Not finding
// it never does.
func (e *Engine) lookup(ctx context.Context, a Action, p Provider) error {
	lookupCtx, cancel := context.WithTimeout(ctx, e.cfg.SendTimeout)
	defer cancel()
	asked := e.now()
	result, found, lookupErr := p.Lookup(lookupCtx, a.ProviderKey())
	return e.change(ctx, a, func(cur Action, now time.Time) Action {
		if lookupErr == nil && found {
			return succeed(cur, result, "found by lookup", now)
		}
		if lookupErr == nil && !asked.Before(e.quietAfter(cur)) {
			cur.NotFoundAt = asked
		}
		cur.UpdatedAt = now
		return e.scheduleCheck(cur, now)
	})
}

// change updates an action only if nobody else has touched its lease or state.
func (e *Engine) change(ctx context.Context, a Action, fn func(Action, time.Time) Action) error {
	_, err := e.store.Update(ctx, a.ID, func(cur Action, _ bool) (Action, error) {
		if cur.LeaseVersion != a.LeaseVersion || cur.State != a.State {
			return cur, errStale
		}
		return fn(cur, e.now()), nil
	})
	return err
}

// Release lets a person allow a retry of an UNKNOWN.
func (e *Engine) Release(ctx context.Context, id, by, why string, confirmRisk bool) (Action, error) {
	why = strings.TrimSpace(why)
	if why == "" {
		return Action{}, InputError("a reason is required")
	}
	return e.store.Update(ctx, id, func(cur Action, exists bool) (Action, error) {
		now := e.now()
		if !exists {
			return cur, ErrNotFound
		}
		if cur.State != Unknown {
			return cur, ErrNotUnknown
		}
		if now.Before(e.quietAfter(cur)) {
			return cur, ErrTooEarly
		}
		p, ok := e.providers[cur.Provider]
		if !ok {
			return cur, InputError("unknown provider")
		}
		if pastDeadline(cur, p, now) && !confirmRisk {
			return cur, ErrNeedsConfirm
		}
		cur.RiskAccepted = confirmRisk
		cur.DueAt = time.Time{}
		cur.Releases = append(cur.Releases[:len(cur.Releases):len(cur.Releases)],
			Release{By: by, At: now, Why: why, RiskAccepted: confirmRisk})
		return cur.to(Failed, ReleasedByHuman, "released by "+by, now), nil
	})
}

// Confirm lets a person record that an UNKNOWN did happen. It is final: the
// action is never sent again. There is no waiting period, because a late request
// cannot undo something that already happened.
func (e *Engine) Confirm(ctx context.Context, id, by, why string) (Action, error) {
	why = strings.TrimSpace(why)
	if why == "" {
		return Action{}, InputError("a reason is required")
	}
	return e.store.Update(ctx, id, func(cur Action, exists bool) (Action, error) {
		if !exists {
			return cur, ErrNotFound
		}
		if cur.State != Unknown {
			return cur, ErrNotUnknown
		}
		now := e.now()
		cur.Confirmation = &Confirmation{By: by, At: now, Why: why}
		return succeed(cur, "", "confirmed by "+by, now), nil
	})
}

func (e *Engine) newAttempt(a Action, now time.Time) Action {
	a.Attempt++
	a.Checks = 0
	a.Result = ""
	return e.lease(a, now).to(Pending, "", "", now)
}

// lease makes this worker the owner and bumps the version, which locks out
// every earlier owner.
func (e *Engine) lease(a Action, now time.Time) Action {
	a.LeaseVersion++
	a.LeaseUntil = now.Add(e.cfg.Lease)
	a.DueAt = a.LeaseUntil
	return a
}

func (e *Engine) toUnknown(a Action, detail string, now time.Time) Action {
	a.RiskAccepted = false // an old confirmation does not cover a new doubt
	return e.scheduleCheck(a, now).to(Unknown, "", detail, now)
}

func (e *Engine) scheduleCheck(a Action, now time.Time) Action {
	gap := e.cfg.CheckEvery << min(a.Checks, 20)
	a.Checks++
	a.DueAt = now.Add(min(gap, e.cfg.CheckMax))
	return a
}

// quietAfter is when no request from the last lease should still be on its way.
func (e *Engine) quietAfter(a Action) time.Time {
	return a.LeaseUntil.Add(e.cfg.SendTimeout + e.cfg.Margin)
}

func succeed(a Action, result, detail string, now time.Time) Action {
	a.Result = result
	a.DueAt = time.Time{}
	return a.to(Succeeded, "", detail, now)
}

// pastDeadline says whether resending with the current key could be a
// duplicate. Without provider keys that is true from the first send.
func pastDeadline(a Action, p Provider, now time.Time) bool {
	return !a.FirstSendAt.IsZero() && !now.Before(a.FirstSendAt.Add(p.Policy().ResendWindow))
}
