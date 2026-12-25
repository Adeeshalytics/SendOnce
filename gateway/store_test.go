package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
)

// Both stores must pass the same tests.
func TestStores(t *testing.T) {
	t.Run("memory", func(t *testing.T) { testStore(t, NewMemStore()) })
	t.Run("firestore", func(t *testing.T) {
		if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
			t.Skip("FIRESTORE_EMULATOR_HOST is not set")
		}
		c, err := firestore.NewClient(context.Background(), "demo-sendonce")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		testStore(t, NewFirestoreStore(c, fmt.Sprintf("test-%d", time.Now().UnixNano())))
	})
}

func testStore(t *testing.T, s Store) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if _, err := s.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing: err = %v, want ErrNotFound", err)
	}

	want := Action{ID: "a", State: Unknown, Payload: `{"n":1}`, LeaseVersion: 3, DueAt: now, FirstSendAt: now,
		Releases: []Release{{By: "ana", At: now, Why: "w"}}, Confirmation: &Confirmation{By: "ana", At: now, Why: "w"}, History: []Event{{At: now, State: Unknown}}}
	put := func(id string, a Action) {
		t.Helper()
		a.ID = id
		if _, err := s.Update(ctx, id, func(_ Action, exists bool) (Action, error) {
			if exists {
				return a, errors.New("should not exist yet")
			}
			return a, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	put("a", want)
	got, err := s.Get(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip changed the action:\n got %+v\nwant %+v", got, want)
	}

	boom := errors.New("boom")
	cur, err := s.Update(ctx, "a", func(a Action, _ bool) (Action, error) { a.LeaseVersion = 99; return a, boom })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
	if saved, _ := s.Get(ctx, "a"); saved.LeaseVersion != 3 || cur.LeaseVersion != 99 && cur.LeaseVersion != 3 {
		t.Errorf("a failed update was saved: %+v", saved)
	}

	put("later", Action{State: Pending, DueAt: now.Add(time.Hour)})
	put("earlier", Action{State: Pending, DueAt: now.Add(-time.Hour)})
	put("done", Action{State: Succeeded})
	due, err := s.ListDue(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 || due[0].ID != "earlier" || due[1].ID != "a" {
		t.Errorf("due = %v", ids(due))
	}
	pending, err := s.ListState(ctx, Pending, 10)
	if err != nil || len(pending) != 2 {
		t.Errorf("pending = %v, err = %v", ids(pending), err)
	}

	// Concurrent updates must not lose each other.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := s.Update(ctx, "done", func(a Action, _ bool) (Action, error) { a.Attempt++; return a, nil }); err != nil {
				t.Errorf("concurrent update: %v", err)
			}
		})
	}
	wg.Wait()
	if a, _ := s.Get(ctx, "done"); a.Attempt != 8 {
		t.Errorf("attempt = %d after 8 concurrent updates", a.Attempt)
	}
}

func ids(as []Action) (out []string) {
	for _, a := range as {
		out = append(out, a.ID)
	}
	return out
}
