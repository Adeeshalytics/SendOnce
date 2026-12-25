package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type charge struct {
	ID          string `json:"id"`
	OrderID     string `json:"order_id"`
	AmountCents int    `json:"amount_cents"`
	// Reference is an optional label chosen by the caller, used to look a charge up.
	Reference string `json:"reference,omitempty"`
}

// Fault modes. "before" means the charge is not recorded; "after" means the
// charge is recorded and only the reply goes wrong.
const (
	faultNone          = "none"
	faultReject        = "reject"         // 402, no charge
	faultErrorBefore   = "error_before"   // 500, no charge
	faultErrorAfter    = "error_after"    // 500, charged
	faultTimeoutBefore = "timeout_before" // slow reply, no charge
	faultTimeoutAfter  = "timeout_after"  // slow reply, charged
	faultDropAfter     = "drop_after"     // connection cut, charged
)

type fault struct {
	OrderID string `json:"order_id"` // empty means any order
	Mode    string `json:"mode"`
	Count   int    `json:"count"`    // how many requests it affects
	DelayMS int    `json:"delay_ms"` // how long the timeout modes hold the reply
}

type server struct {
	http.Handler

	mu      sync.Mutex // guards everything below
	charges []charge
	byKey   map[string]charge // Idempotency-Key -> the charge it created
	faults  map[string]fault  // order ID -> fault
}

func newServer() *server {
	s := &server{byKey: map[string]charge{}, faults: map[string]fault{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /charges", s.createCharge)
	mux.HandleFunc("GET /charges", s.listCharges)
	mux.HandleFunc("POST /admin/fault", s.setFault)
	mux.HandleFunc("POST /admin/reset", s.reset)
	s.Handler = mux
	return s
}

func (s *server) createCharge(w http.ResponseWriter, r *http.Request) {
	var in charge
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if in.OrderID == "" || in.AmountCents <= 0 {
		writeError(w, http.StatusBadRequest, "order_id and a positive amount_cents are required")
		return
	}

	f := s.takeFault(in.OrderID)
	switch f.Mode {
	case faultReject:
		writeError(w, http.StatusPaymentRequired, "card declined")
		return
	case faultErrorBefore:
		writeError(w, http.StatusInternalServerError, "failed before charging")
		return
	case faultTimeoutBefore:
		hold(r, f.DelayMS)
		writeError(w, http.StatusGatewayTimeout, "gave up before charging")
		return
	}

	c, ok := s.record(in, r.Header.Get("Idempotency-Key"))
	if !ok {
		writeError(w, http.StatusConflict, "idempotency key was used with different parameters")
		return
	}

	switch f.Mode {
	case faultErrorAfter:
		writeError(w, http.StatusInternalServerError, "failed after charging")
		return
	case faultDropAfter:
		panic(http.ErrAbortHandler) // net/http cuts the connection without a reply
	case faultTimeoutAfter:
		hold(r, f.DelayMS)
	}
	writeJSON(w, http.StatusCreated, c)
}

// record saves a charge. Without a key it never checks for duplicates, like
// many real APIs. With a key it returns the first charge again.
func (s *server) record(in charge, key string) (charge, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key != "" {
		if old, seen := s.byKey[key]; seen {
			same := old.OrderID == in.OrderID && old.AmountCents == in.AmountCents && old.Reference == in.Reference
			return old, same
		}
	}
	in.ID = fmt.Sprintf("ch_%d", len(s.charges)+1)
	s.charges = append(s.charges, in)
	if key != "" {
		s.byKey[key] = in
	}
	return in, true
}

func (s *server) listCharges(w http.ResponseWriter, r *http.Request) {
	order, ref := r.URL.Query().Get("order_id"), r.URL.Query().Get("reference")
	s.mu.Lock()
	defer s.mu.Unlock()
	found := []charge{} // not nil, so an empty result is [] and not null
	for _, c := range s.charges {
		if (order == "" || c.OrderID == order) && (ref == "" || c.Reference == ref) {
			found = append(found, c)
		}
	}
	writeJSON(w, http.StatusOK, found)
}

func (s *server) setFault(w http.ResponseWriter, r *http.Request) {
	var f fault
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&f); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if !validFault(f.Mode) {
		writeError(w, http.StatusBadRequest, "unknown fault mode")
		return
	}
	s.mu.Lock()
	s.faults[f.OrderID] = f
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, f)
}

func validFault(mode string) bool {
	switch mode {
	case faultNone, faultReject, faultErrorBefore, faultErrorAfter, faultTimeoutBefore, faultTimeoutAfter, faultDropAfter:
		return true
	}
	return false
}

// takeFault returns the active fault and uses up one of its counts.
func (s *server) takeFault(order string) fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range []string{order, ""} {
		if f := s.faults[id]; f.Count > 0 {
			f.Count--
			s.faults[id] = f
			return f
		}
	}
	// Test orders, for a hosted demo where nobody can reach /admin: an order ID
	// such as test-timeout_before-1 always gets that fault.
	if rest, ok := strings.CutPrefix(order, "test-"); ok {
		if mode, _, _ := strings.Cut(rest, "-"); validFault(mode) {
			return fault{Mode: mode, DelayMS: 60_000}
		}
	}
	return fault{Mode: faultNone}
}

func (s *server) reset(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	s.charges, s.byKey, s.faults = nil, map[string]charge{}, map[string]fault{}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// hold waits, but stops early if the caller hangs up.
func hold(r *http.Request, ms int) {
	select {
	case <-time.After(time.Duration(ms) * time.Millisecond):
	case <-r.Context().Done():
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
