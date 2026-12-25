package gateway

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	callerToken   = "caller-token-0123456789"
	otherToken    = "other-token-0123456789"
	auditorToken  = "auditor-token-0123456789"
	reviewerToken = "reviewer-token-0123456789"
)

func call(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHTTP(t *testing.T) {
	f := setup(t, noKeys, lost)
	tokens := Tokens{}
	if err := tokens.Add("n8n="+callerToken+",shop="+otherToken, Caller); err != nil {
		t.Fatal(err)
	}
	if err := tokens.Add("agent="+auditorToken, Auditor); err != nil {
		t.Fatal(err)
	}
	if err := tokens.Add("ana="+reviewerToken, Reviewer); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := NewHandler(f.Engine, tokens, slog.New(slog.NewTextHandler(&logs, nil)))
	id := actionID("n8n", "p", "charge", "order-1")
	body := `{"provider":"p","action":"charge","key":"order-1","payload":{"card":"SECRET-PAN"}}`

	for _, tt := range []struct {
		name, method, path, token, body string
		status                          int
		contains                        string
	}{
		{"no token", "POST", "/v1/actions", "", body, 401, "unauthorized"},
		{"wrong token", "POST", "/v1/actions", "nope", body, 401, "unauthorized"},
		{"unknown is 202", "POST", "/v1/actions", callerToken, body, 202, `"state":"UNKNOWN"`},
		{"changed payload is 409", "POST", "/v1/actions", callerToken, strings.Replace(body, "SECRET", "x", 1), 409, "payload_conflict"},
		{"empty key", "POST", "/v1/actions", callerToken, strings.Replace(body, "order-1", "", 1), 400, "invalid_request"},
		{"owner reads", "GET", "/v1/actions/" + id, callerToken, "", 202, "order-1"},
		{"other caller cannot", "GET", "/v1/actions/" + id, otherToken, "", 404, "not_found"},
		{"caller cannot list", "GET", "/v1/actions?state=UNKNOWN", callerToken, "", 403, "forbidden"},
		{"caller cannot release", "POST", "/v1/actions/" + id + "/release", callerToken, `{"why":"x"}`, 403, "forbidden"},
		{"auditor lists", "GET", "/v1/actions?state=UNKNOWN", auditorToken, "", 200, `"caller":"n8n"`},
		{"auditor cannot release", "POST", "/v1/actions/" + id + "/release", auditorToken, `{"why":"x"}`, 403, "forbidden"},
		{"caller cannot confirm", "POST", "/v1/actions/" + id + "/confirm", callerToken, `{"why":"x"}`, 403, "forbidden"},
		{"auditor cannot confirm", "POST", "/v1/actions/" + id + "/confirm", auditorToken, `{"why":"x"}`, 403, "forbidden"},
		{"confirm needs a reason", "POST", "/v1/actions/" + id + "/confirm", reviewerToken, `{"why":" "}`, 400, "invalid_request"},
		{"reviewer lists", "GET", "/v1/actions?state=UNKNOWN", reviewerToken, "", 200, `"needs_confirmation":true`},
		{"release too early", "POST", "/v1/actions/" + id + "/release", reviewerToken, `{"why":"x","confirm_duplicate_risk":true}`, 409, "too_early"},
	} {
		w := call(h, tt.method, tt.path, tt.token, tt.body)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.contains) {
			t.Errorf("%s: got %d %s, want %d containing %q", tt.name, w.Code, w.Body, tt.status, tt.contains)
		}
		if strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("%s: the response shows the payload", tt.name)
		}
	}
	f.clock.add(time.Hour)
	w := call(h, "POST", "/v1/actions/"+id+"/release", reviewerToken, `{"why":"x","confirm_duplicate_risk":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "RELEASED_BY_HUMAN") {
		t.Errorf("release: got %d %s", w.Code, w.Body)
	}
	w = call(h, "POST", "/v1/actions/"+id+"/confirm", reviewerToken, `{"why":"x"}`)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "not_unknown") {
		t.Errorf("confirm after release: got %d %s", w.Code, w.Body)
	}
	call(h, "POST", "/v1/actions", callerToken, body) // UNKNOWN again
	w = call(h, "POST", "/v1/actions/"+id+"/confirm", reviewerToken, `{"why":"receipt"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"confirmation":{"by":"ana"`) {
		t.Errorf("confirm: got %d %s", w.Code, w.Body)
	}
	if s := logs.String(); strings.Contains(s, "SECRET") || strings.Contains(s, "token") {
		t.Errorf("logs contain a secret:\n%s", s)
	}
}

func TestFakepayOutcomes(t *testing.T) {
	for status, want := range map[int]Outcome{
		200: OutcomeSucceeded, 201: OutcomeSucceeded, 400: OutcomeRejected, 402: OutcomeRejected,
		307: OutcomeUnknown, 408: OutcomeUnknown, 409: OutcomeUnknown, 429: OutcomeUnknown,
		500: OutcomeUnknown, 503: OutcomeUnknown,
	} {
		calls := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Location", "/again")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{}`))
		}))
		if got := NewFakepay(ts.URL, true).Send(context.Background(), "k", `{}`); got.Outcome != want {
			t.Errorf("status %d: outcome = %d, want %d", status, got.Outcome, want)
		}
		if calls != 1 {
			t.Errorf("status %d: sent %d times", status, calls)
		}
		ts.Close()
	}
}

func TestFakepayConnectionFailures(t *testing.T) {
	// Nothing listens here, so the request cannot leave.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	l.Close()
	if got := NewFakepay(closed, true).Send(context.Background(), "k", `{}`); got.Outcome != OutcomeNotSent {
		t.Errorf("refused connection: outcome = %d, want OutcomeNotSent", got.Outcome)
	}

	for name, h := range map[string]http.HandlerFunc{
		"dropped": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"timeout": func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) // the server only notices a hang-up after this
			<-r.Context().Done()
		},
	} {
		ts := httptest.NewServer(h)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		if got := NewFakepay(ts.URL, false).Send(ctx, "k", `{}`); got.Outcome != OutcomeUnknown {
			t.Errorf("%s: outcome = %d, want OutcomeUnknown", name, got.Outcome)
		}
		cancel()
		ts.Close()
	}
}
