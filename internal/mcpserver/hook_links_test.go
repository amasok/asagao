package mcpserver

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// update_task with nothing but an Asana task's local projects works on the desk only:
// the hook allows it. Any other key, a key in another case, a value of another type, or a
// duplicate key keeps it asking (Issue #313, design-tests.md 17).
func TestHookAllowsLocalProjectsOnly(t *testing.T) {
	const asana = "1209000000000001"
	allow := func(in map[string]any) bool {
		return AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__update_task", in)
	}
	for _, in := range []map[string]any{
		{"gid": asana, "add_local_projects": []any{"desk:0123456789abcdef"}},
		{"gid": asana, "remove_local_projects": []any{"作業メモ"}},
		{"gid": asana, "add_local_projects": []any{"a"}, "remove_local_projects": []any{}},
	} {
		if !allow(in) {
			t.Errorf("%v: not allowed", in)
		}
	}
	for name, in := range map[string]map[string]any{
		"another key":           {"gid": asana, "add_local_projects": []any{"a"}, "completed": true},
		"notes":                 {"gid": asana, "add_local_projects": []any{"a"}, "notes": "x"},
		"upper case key":        {"gid": asana, "ADD_LOCAL_PROJECTS": []any{"a"}},
		"upper case and real":   {"gid": asana, "add_local_projects": []any{"a"}, "Completed": true},
		"Gid":                   {"Gid": asana, "add_local_projects": []any{"a"}},
		"no list":               {"gid": asana},
		"no gid":                {"add_local_projects": []any{"a"}},
		"empty gid":             {"gid": "", "add_local_projects": []any{"a"}},
		"gid not a string":      {"gid": 1209, "add_local_projects": []any{"a"}},
		"list a string":         {"gid": asana, "add_local_projects": "a"},
		"list of objects":       {"gid": asana, "add_local_projects": []any{map[string]any{"name": "x"}}},
		"list null":             {"gid": asana, "add_local_projects": nil},
		"custom_fields as well": {"gid": asana, "add_local_projects": []any{"a"}, "custom_fields": map[string]any{"x": "y"}},
	} {
		if allow(in) {
			t.Errorf("%s: allowed", name)
		}
	}
	// a duplicate key is refused before the rules (the hook's input as JSON)
	dup := []byte(`{"tool_name":"mcp__asana__update_task","tool_input":{"gid":"1209000000000001","add_local_projects":["a"],"add_local_projects":["b"],"completed":true}}`)
	if !app.DuplicateKeys(dup) {
		t.Error("a duplicate key was not found")
	}
}
