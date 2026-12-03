package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #151 stage 3a through MCP: who wrote, limits, the Asana task's own path, words of refusal.
func TestDeskFieldsMCPAttack(t *testing.T) {
	ctx := context.Background()
	st := seedFields(t)
	text := model.CustomFieldSetting{GID: "s4", CustomField: model.CustomField{GID: "cf4", Name: "メモ", ResourceSubtype: "text"}}
	on := true
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{GID: "s1", CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s2", CustomField: model.CustomField{GID: "cf2", Name: "見積", ResourceSubtype: "number", Precision: 1}},
		text,
	}); err != nil {
		t.Fatal(err)
	}
	srv := deskServer(t, st)
	a := connectAs(t, srv, "agent-a")
	var w WriteOutput
	mustCall(t, a, "create_task", map[string]any{"name": "棚を測る", "local_only": true, "project": "p1"}, &w)
	g := w.TaskGID
	mustCall(t, a, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"見積": 1}}, nil)

	b := connectAs(t, deskServer(t, st), "agent-b\x1b[2J")
	mustCall(t, b, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"メモ": "b が書いた"}}, nil)

	rows, err := st.DeskExport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, f := range rows.Fields {
		by[f.FieldGID] = f.ChangedBy
	}
	if by["cf2"] != "mcp:agent-a" {
		t.Errorf("cf2 by %q", by["cf2"])
	}
	if !strings.HasPrefix(by["cf4"], "mcp:agent-b") || strings.ContainsAny(by["cf4"], "\x1b") {
		t.Errorf("cf4 by %q", by["cf4"])
	}
	// Clearing is by the one who clears.
	mustCall(t, b, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"見積": nil}}, nil)

	// Limits through the tool: the exact text goes, one over does not, and nothing else of the call is written.
	mustCall(t, a, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"メモ": strings.Repeat("あ", 1024)}}, nil)
	wantError(t, a, "update_task", map[string]any{"gid": g, "name": "変えない",
		"custom_fields": map[string]any{"見積": 9, "メモ": strings.Repeat("あ", 1025)}}, "長すぎ")
	var got GetTaskOutput
	mustCall(t, a, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if got.Task.Name == "変えない" {
		t.Error("the name was written though custom_fields failed")
	}
	if f := fieldByName(t, got.Task, "見積"); f.Value != nil {
		t.Errorf("見積 written by a refused call: %+v", f)
	}

	// An Asana task's value still goes through the outbox, not the desk.
	var up WriteOutput
	mustCall(t, a, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"見積": 2}}, &up)
	if up.LocalOnly {
		t.Errorf("an Asana task reported local-only: %+v", up)
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 {
		t.Errorf("outbox: %+v", ops)
	}
	// A local project's task: refused in words that name the cause.
	mustCall(t, a, "create_task", map[string]any{"name": "メモ", "local_only": true}, &w)
	for _, cf := range []map[string]any{{"優先度": "高"}, {"優先度": nil}} {
		msg := wantError(t, a, "update_task", map[string]any{"gid": w.TaskGID, "custom_fields": cf}, "custom_fields")
		if !strings.Contains(msg, "local-only") {
			t.Errorf("unplaced %v: %q", cf, msg)
		}
	}
}
