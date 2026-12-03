package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #151 段 4 through MCP: send_to_asana of a task placed in an Asana project, with no
// destination, sends it there with its local values; dropped_fields tells the subtasks'
// kept; with_subtask_fields sends them too.
func TestSendPlacedThroughMCP(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	on := true
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{GID: "s1", CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "低", Enabled: &on}}}},
	}); err != nil {
		t.Fatal(err)
	}
	cs := connectAs(t, deskServer(t, st), "claude-code")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "棚", "local_only": true, "project": "p1", "section": "手続き"}, &w)
	g := w.TaskGID
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "高"}}, nil)
	mustCall(t, cs, "create_task", map[string]any{"name": "測る", "local_only": true, "parent": g}, &w)
	sub := w.TaskGID
	mustCall(t, cs, "update_task", map[string]any{"gid": sub, "custom_fields": map[string]any{"優先度": "低"}}, nil)

	var dry SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": g, "dry_run": true}, &dry)
	if p := dry.DryRun; p == nil || len(p.Tasks) != 2 || len(p.DroppedFields) != 1 || p.DroppedFields[0].Reason != desk.DroppedSubtask ||
		p.DroppedFields[0].Field != "優先度" || p.SubtaskFieldsKept != 1 {
		t.Fatalf("dry run %+v", dry.DryRun)
	}
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": g, "dry_run": true, "with_subtask_fields": true}, &dry)
	if p := dry.DryRun; len(p.DroppedFields) != 0 || len(p.SubtaskProjects) != 1 || p.SubtaskProjects[0].ProjectGID != "p1" {
		t.Fatalf("dry run with subtask fields %+v", dry.DryRun)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("the dry runs queued %d", len(ops))
	}

	var out SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": g}, &out)
	if len(out.Moved) != 2 || len(out.DroppedFields) != 1 {
		t.Errorf("send %+v", out)
	}
	ops, _ := st.ListOps(ctx)
	got := map[string]map[string]any{}
	for _, op := range ops {
		if op.Kind == outbox.KindCreateTask {
			got[op.TaskName] = op.Payload
		}
	}
	if p := got["棚"]; p == nil || p["project"] != "p1" || p["section"] != "s2" {
		t.Fatalf("the create %+v", got)
	} else if cf, _ := p["custom_fields"].(map[string]any); cf["cf1"] != "o1" {
		t.Errorf("custom_fields %+v", p["custom_fields"])
	}
	if p := got["測る"]; p == nil || p["custom_fields"] != nil || p["project"] != nil {
		t.Errorf("the subtask's create %+v", p)
	}
}
