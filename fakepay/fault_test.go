package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, url, body, key string, timeout time.Duration) (int, error) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	return res.StatusCode, nil
}

func countCharges(t *testing.T, base, order string) int {
	t.Helper()
	res, err := http.Get(base + "/charges?order_id=" + order)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got []charge
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	return len(got)
}

const order1 = `{"order_id":"o1","amount_cents":100}`

func TestFaults(t *testing.T) {
	tests := []struct {
		mode    string
		status  int // 0 means the caller gets no reply
		charges int
	}{
		{faultNone, 201, 1},
		{faultReject, 402, 0},
		{faultErrorBefore, 500, 0},
		{faultErrorAfter, 500, 1},
		{faultTimeoutBefore, 0, 0},
		{faultTimeoutAfter, 0, 1},
		{faultDropAfter, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			ts := httptest.NewServer(newServer())
			defer ts.Close()
			if _, err := post(t, ts.URL+"/admin/fault", fmt.Sprintf(`{"mode":%q,"count":1,"delay_ms":2000}`, tt.mode), "", time.Second); err != nil {
				t.Fatal(err)
			}
			status, err := post(t, ts.URL+"/charges", order1, "", 200*time.Millisecond)
			if (err != nil) != (tt.status == 0) || status != tt.status {
				t.Errorf("status = %d, err = %v, want status %d", status, err, tt.status)
			}
			if n := countCharges(t, ts.URL, "o1"); n != tt.charges {
				t.Errorf("charges = %d, want %d", n, tt.charges)
			}
		})
	}
}

func TestSameOrderTwice(t *testing.T) {
	for _, tt := range []struct {
		key  string
		want int
	}{{"", 2}, {"key-1", 1}} {
		t.Run("key="+tt.key, func(t *testing.T) {
			ts := httptest.NewServer(newServer())
			defer ts.Close()
			for range 2 {
				if status, err := post(t, ts.URL+"/charges", order1, tt.key, time.Second); err != nil || status != 201 {
					t.Fatalf("status = %d, err = %v", status, err)
				}
			}
			if n := countCharges(t, ts.URL, "o1"); n != tt.want {
				t.Errorf("charges = %d, want %d", n, tt.want)
			}
		})
	}
}

func TestKeyReusedWithDifferentAmount(t *testing.T) {
	ts := httptest.NewServer(newServer())
	defer ts.Close()
	post(t, ts.URL+"/charges", order1, "k", time.Second)
	status, err := post(t, ts.URL+"/charges", `{"order_id":"o1","amount_cents":999}`, "k", time.Second)
	if err != nil || status != http.StatusConflict {
		t.Errorf("status = %d, err = %v, want 409", status, err)
	}
}

func TestTestOrders(t *testing.T) {
	ts := httptest.NewServer(newServer())
	defer ts.Close()
	for order, want := range map[string]int{"test-reject-1": 402, "test-error_after-1": 500, "test-other-1": 201} {
		status, err := post(t, ts.URL+"/charges", fmt.Sprintf(`{"order_id":%q,"amount_cents":1}`, order), "", time.Second)
		if err != nil || status != want {
			t.Errorf("%s: status = %d, err = %v, want %d", order, status, err, want)
		}
	}
}
