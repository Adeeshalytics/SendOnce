package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"
)

// Outcome is what one send tells us. Anything not provable is OutcomeUnknown.
type Outcome int

const (
	OutcomeUnknown   Outcome = iota // it may have happened
	OutcomeSucceeded                // the provider confirmed it
	OutcomeRejected                 // the provider refused it
	OutcomeNotSent                  // the request never left the gateway
)

type SendResult struct {
	Outcome Outcome
	Result  string // the provider's answer, when it succeeded
	Detail  string // short explanation, never a payload
}

// Policy says what a provider allows.
type Policy struct {
	SupportsKeys bool
	// ResendWindow is how long after the first send the same key is still safe.
	// Keep it below the provider's own expiry. Without keys it must be zero.
	ResendWindow time.Duration
}

type Provider interface {
	Policy() Policy
	Send(ctx context.Context, key, payload string) SendResult
	// Lookup searches for an action by its key. Not finding it proves nothing.
	Lookup(ctx context.Context, key string) (result string, found bool, err error)
}

// Fakepay calls the fakepay API. With keys off it behaves like a provider that
// has no idempotency support and can only be searched.
type Fakepay struct {
	baseURL string
	keys    bool
	client  *http.Client
}

func NewFakepay(baseURL string, keys bool) *Fakepay {
	return &Fakepay{baseURL: baseURL, keys: keys, client: &http.Client{
		// Following a redirect could send the same action twice.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (f *Fakepay) Policy() Policy {
	if !f.keys {
		return Policy{}
	}
	return Policy{SupportsKeys: true, ResendWindow: 20 * time.Hour}
}

func (f *Fakepay) Send(ctx context.Context, key, payload string) SendResult {
	body, err := withReference(payload, key)
	if err != nil {
		return SendResult{Outcome: OutcomeNotSent, Detail: "could not build the request"}
	}
	// Until we have a connection, no byte can have reached the provider.
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.baseURL+"/charges", bytes.NewReader(body))
	if err != nil {
		return SendResult{Outcome: OutcomeNotSent, Detail: "could not build the request"}
	}
	req.Header.Set("Content-Type", "application/json")
	if f.keys {
		req.Header.Set("Idempotency-Key", key)
	}

	res, err := f.client.Do(req)
	if err != nil {
		if !connected.Load() {
			return SendResult{Outcome: OutcomeNotSent, Detail: "could not connect to the provider"}
		}
		return SendResult{Detail: "no reply after sending"}
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	return classify(res.StatusCode, reply, err)
}

func classify(status int, reply []byte, readErr error) SendResult {
	detail := fmt.Sprintf("provider answered %d", status)
	switch status {
	case http.StatusOK, http.StatusCreated:
		if readErr != nil || !json.Valid(reply) {
			// The status alone confirms it; the details were lost.
			return SendResult{Outcome: OutcomeSucceeded, Detail: detail + " with an unreadable body"}
		}
		return SendResult{Outcome: OutcomeSucceeded, Result: string(bytes.TrimSpace(reply)), Detail: detail}
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusPaymentRequired,
		http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return SendResult{Outcome: OutcomeRejected, Detail: detail}
	default:
		// 5xx, 408, 409, 429 and redirects do not prove that nothing happened.
		return SendResult{Detail: detail}
	}
}

func (f *Fakepay) Lookup(ctx context.Context, key string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.baseURL+"/charges?reference="+url.QueryEscape(key), nil)
	if err != nil {
		return "", false, err
	}
	res, err := f.client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("lookup answered %d", res.StatusCode)
	}
	var found []json.RawMessage
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&found); err != nil {
		return "", false, err
	}
	if len(found) == 0 {
		return "", false, nil
	}
	return string(found[0]), true, nil
}

// withReference adds our key to the payload, so the charge can be found later.
func withReference(payload, key string) ([]byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &obj); err != nil {
		return nil, err
	}
	ref, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	obj["reference"] = ref
	return json.Marshal(obj)
}
