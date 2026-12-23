package mcpserver

import (
	"path/filepath"
	"testing"
)

// write_batch's appends and --allow-write (Issue #337, openspec agent-info design.md 2.3):
// the fields appended to are allowed by append_custom_fields only, those set by
// custom_fields only, whatever the key's case or the field is named by.
func TestWriteBatchAllowAppends(t *testing.T) {
	st := confirmFields(t)
	write := func(args map[string]any) map[string]any {
		args["gid"] = "t1"
		return map[string]any{"op": "update_task", "args": args}
	}
	pr := func(v any) map[string]any { return map[string]any{"PR": v} }
	batch := func(ws ...any) map[string]any { return map[string]any{"writes": ws} }

	cs := fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"), "write_batch", "update_task:append_custom_fields=PR")
	before := outboxCount(t, st)
	ok := write(map[string]any{"append_custom_fields": pr("B")})
	for name, bad := range map[string]map[string]any{
		"set":                 write(map[string]any{"custom_fields": pr("x")}),
		"set by gid":          write(map[string]any{"custom_fields": map[string]any{"cf4": "x"}}),
		"set and append":      write(map[string]any{"append_custom_fields": pr("B"), "custom_fields": map[string]any{"優先度": "高"}}),
		"set, another case":   write(map[string]any{"Custom_Fields": pr("x")}),
		"set, both cases":     write(map[string]any{"append_custom_fields": pr("B"), "CUSTOM_FIELDS": map[string]any{"優先度": "高"}}),
		"another argument":    write(map[string]any{"append_custom_fields": pr("B"), "name": "x"}),
		"separator and a set": write(map[string]any{"append_custom_fields": pr("B"), "append_separator": "newline", "custom_fields": map[string]any{"優先度": nil}}),
	} {
		res := call(t, cs, "write_batch", batch(ok, bad), nil)
		if !res.IsError {
			t.Errorf("%s: passed", name)
		}
	}
	wantError(t, cs, "write_batch", batch(write(map[string]any{"custom_fields": pr("x")}), ok), "write 1", "not allowed")
	wantError(t, cs, "write_batch", batch(ok, write(map[string]any{"custom_fields": map[string]any{"優先度": "高"}})), "write 2", "not allowed")
	if n := outboxCount(t, st); n != before {
		t.Fatalf("refused: outbox %d -> %d", before, n)
	}
	var out WriteBatchOutput
	mustCall(t, cs, "write_batch", batch(write(map[string]any{"Append_Custom_Fields": map[string]any{"cf4": "B"}, "append_separator": "newline"})), &out)
	if len(out.Writes) != 1 || outboxCount(t, st) != before+1 {
		t.Fatalf("out = %+v", out)
	}

	// custom_fields=PR does not allow an append; another field is not allowed either
	cs = fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"), "write_batch", "update_task:custom_fields=PR")
	wantError(t, cs, "write_batch", batch(write(map[string]any{"append_custom_fields": pr("C")})), "write 1", "not allowed")
	wantError(t, cs, "write_batch", batch(write(map[string]any{"Append_Custom_Fields": pr("C")})), "write 1", "not allowed")
	cs = fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"), "write_batch", "update_task:append_custom_fields=メモ")
	wantError(t, cs, "write_batch", batch(write(map[string]any{"append_custom_fields": pr("C")})), "write 1", "not allowed")
	wantError(t, cs, "write_batch", batch(write(map[string]any{"append_custom_fields": map[string]any{"cf4": "C"}})), "write 1", "not allowed")
	if n := outboxCount(t, st); n != before+1 {
		t.Fatalf("refused: outbox %d", n)
	}
}
