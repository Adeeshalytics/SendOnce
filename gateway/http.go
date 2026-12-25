package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Role is what a token may do. Each role can do everything the one before can.
type Role int

const (
	Caller   Role = iota // submits actions and sees only its own
	Auditor              // also sees every action; meant for the agent
	Reviewer             // also releases or confirms an UNKNOWN
)

// Identity is who a token belongs to.
type Identity struct {
	Name string
	Role Role
}

// Tokens maps the hash of each token to its owner, so the tokens themselves are
// not kept in memory.
type Tokens map[[32]byte]Identity

// Add reads a list such as "n8n=token1,shop=token2".
func (t Tokens) Add(list string, role Role) error {
	for _, pair := range strings.Split(list, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		name, token, ok := strings.Cut(pair, "=")
		if !ok || name == "" || len(token) < 16 {
			return errors.New("tokens must look like name=token, with at least 16 characters in the token")
		}
		h := sha256.Sum256([]byte(token))
		if _, dup := t[h]; dup {
			return fmt.Errorf("the token for %s is already in use", name)
		}
		t[h] = Identity{Name: name, Role: role}
	}
	return nil
}

type api struct {
	engine *Engine
	tokens Tokens
	log    *slog.Logger
}

func NewHandler(e *Engine, t Tokens, log *slog.Logger) http.Handler {
	a := &api{engine: e, tokens: t, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/me", a.auth(Caller, a.me))
	mux.HandleFunc("POST /v1/actions", a.auth(Caller, a.submit))
	mux.HandleFunc("GET /v1/actions/{id}", a.auth(Caller, a.get))
	mux.HandleFunc("GET /v1/actions", a.auth(Auditor, a.list))
	mux.HandleFunc("POST /v1/actions/{id}/release", a.auth(Reviewer, a.release))
	mux.HandleFunc("POST /v1/actions/{id}/confirm", a.auth(Reviewer, a.confirm))
	mux.HandleFunc("POST /v1/recover", a.auth(Caller, a.recover))
	return mux
}

type handler func(w http.ResponseWriter, r *http.Request, who Identity)

func (a *api) auth(needs Role, next handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		who, ok := a.tokens[sha256.Sum256([]byte(token))]
		if !ok {
			replyError(w, http.StatusUnauthorized, "unauthorized", "a valid bearer token is required")
			return
		}
		if who.Role < needs {
			replyError(w, http.StatusForbidden, "forbidden", "this token is not allowed to do that")
			return
		}
		next(w, r, who)
	}
}

func (a *api) me(w http.ResponseWriter, _ *http.Request, who Identity) {
	reply(w, http.StatusOK, map[string]any{"name": who.Name, "reviewer": who.Role == Reviewer})
}

func (a *api) submit(w http.ResponseWriter, r *http.Request, who Identity) {
	var in struct {
		Provider string          `json:"provider"`
		Action   string          `json:"action"`
		Key      string          `json:"key"`
		Payload  json.RawMessage `json:"payload"`
	}
	if !read(w, r, &in) {
		return
	}
	act, err := a.engine.Submit(r.Context(), Request{Caller: who.Name, Provider: in.Provider,
		Name: in.Action, BusinessKey: in.Key, Payload: in.Payload})
	if err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("submit", "id", act.ID, "caller", who.Name, "state", act.State, "reason", act.Reason, "attempt", act.Attempt)
	a.answer(w, act, who)
}

func (a *api) get(w http.ResponseWriter, r *http.Request, who Identity) {
	act, err := a.engine.store.Get(r.Context(), r.PathValue("id"))
	if err == nil && who.Role < Auditor && act.Caller != who.Name {
		err = ErrNotFound // do not reveal that someone else's action exists
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.answer(w, act, who)
}

func (a *api) list(w http.ResponseWriter, r *http.Request, who Identity) {
	state := State(r.URL.Query().Get("state"))
	switch state {
	case Pending, Sending, Succeeded, Failed, Unknown:
	default:
		replyError(w, http.StatusBadRequest, "invalid_request", "state must be one of the five states")
		return
	}
	acts, err := a.engine.store.ListState(r.Context(), state, 100)
	if err != nil {
		a.fail(w, err)
		return
	}
	out := make([]view, len(acts))
	for i, act := range acts {
		out[i] = a.engine.view(act, who)
	}
	reply(w, http.StatusOK, map[string]any{"actions": out})
}

func (a *api) release(w http.ResponseWriter, r *http.Request, who Identity) {
	var in struct {
		Why         string `json:"why"`
		ConfirmRisk bool   `json:"confirm_duplicate_risk"`
	}
	if !read(w, r, &in) {
		return
	}
	act, err := a.engine.Release(r.Context(), r.PathValue("id"), who.Name, in.Why, in.ConfirmRisk)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("release", "id", act.ID, "by", who.Name, "risk_accepted", in.ConfirmRisk)
	reply(w, http.StatusOK, a.engine.view(act, who))
}

func (a *api) confirm(w http.ResponseWriter, r *http.Request, who Identity) {
	var in struct {
		Why string `json:"why"`
	}
	if !read(w, r, &in) {
		return
	}
	act, err := a.engine.Confirm(r.Context(), r.PathValue("id"), who.Name, in.Why)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.log.Info("confirm", "id", act.ID, "by", who.Name)
	reply(w, http.StatusOK, a.engine.view(act, who))
}

func (a *api) recover(w http.ResponseWriter, r *http.Request, _ Identity) {
	n, err := a.engine.Recover(context.WithoutCancel(r.Context()))
	if err != nil {
		a.fail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]int{"checked": n})
}

// answer uses 200 for a settled action and 202 for one without a result yet.
func (a *api) answer(w http.ResponseWriter, act Action, who Identity) {
	status := http.StatusAccepted
	if act.settled() {
		status = http.StatusOK
	}
	reply(w, status, a.engine.view(act, who))
}

func (a *api) fail(w http.ResponseWriter, err error) {
	var input InputError
	switch {
	case errors.As(err, &input):
		replyError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, ErrNotFound):
		replyError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrPayloadConflict):
		replyError(w, http.StatusConflict, "payload_conflict", err.Error())
	case errors.Is(err, ErrNotUnknown):
		replyError(w, http.StatusConflict, "not_unknown", err.Error())
	case errors.Is(err, ErrTooEarly):
		replyError(w, http.StatusConflict, "too_early", err.Error())
	case errors.Is(err, ErrNeedsConfirm):
		replyError(w, http.StatusConflict, "needs_confirmation", err.Error())
	default:
		a.log.Error("request failed", "error", err)
		replyError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// view is what the API shows. It never includes the payload.
type view struct {
	ID          string          `json:"id"`
	Provider    string          `json:"provider"`
	Action      string          `json:"action"`
	Key         string          `json:"key"`
	State       State           `json:"state"`
	Reason      Reason          `json:"reason,omitempty"`
	Detail      string          `json:"detail,omitempty"`
	Attempt     int             `json:"attempt"`
	Result      json.RawMessage `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	ReviewerExt *reviewerView   `json:"review,omitempty"`
}

type reviewerView struct {
	Caller            string        `json:"caller"`
	ProviderKey       string        `json:"provider_key"`
	SupportsKeys      bool          `json:"supports_keys"`
	FirstSendAt       *time.Time    `json:"first_send_at,omitempty"`
	ResendDeadline    *time.Time    `json:"resend_deadline,omitempty"`
	ReleaseAfter      *time.Time    `json:"release_after,omitempty"`
	NotFoundAt        *time.Time    `json:"not_found_at,omitempty"`
	NeedsConfirmation bool          `json:"needs_confirmation"`
	Releases          []Release     `json:"releases"`
	Confirmation      *Confirmation `json:"confirmation,omitempty"`
	History           []Event       `json:"history"`
}

func (e *Engine) view(a Action, who Identity) view {
	v := view{ID: a.ID, Provider: a.Provider, Action: a.Name, Key: a.BusinessKey, State: a.State,
		Reason: a.Reason, Detail: a.Detail, Attempt: a.Attempt, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	if json.Valid([]byte(a.Result)) {
		v.Result = json.RawMessage(a.Result)
	}
	if who.Role < Auditor {
		return v
	}
	r := &reviewerView{Caller: a.Caller, ProviderKey: a.ProviderKey(), Releases: a.Releases, Confirmation: a.Confirmation, History: a.History,
		FirstSendAt: optional(a.FirstSendAt), NotFoundAt: optional(a.NotFoundAt)}
	if p, ok := e.providers[a.Provider]; ok {
		r.SupportsKeys = p.Policy().SupportsKeys
		r.NeedsConfirmation = pastDeadline(a, p, e.now())
		if r.SupportsKeys && !a.FirstSendAt.IsZero() {
			r.ResendDeadline = optional(a.FirstSendAt.Add(p.Policy().ResendWindow))
		}
	}
	if a.State == Unknown {
		r.ReleaseAfter = optional(e.quietAfter(a))
	}
	v.ReviewerExt = r
	return v
}

func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		replyError(w, http.StatusBadRequest, "invalid_request", "the body is not valid JSON for this request")
		return false
	}
	return true
}

func replyError(w http.ResponseWriter, status int, code, msg string) {
	reply(w, status, map[string]string{"error": code, "message": msg})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
