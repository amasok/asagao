package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// write_batch and --allow-write (Issue #294 段 2, design.md 7 章 2a): listed only when
// allowed by name; each write checked as its own tool would be, before anything is written.
func TestWriteBatchAllowWrite(t *testing.T) {
	ctx := context.Background()
	// the five tools (update_task narrowed) do not list write_batch
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "update_task:due_on", "add_comment", "create_task", "set_parent", "move_task")
	if slices.Contains(listedTools(t, connectEn(t, s)), "write_batch") {
		t.Error("write_batch listed without being allowed by name")
	}
	s, _ = allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "update_task")
	cs := connectEn(t, s)
	if slices.Contains(listedTools(t, cs), "write_batch") {
		t.Error("write_batch listed with update_task only")
	}
	wantError(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "1002", "due_on": "2026-11-12"}}}}, "write_batch is not allowed")

	// allowed with update_task narrowed: the 2nd write's name is refused, nothing written
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "write_batch", "update_task:due_on")
	cs = connectEn(t, s)
	if !slices.Contains(listedTools(t, cs), "write_batch") {
		t.Fatal("write_batch not listed when allowed")
	}
	before, _, _, _ := st.OutboxCounts(ctx)
	wantError(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "1002", "due_on": "2026-11-12"}},
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "1002", "name": "renamed"}},
	}}, "write 2", "not allowed")
	wantError(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "add_comment", "args": map[string]any{"gid": "1002", "text": "x"}},
	}}, "add_comment", "not allowed")
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
	ls := auditLines(t, path)
	if len(ls) == 0 || ls[0]["tool"] != "write_batch" || ls[0]["event"] != "refused" {
		t.Fatalf("audit = %v", ls)
	}
	// and what is allowed goes through, with its group
	var out WriteBatchOutput
	mustCall(t, cs, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "update_task", "group": "g.1", "args": map[string]any{"gid": "1002", "due_on": "2026-11-12"}}}}, &out)
	if len(out.Writes) != 1 || out.Writes[0].Group != "g.1" {
		t.Fatalf("out = %+v", out)
	}
}

// A group's name that is not 1 to 64 of A-Z a-z 0-9 - _ . is refused; nothing is written.
func TestWriteBatchGroupRefused(t *testing.T) {
	ctx := context.Background()
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.log"))
	cs := connectEn(t, s)
	before, _, _, _ := st.OutboxCounts(ctx)
	for _, g := range []string{"a b", "\x1b[2J", strings.Repeat("g", 65), "user:tui"} {
		wantError(t, cs, "write_batch", map[string]any{"writes": []any{
			map[string]any{"op": "update_task", "args": map[string]any{"gid": "1002", "due_on": "2026-11-12"}},
			map[string]any{"op": "update_task", "group": g, "args": map[string]any{"gid": "1002", "name": "x"}},
		}}, "group")
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}
