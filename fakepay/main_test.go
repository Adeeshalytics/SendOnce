package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateCharge(t *testing.T) {
	srv := newServer()

	body := `{"order_id":"order-123","amount_cents":5000}`
	req := httptest.NewRequest(http.MethodPost, "/charges", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body)
	}

	var got struct {
		ID          string `json:"id"`
		OrderID     string `json:"order_id"`
		AmountCents int    `json:"amount_cents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response is not valid JSON: %v; body: %s", err, rec.Body)
	}
	if got.ID == "" {
		t.Error("id is empty, want a charge ID")
	}
	if got.OrderID != "order-123" {
		t.Errorf("order_id = %q, want %q", got.OrderID, "order-123")
	}
	if got.AmountCents != 5000 {
		t.Errorf("amount_cents = %d, want 5000", got.AmountCents)
	}
}
