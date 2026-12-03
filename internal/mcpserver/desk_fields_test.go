package mcpserver

import (
	"context"
	"strings"
	"testing"
)

// Issue #151 段 3 through MCP: update_task's custom_fields on a local-only task placed in
// Asana project p1 (its fields), kept on this computer; one in a local project has none.
func TestDeskFieldsThroughMCP(t *testing.T) {
	st := seedFields(t)
	cs := connectAs(t, deskServer(t, st), "claude-code")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "棚を測る", "local_only": true, "project": "p1"}, &w)
	g := w.TaskGID

	var up WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "高", "見積": 3}}, &up)
	if !up.LocalOnly || up.Sent {
		t.Errorf("update: %+v", up)
	}
	// With other fields in the same call.
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "name": "棚を測り直す", "custom_fields": map[string]any{"締切": "2026-12-24"}}, &up)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if got.Task == nil || got.Task.Name != "棚を測り直す" {
		t.Fatalf("get_task: %+v", got.Task)
	}
	for name, want := range map[string]string{"優先度": "高", "見積": "3.0", "締切": "2026-12-24"} {
		if f := fieldByName(t, got.Task, name); f.Display != want {
			t.Errorf("%s: %+v", name, f)
		}
	}
	// An option to add, a field of elsewhere: refused, nothing written.
	wantError(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "最優先"}, "add_missing_options": true}, "option")
	wantError(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"どこにもない": "x"}}, "custom_fields")
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("outbox: %+v", ops)
	}
	// A name the store refuses (too long), or dates out of order, with a value: nothing is
	// written, not the value either.
	wantError(t, cs, "update_task", map[string]any{"gid": g, "name": strings.Repeat("あ", 1025), "custom_fields": map[string]any{"優先度": "中"}})
	wantError(t, cs, "update_task", map[string]any{"gid": g, "start_on": "2026-12-31", "due_on": "2026-12-01", "custom_fields": map[string]any{"優先度": "中"}})
	// A bad value with a good name: the name is not written.
	wantError(t, cs, "update_task", map[string]any{"gid": g, "name": "書かれない", "custom_fields": map[string]any{"見積": "多い"}})
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if f := fieldByName(t, got.Task, "優先度"); f.Display != "高" || got.Task.Name != "棚を測り直す" {
		t.Errorf("half written: %s / %+v", got.Task.Name, f)
	}

	// A local-only task of a local project: custom_fields is what it lacks.
	mustCall(t, cs, "create_task", map[string]any{"name": "メモ", "local_only": true}, &w)
	msg := wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "custom_fields": map[string]any{"優先度": "高"}}, "custom_fields")
	if !strings.Contains(msg, "local-only") {
		t.Errorf("unplaced: %q", msg)
	}
}
