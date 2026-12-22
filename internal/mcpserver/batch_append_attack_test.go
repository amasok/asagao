package mcpserver

import (
	"path/filepath"
	"testing"
)

// write_batch's --allow-write (Issue #337) against a key given twice in two cases (both
// are read into one map), a field named by a part of its name, and another field under an
// allowed one: nothing is written.
func TestAttackWriteBatchAllowKeys(t *testing.T) {
	st := confirmFields(t)
	batch := func(args map[string]any) map[string]any {
		args["gid"] = "t1"
		return map[string]any{"writes": []any{map[string]any{"op": "update_task", "args": args}}}
	}
	cs := fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"), "write_batch", "update_task:custom_fields=PR")
	before := outboxCount(t, st)
	for name, args := range map[string]map[string]any{
		"two cases":          {"custom_fields": map[string]any{"PR": "x"}, "CUSTOM_FIELDS": map[string]any{"優先度": "高"}},
		"two cases, swapped": {"CUSTOM_FIELDS": map[string]any{"PR": "x"}, "custom_fields": map[string]any{"優先度": "高"}},
		"part of a name":     {"custom_fields": map[string]any{"優先": "高"}},
		"by gid":             {"custom_fields": map[string]any{"cf1": "高"}},
		"clearing":           {"custom_fields": map[string]any{"cf1": nil}},
		"empty appends":      {"custom_fields": map[string]any{"PR": "x"}, "append_custom_fields": map[string]any{}},
	} {
		if res := call(t, cs, "write_batch", batch(args), nil); !res.IsError {
			t.Errorf("%s: passed", name)
		}
	}
	if n := outboxCount(t, st); n != before {
		t.Errorf("outbox %d -> %d", before, n)
	}
}
