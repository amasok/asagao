package store

import (
	"context"
	"maps"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// The sidebar's counts are those of the lists of incomplete tasks.
func TestOpenCounts(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	mine, in, err := s.OpenCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mine != 2 || !maps.Equal(in, map[string]int{"p1": 3}) { // (p2's only task is completed)
		t.Errorf("mine %d, in projects %v", mine, in)
	}
	no := false
	for p, n := range in {
		ts, err := s.ListTasks(ctx, TaskFilter{ProjectGID: p, Completed: &no})
		if err != nil || len(ts) != n {
			t.Errorf("%s: %d counted, %d listed (%v)", p, n, len(ts), err)
		}
	}
	if err := s.UpsertTasks(ctx, []asana.Task{{GID: "t4", Name: "年末調整", Assignee: &asana.Ref{GID: "me"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p2"}}, {Project: &asana.Ref{GID: "p1"}}}}}); err != nil {
		t.Fatal(err)
	}
	if mine, in, err = s.OpenCounts(ctx); err != nil || mine != 3 || !maps.Equal(in, map[string]int{"p1": 4, "p2": 1}) {
		t.Errorf("a task open again, in two projects: mine %d, %v, %v", mine, in, err)
	}
}

// Before the first sync nothing is mine: not the tasks of nobody.
func TestOpenCountsBeforeSync(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if err := s.UpsertTasks(context.Background(), []asana.Task{{GID: "t", Name: "だれのでもない"}}); err != nil {
		t.Fatal(err)
	}
	if mine, in, err := s.OpenCounts(context.Background()); err != nil || mine != 0 || len(in) != 0 {
		t.Errorf("mine %d, %v, %v", mine, in, err)
	}
}
