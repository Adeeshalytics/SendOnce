package gateway

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

var ErrNotFound = errors.New("action not found")

// Store saves actions. Update is the only way to change one.
type Store interface {
	Get(ctx context.Context, id string) (Action, error)

	// Update reads an action, passes it to fn and saves what fn returns, all in
	// one transaction. If fn returns an error, nothing is saved. fn can run more
	// than once, so it must not have side effects.
	Update(ctx context.Context, id string, fn func(cur Action, exists bool) (Action, error)) (Action, error)

	// ListState returns actions in one state.
	ListState(ctx context.Context, s State, limit int) ([]Action, error)

	// ListDue returns actions whose DueAt has passed, oldest first.
	ListDue(ctx context.Context, now time.Time, limit int) ([]Action, error)
}

// MemStore keeps actions in memory. It is for tests: a restart loses everything.
type MemStore struct {
	mu      sync.Mutex
	actions map[string]Action
}

func NewMemStore() *MemStore { return &MemStore{actions: map[string]Action{}} }

func (m *MemStore) Get(_ context.Context, id string) (Action, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.actions[id]
	if !ok {
		return Action{}, ErrNotFound
	}
	return a, nil
}

func (m *MemStore) Update(_ context.Context, id string, fn func(Action, bool) (Action, error)) (Action, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.actions[id]
	next, err := fn(cur, ok)
	if err != nil {
		return cur, err
	}
	m.actions[id] = next
	return next, nil
}

func (m *MemStore) ListState(_ context.Context, s State, limit int) ([]Action, error) {
	return m.list(limit, func(a Action) bool { return a.State == s }), nil
}

func (m *MemStore) ListDue(_ context.Context, now time.Time, limit int) ([]Action, error) {
	return m.list(limit, func(a Action) bool { return !a.DueAt.IsZero() && !a.DueAt.After(now) }), nil
}

func (m *MemStore) list(limit int, keep func(Action) bool) []Action {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Action
	for _, a := range m.actions {
		if keep(a) {
			out = append(out, a)
		}
	}
	sortByDue(out)
	return out[:min(limit, len(out))]
}

func sortByDue(as []Action) {
	slices.SortFunc(as, func(a, b Action) int {
		if c := a.DueAt.Compare(b.DueAt); c != 0 {
			return c
		}
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
}
