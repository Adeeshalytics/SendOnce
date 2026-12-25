package gateway

import (
	"context"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// FirestoreStore keeps actions in Firestore, one document per action.
type FirestoreStore struct {
	client *firestore.Client
	col    *firestore.CollectionRef
}

func NewFirestoreStore(c *firestore.Client, collection string) *FirestoreStore {
	return &FirestoreStore{client: c, col: c.Collection(collection)}
}

func (f *FirestoreStore) Get(ctx context.Context, id string) (Action, error) {
	snap, err := f.col.Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return Action{}, ErrNotFound
	}
	if err != nil {
		return Action{}, err
	}
	var a Action
	return a, snap.DataTo(&a)
}

func (f *FirestoreStore) Update(ctx context.Context, id string, fn func(Action, bool) (Action, error)) (Action, error) {
	doc := f.col.Doc(id)
	var out Action
	// Firestore reruns this function if another writer got in first.
	err := f.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		var cur Action
		snap, err := tx.Get(doc)
		exists := err == nil
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		if exists {
			if err := snap.DataTo(&cur); err != nil {
				return err
			}
		}
		next, err := fn(cur, exists)
		if err != nil {
			out = cur
			return err
		}
		out = next
		return tx.Set(doc, next)
	})
	return out, err
}

func (f *FirestoreStore) ListState(ctx context.Context, s State, limit int) ([]Action, error) {
	return f.query(ctx, f.col.Where("state", "==", string(s)).Limit(limit))
}

func (f *FirestoreStore) ListDue(ctx context.Context, now time.Time, limit int) ([]Action, error) {
	// A zero DueAt is stored as year 1, so the lower bound leaves it out.
	return f.query(ctx, f.col.Where("due_at", ">", time.Unix(0, 0)).Where("due_at", "<=", now).
		OrderBy("due_at", firestore.Asc).Limit(limit))
}

func (f *FirestoreStore) query(ctx context.Context, q firestore.Query) ([]Action, error) {
	snaps, err := q.Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Action, len(snaps))
	for i, s := range snaps {
		if err := s.DataTo(&out[i]); err != nil {
			return nil, err
		}
	}
	sortByDue(out)
	return out, nil
}
