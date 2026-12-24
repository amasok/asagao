package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

func listTree(t *testing.T, s *Server, extra map[string]any) TasksOutput {
	t.Helper()
	args := map[string]any{"project": "新居", "type": "milestone", "include_subtasks": true}
	for k, v := range extra {
		args[k] = v
	}
	var out TasksOutput
	if res := call(t, connect(t, s), "list_tasks", args, &out); res.IsError {
		t.Fatal(toolError(res))
	}
	return out
}

// The limit counts every row: exactly the number of rows is not cut, one less is; a
// limit of n is the first n of the unlimited list.
func TestAttackSubtasksLimitEdge(t *testing.T) {
	s := &Server{app: wire.AgentUseCases(seedTree(t))}
	all := listTree(t, s, nil)
	n := len(all.Tasks)
	for lim := 1; lim <= n+1; lim++ {
		out := listTree(t, s, map[string]any{"limit": lim})
		want := min(lim, n)
		if len(out.Tasks) != want || !slices.Equal(names(out.Tasks), names(all.Tasks)[:want]) {
			t.Errorf("limit %d: %v", lim, names(out.Tasks))
		}
		if cut := strings.Contains(out.Note, "limit"); cut != (lim < n) {
			t.Errorf("limit %d of %d: note %q", lim, n, out.Note)
		}
	}
}

// A queued delete hides the subtask and what is under it.
func TestAttackSubtasksDeletedHidden(t *testing.T) {
	st := seedTree(t)
	if _, err := st.DeleteTaskLocal(context.Background(), "s1", time.Now()); err != nil {
		t.Fatal(err)
	}
	out := listTree(t, &Server{app: wire.AgentUseCases(st)}, map[string]any{"completion": "all"})
	for _, n := range names(out.Tasks) {
		if n == "S1" || n == "G" {
			t.Errorf("%s listed under a queued delete: %v", n, names(out.Tasks))
		}
	}
	if !slices.Contains(names(out.Tasks), "S2") {
		t.Errorf("S2 lost: %v", names(out.Tasks))
	}
}

// A loop in the cache (m1 under g, under s1, under m1): ends, nothing twice.
func TestAttackSubtasksLoop(t *testing.T) {
	st := seedTree(t)
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "m1", Name: "M1", ResourceSubtype: "milestone", Parent: &asana.Ref{GID: "g"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	out := listTree(t, &Server{app: wire.AgentUseCases(st)}, map[string]any{"completion": "all"})
	seen := map[string]bool{}
	for _, tk := range out.Tasks {
		if seen[tk.GID] {
			t.Errorf("%s twice: %v", tk.GID, names(out.Tasks))
		}
		seen[tk.GID] = true
	}
	if !seen["m1"] || !seen["m2"] {
		t.Errorf("rows lost in a loop: %v", names(out.Tasks))
	}
}

// Local (desk) project, group_by, and where=local with subtasks are refused, with no text from
// the agent's other arguments echoed raw.
func TestAttackSubtasksRefusedCombos(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedTree(t))})
	for name, args := range map[string]map[string]any{
		"desk project": {"project": "desk:x", "include_subtasks": true},
		"where local":  {"where": "desk", "include_subtasks": true},
		"group_by":     {"group_by": "project", "include_subtasks": true},
	} {
		res := call(t, cs, "list_tasks", args, nil)
		if !res.IsError {
			t.Errorf("%s: not refused", name)
		}
	}
}

// out: the reply carries no task, and an agent's name with control characters is not echoed,
// whatever the reason for the refusal (also a long name, a NUL, a name on get_task).
func TestAttackOutNameNotEchoed(t *testing.T) {
	s, _ := outServer(t)
	cs := connect(t, s)
	for _, n := range []string{"\x1b[31mred.json", "a\x00b.json", "‮evil.json", strings.Repeat("x", 300) + ".json", "a\nb.json", "\x9b2J.json"} {
		for _, tool := range []string{"list_tasks", "get_task"} {
			args := map[string]any{"out": n}
			if tool == "get_task" {
				args["gid"] = "m1"
				args["offline"] = true
			}
			res := call(t, cs, tool, args, nil)
			if !res.IsError {
				t.Errorf("%s %q: accepted", tool, n)
				continue
			}
			msg := toolError(res)
			if strings.ContainsAny(msg, "\x1b\x00\x9b‮") || strings.Contains(msg, strings.Repeat("x", 100)) {
				t.Errorf("%s %q: echoed: %q", tool, n, msg)
			}
		}
	}
}
