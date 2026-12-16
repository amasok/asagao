package app

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// changesStore serves a record of ids from first to max, with dropped as given.
type changesStore struct {
	fakeQueryStore
	first, max, dropped int64
}

func (c *changesStore) AsanaChangesAfter(_ context.Context, after int64, limit int) (readmodel.AsanaChangesPage, error) {
	p := readmodel.AsanaChangesPage{MaxID: c.max, Dropped: c.dropped}
	for id := max(after+1, c.first); id <= c.max; id++ {
		if limit > 0 && len(p.Rows) == limit {
			p.HasMore = true
			break
		}
		p.Rows = append(p.Rows, readmodel.AsanaChange{ID: id, Op: readmodel.AsanaChangeTaskChanged, TaskGID: "t", Changed: []string{"due"}})
	}
	return p, nil
}

func TestAsanaChangesPages(t *testing.T) {
	ctx := context.Background()
	q := Query{QueryStore: &changesStore{first: 5, max: 9, dropped: 4}}
	at := func(n int64) *int64 { return &n }

	// no after: the newest, newest first, and where to go on from
	p, err := q.AsanaChanges(ctx, AsanaChangesInput{Limit: 2})
	if err != nil || len(p.Items) != 2 || p.Items[0].Seq != 9 || p.NextAfter != 9 || p.Gap {
		t.Fatalf("newest = %+v, %v", p, err)
	}
	// after with a limit: oldest first read, items newest first
	p, err = q.AsanaChanges(ctx, AsanaChangesInput{After: at(5), Limit: 2})
	if err != nil || len(p.Items) != 2 || p.Items[0].Seq != 7 || p.NextAfter != 7 || !p.HasMore || p.Gap {
		t.Fatalf("after 5 = %+v, %v", p, err)
	}
	// rows after 2 were dropped
	if p, _ = q.AsanaChanges(ctx, AsanaChangesInput{After: at(2), Limit: 100}); !p.Gap || p.NextAfter != 9 {
		t.Fatalf("after 2 = %+v", p)
	}
	// past the newest: the store was made again
	if p, _ = q.AsanaChanges(ctx, AsanaChangesInput{After: at(50), Limit: 100}); !p.Gap || len(p.Items) != 5 {
		t.Fatalf("after 50 = %+v", p)
	}
	// wrong input
	for _, in := range []AsanaChangesInput{{Limit: 0}, {Limit: AsanaChangesMaxLimit + 1}, {After: at(-1), Limit: 1}} {
		if _, err := q.AsanaChanges(ctx, in); err == nil {
			t.Errorf("%+v was read", in)
		}
	}
}
