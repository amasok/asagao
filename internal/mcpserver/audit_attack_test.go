package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func listToolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tl := range res.Tools {
		out = append(out, tl.Name)
	}
	return out
}

func rawLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// A client that names itself with control characters, newlines or a very long name is
// still one line in the record, with a bounded and clean by.
func TestAuditAttackClientNameCannotBreakTheLine(t *testing.T) {
	for _, name := range []string{
		"evil\n{\"event\":\"result\",\"by\":\"tui\"}",
		"esc\x1b[2J\x00nul\r ‮",
		strings.Repeat("長い名前", 5000),
		"   ",
		"tui",
	} {
		path := filepath.Join(t.TempDir(), "audit.log")
		cs := connectAs(t, auditServer(t, path), name)
		var out WriteOutput
		mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12"}, &out)
		wantError(t, cs, "update_task", map[string]any{"gid": "99999999", "due_on": "2026-11-12"})
		raw := rawLog(t, path)
		if strings.Count(raw, "\n") != 2 {
			t.Fatalf("name %q: %d lines: %q", name, strings.Count(raw, "\n"), raw)
		}
		for _, bad := range []string{"\x1b", "\x00", "\r", " ", "‮"} {
			if strings.Contains(raw, bad) {
				t.Fatalf("name %q: raw %q in the record", name, bad)
			}
		}
		for _, l := range auditLines(t, path) {
			by, _ := l["by"].(string)
			if !strings.HasPrefix(by, "mcp") || utf8.RuneCountInString(by) > 200 || strings.Contains(by, "\n") {
				t.Fatalf("name %q: by = %q", name, by)
			}
			if by == "tui" || l["event"] == "result" {
				t.Fatalf("name %q forged a writer or event: %v", name, l)
			}
			if l["_size"].(float64) > 8192 {
				t.Fatalf("name %q: line of %v bytes", name, l["_size"])
			}
		}
	}
}

// Huge arguments in every target key keep a refused line small; the target is cut, not the
// line dropped.
func TestAuditAttackHugeTargetsKeepRefusedSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	huge := strings.Repeat("9\n\x1b", 400000)
	wantError(t, cs, "delete_comment", map[string]any{"gid": huge})
	wantError(t, cs, "update_comment", map[string]any{"gid": huge, "text": "x"})
	wantError(t, cs, "rename_section", map[string]any{"project": "p1", "section": huge, "name": "x"})
	wantError(t, cs, "delete_task", map[string]any{"gid": huge})
	raw := rawLog(t, path)
	if len(raw) > 64<<10 {
		t.Fatalf("record is %d bytes", len(raw))
	}
	ls := auditLines(t, path)
	if len(ls) != 4 {
		var tools []any
		for _, l := range ls {
			tools = append(tools, l["tool"])
		}
		t.Fatalf("lines = %d (%v)", len(ls), tools)
	}
	for _, l := range ls {
		if l["event"] != "refused" {
			t.Fatalf("line = %v", l)
		}
	}
}

// A dry run writes nothing, so a dry run that fails is not "refused" either, for every
// tool that has dry_run (design-record.md 2.3).
func TestAuditAttackFailedDryRunIsNotRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_task", map[string]any{"gid": "99999999", "name": "x", "dry_run": true}},
		{"add_comment", map[string]any{"gid": "99999999", "text": "x", "dry_run": true}},
		{"update_comment", map[string]any{"gid": "99999999", "text": "x", "dry_run": true}},
		{"delete_comment", map[string]any{"gid": "99999999", "dry_run": true}},
		{"delete_task", map[string]any{"gid": "99999999", "dry_run": true}},
		{"send_to_asana", map[string]any{"gid": "desk:nothing", "dry_run": true}},
		{"send_to_asana", map[string]any{"gid": "99999999", "dry_run": true}},
		{"send_comment_to_asana", map[string]any{"gid": "99999999", "dry_run": true}},
		// Issue #216
		{"delete_tag", map[string]any{"tag": "99999999", "dry_run": true}},
		{"delete_section", map[string]any{"project": "p1", "section": "99999999", "dry_run": true}},
		{"delete_time_entry", map[string]any{"gid": "99999999", "dry_run": true}},
		{"delete_attachment", map[string]any{"gid": "99999999", "dry_run": true}},
	} {
		call(t, cs, c.tool, c.args, nil) // an error or not: either way, no line
		if ls := auditLines(t, path); len(ls) != 0 {
			t.Errorf("%s %v dry run recorded: %v", c.tool, c.args, ls)
			_ = os.Remove(path)
		}
	}
}

// dry_run does not hide a write the server does not allow: one refused not_allowed line
// for each, for a tool without dry_run and for a dry run of one with it, on Asana's data
// (Issue #204). On the local-only data alone, still no line.
func TestAuditAttackDryRunDoesNotHideNotAllowed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s, _ := allowServer(t, path, "add_comment")
	cs := connectAsEn(t, s, "claude-code")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"delete_section", map[string]any{"project": "p1", "section": "s1", "dry_run": true}},
		{"set_parent", map[string]any{"gid": "1002", "parent": "1001", "dry_run": true}},
		{"mark_notifications", map[string]any{"dry_run": true}},
		{"update_task", map[string]any{"gid": "1002", "custom_fields": map[string]any{"x": "y"}, "dry_run": true}},
		{"delete_task", map[string]any{"gid": "1002", "dry_run": true}},
		{"update_comment", map[string]any{"gid": "c1", "text": "x", "dry_run": true}},
		{"send_comment_to_asana", map[string]any{"gid": "1002", "dry_run": true}},
	} {
		wantError(t, cs, c.tool, c.args, "not allowed")
		ls := auditLines(t, path)
		if len(ls) != 1 {
			t.Fatalf("%s with dry_run: lines = %v", c.tool, ls)
		}
		if r, _ := ls[0]["reason"].(map[string]any); ls[0]["event"] != "refused" || ls[0]["tool"] != c.tool || r["code"] != "not_allowed" {
			t.Fatalf("%s with dry_run: line = %v", c.tool, ls[0])
		}
		_ = os.Remove(path)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": "desk:nothing", "name": "x", "dry_run": true}, "not allowed")
	if ls := auditLines(t, path); len(ls) != 0 {
		t.Fatalf("local-only: lines = %v", ls)
	}
}

// dryRunTools is the tools of remoteWriteTools whose input has dry_run: one added later
// with dry_run would have its dry runs recorded as refused; one listed without it would
// let dry_run hide a refusal.
func TestAuditDryRunToolsMatchTheirInputs(t *testing.T) {
	cs := connectAs(t, auditServer(t, filepath.Join(t.TempDir(), "audit.log")), "claude-code")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tl := range res.Tools {
		if _, ok := remoteWriteTools[tl.Name]; !ok {
			continue
		}
		b, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		_, has := s.Properties["dry_run"]
		if has != dryRunTools[tl.Name] {
			t.Errorf("%s: dry_run in its input %v, in dryRunTools %v", tl.Name, has, dryRunTools[tl.Name])
		}
		seen[tl.Name] = true
	}
	for n := range dryRunTools {
		if !seen[n] {
			t.Errorf("%s of dryRunTools is not a listed write tool", n)
		}
	}
}

// Read tools and tools that are not writes never make a line, whatever fails.
func TestAuditAttackReadToolsMakeNoLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_task", map[string]any{"gid": "99999999"}},
		{"list_tasks", map[string]any{"project": "no such project"}},
		{"search_tasks", map[string]any{}},
		{"get_project", map[string]any{"gid": "nope"}},
	} {
		call(t, cs, c.tool, c.args, nil)
	}
	if ls := auditLines(t, path); len(ls) != 0 {
		t.Fatalf("lines = %v", ls)
	}
}

// A write that queues something and then reports an error is not also refused: one line
// per queued entry, none refused, for a call that succeeded too.
func TestAuditAttackOneCallOneRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	var out WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12", "notes": "n"}, &out)
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	call1 := ls[0]["call"]
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-13"}, &out)
	ls = auditLines(t, path)
	if len(ls) != 2 || ls[1]["call"] == call1 || ls[1]["call"] == nil {
		t.Fatalf("calls must differ: %v", ls)
	}
}

// A tool that is not in remoteWriteTools but writes (a tool added later) would be silent:
// every tool that writes to the outbox must be listed. Here: each tool the server
// registers whose name suggests a write is in remoteWriteTools or is known local-only.
func TestAuditAttackWriteToolsAreListed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	tools := listToolNames(t, cs)
	known := map[string]bool{ // writes, but never to Asana or GitHub, or not an outbox write
		"add_local_comment": true, "copy_to_local": true, "delete_local_project": true, "sync": true,
		"resolve_outbox": true, "link_pull_request": true, "unlink_pull_request": true,
		"rename_view": true, "delete_view": true, // views.toml (Issue #242): their own line, never a refused one
	}
	for _, n := range tools {
		w := false
		for _, p := range []string{"create_", "update_", "delete_", "add_", "move_", "rename_", "set_", "send_", "upload_", "duplicate_", "mark_"} {
			if strings.HasPrefix(n, p) {
				w = true
			}
		}
		if !w || known[n] {
			continue
		}
		if _, ok := remoteWriteTools[n]; !ok {
			t.Errorf("tool %s looks like a write but is not in remoteWriteTools (a refused write of it would not be recorded)", n)
		}
	}
}
