package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// seedTree adds to seed's p1: milestones M1 (11/20) and M2 (11/25), and M3 (11/21) both
// in p1 and under M2; under M1, S2 then S1 (completed, Asana's order) and G under S1.
func seedTree(t *testing.T) *store.Store {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	inP1 := []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "m1", Name: "M1", ResourceSubtype: "milestone", DueOn: "2026-11-20", Assignee: ref("u2"), Workspace: ref("w1"), Memberships: inP1},
		{GID: "m2", Name: "M2", ResourceSubtype: "milestone", DueOn: "2026-11-25", Workspace: ref("w1"), Memberships: inP1},
		{GID: "m3", Name: "M3", ResourceSubtype: "milestone", DueOn: "2026-11-21", Workspace: ref("w1"), Memberships: inP1, Parent: ref("m2")},
		{GID: "s1", Name: "S1", Completed: true, Assignee: ref("u2"), Workspace: ref("w1"), Parent: ref("m1")},
		{GID: "s2", Name: "S2", Assignee: ref("u3"), Workspace: ref("w1"), Parent: ref("m1")},
		{GID: "g", Name: "G", Workspace: ref("w1"), Parent: ref("s1")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSubtaskOrder(ctx, "m1", []string{"s2", "s1"}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestListTasksTypeAndSubtasks(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedTree(t))})

	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "type": "milestone"}, &out)
	if got := names(out.Tasks); !slices.Equal(got, []string{"M1", "M3", "M2"}) {
		t.Errorf("milestones = %v", got)
	}

	// S1 is completed: left out, but G under it is not; M3 only in M2's tree
	out = TasksOutput{}
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "type": "milestone", "include_subtasks": true}, &out)
	if got := names(out.Tasks); !slices.Equal(got, []string{"M1", "S2", "G", "M2", "M3"}) || out.Count != 5 {
		t.Fatalf("tree = %v (%d)", got, out.Count)
	}
	g := out.Tasks[2]
	if len(g.Ancestors) != 2 || g.Ancestors[0].GID != "m1" || g.Ancestors[1].GID != "s1" {
		t.Errorf("G ancestors = %+v", g.Ancestors)
	}
	if s2 := out.Tasks[1]; len(s2.Memberships) != 0 || s2.Assignee == nil || s2.Assignee.GID != "u3" {
		t.Errorf("S2: another's subtask, as Asana has it: %+v", s2)
	}

	out = TasksOutput{}
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "type": "milestone", "include_subtasks": true, "completion": "all"}, &out)
	if got := names(out.Tasks); !slices.Equal(got, []string{"M1", "S2", "S1", "G", "M2", "M3"}) {
		t.Errorf("all = %v", got)
	}

	out = TasksOutput{}
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "type": "milestone", "include_subtasks": true, "limit": 2}, &out)
	if got := names(out.Tasks); !slices.Equal(got, []string{"M1", "S2"}) || !strings.Contains(out.Note, "limit") {
		t.Errorf("limit 2 = %v, note %q", got, out.Note)
	}
}

// The rows alone more than the limit, with nothing under them: still said in note.
func TestListTasksSubtasksCutRows(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))}) // t1..t3, no subtasks
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "include_subtasks": true, "limit": 2}, &out)
	if out.Count != 2 || !strings.Contains(out.Note, "limit") {
		t.Errorf("count %d, note %q", out.Count, out.Note)
	}
	out = TasksOutput{}
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "include_subtasks": true, "limit": 3}, &out)
	if out.Count != 3 || strings.Contains(out.Note, "limit") {
		t.Errorf("exactly the limit: count %d, note %q", out.Count, out.Note)
	}
}

func TestListTasksSubtasksRefused(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedTree(t))})
	for name, args := range map[string]map[string]any{
		"group_by": {"project": "新居", "include_subtasks": true, "group_by": "section"},
		"where":    {"include_subtasks": true, "where": "all"},
		"type":     {"type": "section"},
	} {
		if msg := toolError(call(t, cs, "list_tasks", args, nil)); msg == "" {
			t.Errorf("%s: not refused", name)
		}
	}
}
