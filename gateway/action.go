// Package gateway records each external action before sending it, so a crash,
// retry or timeout does not silently repeat it.
package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

type State string

const (
	Pending   State = "PENDING"   // recorded, nothing sent yet
	Sending   State = "SENDING"   // saved before the provider is called
	Succeeded State = "SUCCEEDED" // the provider confirmed it
	Failed    State = "FAILED"    // it did not happen, or a human released it
	Unknown   State = "UNKNOWN"   // it may or may not have happened
)

// Reason says why an action is FAILED.
type Reason string

const (
	NotSent         Reason = "NOT_SENT"          // the request never left the gateway
	Rejected        Reason = "REJECTED"          // the provider refused it
	ReleasedByHuman Reason = "RELEASED_BY_HUMAN" // a person's decision, not proof
)

// Action is one row in the store.
type Action struct {
	ID          string `firestore:"id"`
	Caller      string `firestore:"caller"`
	Provider    string `firestore:"provider"`
	Name        string `firestore:"name"` // such as charge or charge:deposit
	BusinessKey string `firestore:"business_key"`
	Payload     string `firestore:"payload"`
	PayloadHash string `firestore:"payload_hash"`

	State   State  `firestore:"state"`
	Reason  Reason `firestore:"reason"`
	Detail  string `firestore:"detail"` // short explanation, never a payload
	Result  string `firestore:"result"` // what the provider returned
	Attempt int    `firestore:"attempt"`

	// KeyNumber is part of the provider key. It only goes up after REJECTED.
	KeyNumber int `firestore:"key_number"`
	// FirstSendAt is when a request with the current provider key may first
	// have left. Zero means nothing was ever sent with this key.
	FirstSendAt time.Time `firestore:"first_send_at"`

	LeaseVersion int       `firestore:"lease_version"`
	LeaseUntil   time.Time `firestore:"lease_until"`

	// DueAt is when recovery should look at this action. Zero means never.
	DueAt  time.Time `firestore:"due_at"`
	Checks int       `firestore:"checks"` // recovery tries since it became UNKNOWN

	// NotFoundAt is when a lookup last found nothing. Evidence, not proof.
	NotFoundAt time.Time `firestore:"not_found_at"`
	// RiskAccepted means a person confirmed that a retry may be a duplicate.
	RiskAccepted bool      `firestore:"risk_accepted"`
	Releases     []Release `firestore:"releases"`
	// Confirmation is set when a person, not the provider, settled the action.
	Confirmation *Confirmation `firestore:"confirmation"`
	History      []Event       `firestore:"history"`

	CreatedAt time.Time `firestore:"created_at"`
	UpdatedAt time.Time `firestore:"updated_at"`
}

// Release records who released an UNKNOWN, when and why.
type Release struct {
	By           string    `firestore:"by" json:"by"`
	At           time.Time `firestore:"at" json:"at"`
	Why          string    `firestore:"why" json:"why"`
	RiskAccepted bool      `firestore:"risk_accepted" json:"risk_accepted"`
}

// Confirmation records who said that an UNKNOWN did happen, when and why.
type Confirmation struct {
	By  string    `firestore:"by" json:"by"`
	At  time.Time `firestore:"at" json:"at"`
	Why string    `firestore:"why" json:"why"`
}

// Event is one state change.
type Event struct {
	At      time.Time `firestore:"at" json:"at"`
	State   State     `firestore:"state" json:"state"`
	Reason  Reason    `firestore:"reason" json:"reason,omitempty"`
	Attempt int       `firestore:"attempt" json:"attempt"`
	Detail  string    `firestore:"detail" json:"detail,omitempty"`
}

// ProviderKey is the idempotency key for the current attempt. It is built from
// the ID, so every retry of the same send produces the same key.
func (a Action) ProviderKey() string {
	return fmt.Sprintf("so-%s-%d", a.ID[:32], a.KeyNumber)
}

func (a Action) settled() bool { return a.State == Succeeded || a.State == Failed }

// to moves the action to a new state and writes the change to its history.
func (a Action) to(s State, r Reason, detail string, now time.Time) Action {
	a.State, a.Reason, a.Detail, a.UpdatedAt = s, r, detail, now
	a.History = append(a.History[:len(a.History):len(a.History)],
		Event{At: now, State: s, Reason: r, Attempt: a.Attempt, Detail: detail})
	return a
}

// actionID hashes the four fields that make a key unique. Each field is written
// with its length first, so ("ab","c") and ("a","bc") cannot collide.
func actionID(caller, provider, name, businessKey string) string {
	h := sha256.New()
	for _, f := range []string{caller, provider, name, businessKey} {
		fmt.Fprintf(h, "%d:%s", len(f), f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// canonicalPayload re-encodes a JSON object with sorted keys, so spacing and
// key order do not make two equal payloads look different.
func canonicalPayload(raw []byte) (payload, hash string, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep numbers exactly as written
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return "", "", errors.New("payload must be a JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", "", errors.New("payload must be a single JSON object")
	}
	out, err := json.Marshal(obj) // Marshal sorts map keys
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(out)
	return string(out), hex.EncodeToString(sum[:]), nil
}
