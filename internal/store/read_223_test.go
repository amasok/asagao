package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// Issue #223: ParentGIDs reads the subtasks of several tasks at once, each parent's in the
// order ParentGID reads them.
func TestListTasksParentGIDs223(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	sub := func(gid, name, parent, due string) asana.Task {
		return asana.Task{GID: gid, Name: name, DueOn: due, Workspace: &asana.Ref{GID: "w1"}, Parent: &asana.Ref{GID: parent}}
	}
	if err := s.UpsertTasks(ctx, []asana.Task{
		{GID: "a", Name: "親A", Workspace: &asana.Ref{GID: "w1"}},
		{GID: "b", Name: "親B", Workspace: &asana.Ref{GID: "w1"}},
		sub("a1", "Aの1", "a", "2026-12-12"), sub("a2", "Aの2", "a", "2026-12-10"), sub("a3", "Aの3", "a", ""),
		sub("b1", "Bの1", "b", "2026-12-11"), sub("b2", "Bの2", "b", ""),
		sub("c1", "ほかの子", "c", ""),
	}); err != nil {
		t.Fatal(err)
	}
	gids := func(f TaskFilter) []string {
		t.Helper()
		ts, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range ts {
			out = append(out, x.ParentGID+"/"+x.GID)
		}
		return out
	}
	var each []string
	for _, p := range []string{"a", "b"} {
		each = append(each, gids(TaskFilter{ParentGID: p})...)
	}
	var grouped []string
	all := gids(TaskFilter{ParentGIDs: []string{"a", "b"}})
	for _, p := range []string{"a/", "b/"} {
		for _, g := range all {
			if g[:2] == p {
				grouped = append(grouped, g)
			}
		}
	}
	if len(all) != 5 || !slices.Equal(grouped, each) {
		t.Fatalf("ParentGIDs read %v (by parent %v); want %v", all, grouped, each)
	}
}
