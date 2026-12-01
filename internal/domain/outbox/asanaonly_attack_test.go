package outbox

import "testing"

// Issue #107 attack: a foreign id hidden where the key list does not look.
func TestForeignRefsAttack(t *testing.T) {
	const gh = "gh:PVTI_lADOABCD1234"
	for _, tc := range []struct {
		name string
		op   Op
	}{
		{"bare github id as task", Op{Kind: KindUpdateTask, TaskGID: "PVTI_x", Payload: map[string]any{"name": "x"}}},
		{"upper-case desk prefix", Op{Kind: KindUpdateTask, TaskGID: "DESK:0123", Payload: map[string]any{}}},
		{"spaces around", Op{Kind: KindUpdateTask, TaskGID: " 1", Payload: map[string]any{}}},
		{"slash in task", Op{Kind: KindUpdateTask, TaskGID: "1/../2", Payload: map[string]any{}}},
		{"empty-prefix local with path", Op{Kind: KindUpdateTask, TaskGID: "local:../x", Payload: map[string]any{}}},
		{"assignee", Op{Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"assignee": gh}}},
		{"followers list of any", Op{Kind: KindDeleteTag, TaskGID: "1", Payload: map[string]any{"tasks": []any{"1", "PR_kwDOx"}}}},
		{"unknown kind with prefix", Op{Kind: Kind("future"), TaskGID: "1", Payload: map[string]any{"x": gh}}},
		{"custom_fields key (create)", Op{Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"name": "x", "custom_fields": map[string]any{"PVTI_x": "1"}}}},
		{"custom_fields key (update)", Op{Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"custom_fields": map[string]any{gh: "1"}}}},
		{"set_custom_field field", Op{Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "PVTI_x", "value": "1"}}},
	} {
		if err := CheckAsanaOnly(tc.op); err == nil {
			t.Errorf("%s: not refused", tc.name)
		}
	}
	// text and legit values are not refused
	for _, op := range []Op{
		{Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"name": gh, "notes": "PVTI_x", "html_notes": "<body>desk:1</body>", "due_on": "2026-12-02", "assignee": "me"}},
		{Kind: KindAddComment, TaskGID: "123", Payload: map[string]any{"html_text": "<body>gh:PVTI_x</body>", "text": "desk:1"}},
		{Kind: KindCreateTask, TaskGID: "local:0123456789abcdef", Payload: map[string]any{"name": "x", "parent": "local:fedcba9876543210", "custom_fields": map[string]any{"1": "PVTI_x text"}}},
		{Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": "PVTI_free text"}},
	} {
		if err := CheckAsanaOnly(op); err != nil {
			t.Errorf("%s %v: refused: %v", op.Kind, op.Payload, err)
		}
	}
}

// The lists inside custom_fields and set_custom_field's value are of gids.
func TestForeignRefsCustomFieldListsAttack(t *testing.T) {
	for name, op := range map[string]Op{
		"multi-enum list":          {Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"custom_fields": map[string]any{"1": []any{"2", "PVTI_x"}}}},
		"[]string list":            {Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"custom_fields": map[string]any{"1": []string{"gh:x"}}}},
		"set_custom_field list":    {Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": []any{"3", "desk:abc"}}},
		"desk key":                 {Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"custom_fields": map[string]any{"desk:abc": "1"}}},
		"local key is not a field": {Kind: KindCreateTask, TaskGID: "local:1", Payload: map[string]any{"custom_fields": map[string]any{"": "1"}}},
	} {
		want := name != "local key is not a field" // an empty key names nothing: only checked not to panic
		err := CheckAsanaOnly(op)
		if want && err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	for name, op := range map[string]Op{
		"list of gids": {Kind: KindUpdateTask, TaskGID: "1", Payload: map[string]any{"custom_fields": map[string]any{"1": []any{"2", "3"}, "4": "free PVTI_x text", "5": 12.5, "6": nil}}},
		"value gids":   {Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": []any{"3"}}},
		"value text":   {Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": "gh:x PVTI_y"}},
		"value number": {Kind: KindSetCustomField, TaskGID: "1", Payload: map[string]any{"field": "2", "value": 3.5}},
	} {
		if err := CheckAsanaOnly(op); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}
