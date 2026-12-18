package mcpserver

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// A local task's kind through the MCP tools (Issue #293, openspec/changes/desk-milestone
// design.md 9 章 2・3・10・11).
func TestDeskMilestoneMCP(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	var d WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "設計の合意", "local_only": true, "resource_subtype": "milestone"}, &d)
	kind := func() string {
		t.Helper()
		r, err := st.DeskTaskRecord(ctx, d.TaskGID)
		if err != nil {
			t.Fatal(err)
		}
		return r.ResourceSubtype
	}
	if kind() != "milestone" {
		t.Fatalf("created as %q", kind())
	}
	ts, err := st.DeskTasks(ctx, readmodel.TaskFilter{Subtype: "milestone"})
	if err != nil || len(ts) != 1 {
		t.Fatalf("list %+v %v", ts, err)
	}
	// an approval, a custom type and a milestone with a start date are refused: nothing made
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": "approval"}, "resource_subtype", "task or a milestone")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": "バグ"}, "resource_subtype")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": "milestone",
		"start_on": "2026-12-01", "due_on": "2026-12-05"}, "start")
	if all, _ := st.DeskTasks(ctx, readmodel.TaskFilter{}); len(all) != 1 {
		t.Fatalf("made %d tasks", len(all))
	}

	// changed back and forth; an approval and approval_status are refused
	mustCall(t, cs, "update_task", map[string]any{"gid": d.TaskGID, "resource_subtype": "default_task"}, nil)
	if kind() != "default_task" {
		t.Fatalf("changed to %q", kind())
	}
	mustCall(t, cs, "update_task", map[string]any{"gid": d.TaskGID, "resource_subtype": "milestone"}, nil)
	if kind() != "milestone" {
		t.Fatalf("changed to %q", kind())
	}
	wantError(t, cs, "update_task", map[string]any{"gid": d.TaskGID, "resource_subtype": "approval"}, "resource_subtype:")
	wantError(t, cs, "update_task", map[string]any{"gid": d.TaskGID, "approval_status": "approved"}, "approval_status")
	wantError(t, cs, "update_task", map[string]any{"gid": d.TaskGID, "start_on": "2026-12-01"}, "milestone")
	if kind() != "milestone" {
		t.Fatalf("refused but changed to %q", kind())
	}
}

// 9 章 10: a server that does not allow update_task's resource_subtype does not make a
// local milestone either (a local task without a type is still made).
func TestDeskMilestoneMCPAllowWrite(t *testing.T) {
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.jsonl"), "create_task", "update_task:name")
	cs := connectAsEn(t, s, "claude-code")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": "milestone"}, "resource_subtype")
	if all, _ := st.DeskTasks(context.Background(), readmodel.TaskFilter{}); len(all) != 0 {
		t.Fatalf("made %+v", all)
	}
	mustCall(t, cs, "create_task", map[string]any{"name": "ok", "local_only": true}, nil)
}
