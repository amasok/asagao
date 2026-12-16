package mcpserver

import (
	"encoding/json"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Attacks on list_task_changes (Issue #279 stage 2b): wrong types, edges, --tool-prefix.

func TestTaskChangesAttackWrongTypes(t *testing.T) {
	cs := connectEn(t, taskChangesStore(t))
	for _, args := range []map[string]any{
		{"after": "5"}, {"after": 1.5}, {"after": 1e30}, {"after": true}, {"after": []int{1}},
		{"after": json.Number("9223372036854775808")}, {"after": -1},
		{"limit": "5"}, {"limit": 1.5}, {"limit": 1e30}, {"limit": true}, {"limit": 0}, {"limit": 501}, {"limit": -1},
		{"limit": json.Number("9223372036854775808")},
		{"since": "2026-12-15T00:00:00Z"}, {"unknown": 1}, {"After": 1},
	} {
		if res := call(t, cs, "list_task_changes", args, nil); !res.IsError {
			t.Errorf("%v: no error (%v)", args, res.StructuredContent)
		}
	}
}

func TestTaskChangesAttackEdgesAccepted(t *testing.T) {
	cs := connectEn(t, taskChangesStore(t))
	read := func(args map[string]any) app.AsanaChangesPage {
		t.Helper()
		var p app.AsanaChangesPage
		mustCall(t, cs, "list_task_changes", args, &p)
		return p
	}
	if p := read(map[string]any{"after": int64(1) << 52}); !p.Gap || len(p.Items) != 3 || p.NextAfter != 3 {
		t.Errorf("huge after = %+v", p)
	}
	if p := read(map[string]any{"limit": 500}); len(p.Items) != 3 {
		t.Errorf("limit 500 = %+v", p)
	}
	if p := read(map[string]any{"limit": 1}); len(p.Items) != 1 || p.Items[0].Seq != 3 || p.NextAfter != 3 {
		t.Errorf("limit 1 = %+v", p)
	}
	if p := read(map[string]any{"after": nil, "limit": nil}); len(p.Items) != 3 || p.Gap {
		t.Errorf("nulls = %+v", p)
	}
	if p := read(map[string]any{"after": 3}); len(p.Items) != 0 || p.Gap || p.NextAfter != 3 {
		t.Errorf("after newest = %+v", p)
	}
	if p := read(map[string]any{"after": 0, "limit": 1}); len(p.Items) != 1 || p.Items[0].Seq != 1 || !p.HasMore || p.NextAfter != 1 {
		t.Errorf("paging = %+v", p)
	}
}

func TestTaskChangesAttackToolPrefix(t *testing.T) {
	s := taskChangesStore(t)
	s.ToolPrefix = toolPrefix(t, "asagao_")
	cs := connectEn(t, s)
	var p app.AsanaChangesPage
	mustCall(t, cs, "asagao_list_task_changes", nil, &p)
	if len(p.Items) != 3 {
		t.Errorf("prefixed call = %+v", p)
	}
	if res, err := cs.CallTool(t.Context(), callParams("list_task_changes", nil)); err == nil && !res.IsError {
		t.Error("the unprefixed name is served with --tool-prefix")
	}
}
