package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A local task's own assignee through MCP (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee
// design.md 10 章 2・4・7).

func TestDeskAssigneeMCP(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput

	// The agent's tasks are the agent's; me is the user's, and the note says so.
	mustCall(t, cs, "create_task", map[string]any{"name": "手順", "local_only": true}, &w)
	own := w.TaskGID
	if strings.Contains(w.Note, "the assignee is now me") {
		t.Errorf("own task noted as the user's: %q", w.Note)
	}
	w = WriteOutput{}
	mustCall(t, cs, "create_task", map[string]any{"name": "確認して", "local_only": true, "assignee": "me"}, &w)
	asked := w.TaskGID
	if !strings.Contains(w.Note, "the assignee is now me (the user)") {
		t.Errorf("create me: note %q", w.Note)
	}
	for g, want := range map[string]string{own: "agent", asked: "me"} {
		r, err := st.DeskTaskRecord(context.Background(), g)
		if err != nil || r.Assignee != want || r.AssigneeBy != "mcp:test" {
			t.Errorf("%s: %+v %v, want %s", g, r, err, want)
		}
	}
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "assignee": "u2"}, "me, agent or none only")

	// The list: its own assignee, narrowed by it.
	listed := func(args map[string]any) []string {
		var out TasksOutput
		mustCall(t, cs, "list_tasks", args, fresh(&out))
		var got []string
		for _, tk := range out.Tasks {
			got = append(got, tk.GID)
		}
		slices.Sort(got)
		return got
	}
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "local", "assignee": "agent"}, fresh(&out))
	if len(out.Tasks) != 1 || out.Tasks[0].GID != own || out.Tasks[0].LocalAssignee != "agent" || out.Tasks[0].LocalAssigneeBy != "mcp:test" {
		t.Errorf("where local, agent: %+v", out.Tasks)
	}
	// agent without where lists the local tasks too (and no Asana task)
	if got := listed(map[string]any{"assignee": "agent"}); !slices.Equal(got, []string{own}) {
		t.Errorf("agent without where: %v", got)
	}
	if got := listed(map[string]any{"assignees": []string{"none"}}); len(got) != 0 {
		t.Errorf("none without where: %v", got)
	}
	wantError(t, cs, "list_tasks", map[string]any{"where": "asana", "assignee": "agent"}, "local")
	wantError(t, cs, "list_tasks", map[string]any{"where": "github", "assignees": []string{"none"}}, "local")

	// What the agent may not do to the task it gave the user.
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_task", map[string]any{"gid": asked, "completed": true}},
		{"update_task", map[string]any{"gid": asked, "assignee": "agent"}},
		{"update_task", map[string]any{"gid": asked, "assignee": ""}},
		{"delete_task", map[string]any{"gid": asked}},
		{"delete_task", map[string]any{"gid": asked, "dry_run": true}}, // (the dry run says so too)
		{"send_to_asana", map[string]any{"gid": asked, "project": "p1", "dry_run": true}},
		{"send_to_asana", map[string]any{"gid": asked, "project": "p1"}},
	} {
		wantError(t, cs, c.tool, c.args, "waits for the user (me) to check it", "--blocking-agent")
	}
	r, err := st.DeskTaskRecord(context.Background(), asked)
	if err != nil || r.Completed || r.Assignee != "me" || r.SentTo != "" {
		t.Errorf("after the refusals: %+v %v", r, err)
	}
	// It may rename it, and give its own task to the user.
	mustCall(t, cs, "update_task", map[string]any{"gid": asked, "name": "確認して 2"}, &w)
	w = WriteOutput{}
	mustCall(t, cs, "update_task", map[string]any{"gid": own, "assignee": "me"}, &w)
	if !strings.Contains(w.Note, "the assignee is now me (the user)") {
		t.Errorf("update me: note %q", w.Note)
	}
}
