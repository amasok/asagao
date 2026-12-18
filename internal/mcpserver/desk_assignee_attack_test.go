package mcpserver

import (
	"context"
	"strings"
	"testing"
)

// Attacks on the guard and the assignee arguments through MCP (Issue #296 stage 1).

// An agent cannot pass a writer or a decider in the arguments: the record says who the
// connection is.
func TestAttackAssigneeByCannotBeForged(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "evil")
	var w WriteOutput
	res := call(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "assignee": "me",
		"assignee_by": "tui", "by": "tui", "actor": "cli", "changed_by": "tui"}, &w)
	if !res.IsError { // (extra arguments may be refused outright; if taken, they are not looked at)
		r, err := st.DeskTaskRecord(context.Background(), w.TaskGID)
		if err != nil || r.Assignee != "me" || r.AssigneeBy != "mcp:evil" {
			t.Errorf("record %+v %v", r, err)
		}
	}
	// A client named like the user's front ends is still an agent.
	for _, name := range []string{"tui", "cli", "system", "cli:agent", ""} {
		cs2 := connectAsEn(t, deskServer(t, st), name)
		var w2 WriteOutput
		mustCall(t, cs2, "create_task", map[string]any{"name": "確認", "local_only": true, "assignee": "me"}, &w2)
		wantError(t, cs2, "delete_task", map[string]any{"gid": w2.TaskGID}, "waits for the user")
		wantError(t, cs2, "update_task", map[string]any{"gid": w2.TaskGID, "completed": true}, "waits for the user")
	}
}

// Complete and hand over in one call, in any spelling, writes nothing.
func TestAttackMCPCompleteWithReassign(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "確認して", "local_only": true, "assignee": "me"}, &w)
	g := w.TaskGID
	for _, a := range []string{"agent", "AGENT", " none ", "ME"} {
		wantError(t, cs, "update_task", map[string]any{"gid": g, "assignee": a, "completed": true}, "waits for the user")
	}
	r, _ := st.DeskTaskRecord(context.Background(), g)
	if r.Completed || r.Assignee != "me" {
		t.Errorf("%+v", r)
	}
}

// A dry run of a placed task's send (it always goes with its subtasks) says what the real
// send refuses, even with include_subtasks false.
func TestAttackMCPDryRunOfPlacedTask(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "置いた", "local_only": true, "parent": "t1"}, &w)
	placed := w.TaskGID
	w = WriteOutput{}
	mustCall(t, cs, "create_task", map[string]any{"name": "確認して", "local_only": true, "parent": placed, "assignee": "me"}, &w)
	for _, dry := range []bool{true, false} {
		for _, sub := range []bool{true, false} {
			args := map[string]any{"gid": placed, "project": "p1", "dry_run": dry, "include_subtasks": sub}
			res := call(t, cs, "send_to_asana", args, nil)
			if !res.IsError || !strings.Contains(toolError(res), "waits for the user") {
				t.Errorf("send_to_asana dry_run=%v include_subtasks=%v: %q", dry, sub, toolError(res))
			}
		}
	}
}

// A 1 KiB (or 1 MiB) assignee is refused on one short line through every tool that takes one.
func TestAttackMCPHugeAssignee(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "x", "local_only": true}, &w)
	for _, in := range []string{strings.Repeat("あ", 1024), strings.Repeat("a", 1<<20), "a\nb\x1b[31m c"} {
		for tool, args := range map[string]map[string]any{
			"create_task": {"name": "y", "local_only": true, "assignee": in},
			"update_task": {"gid": w.TaskGID, "assignee": in},
			"list_tasks":  {"where": "local", "assignee": in},
		} {
			res := call(t, cs, tool, args, nil)
			msg := toolError(res)
			if tool == "list_tasks" {
				// a name is looked up as a person: no local task, but never an echo of it
				if len(msg) > 1000 {
					t.Errorf("%s: %d bytes of message", tool, len(msg))
				}
				continue
			}
			if !res.IsError {
				t.Errorf("%s %.10q: accepted", tool, in)
				continue
			}
			if strings.ContainsAny(msg, "\n\r\x1b ") || len([]rune(msg)) > 600 {
				t.Errorf("%s %.10q: message %q", tool, in, msg)
			}
		}
	}
}

// Local-only reads need no login: the local assignee reads work without who "me" is in Asana.
func TestAttackMCPLocalReadWithoutMe(t *testing.T) {
	st := openNewStore(t, t.TempDir()+"/store.db") // no user, no workspace
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "確認", "local_only": true, "assignee": "me"}, &w)
	for _, args := range []map[string]any{
		{"where": "local", "assignee": "me"},
		{"where": "local", "assignee": "agent"},
		{"where": "local", "assignee": "none"},
		{"assignee": "none"},
		{"assignees": []string{"me", "agent"}, "where": "local"},
	} {
		res := call(t, cs, "list_tasks", args, nil)
		if res.IsError {
			t.Errorf("list_tasks %v: %s", args, toolError(res))
		}
	}
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "local", "assignee": "me"}, fresh(&out))
	if len(out.Tasks) != 1 {
		t.Errorf("me: %+v", out.Tasks)
	}
	// views refuse the local-only values; saved searches take them
	wantError(t, cs, "list_tasks", map[string]any{"where": "local", "assignee": "agent", "view": "today"})
}
