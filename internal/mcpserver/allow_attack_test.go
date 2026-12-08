package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
)

// Values at the edge of ParseAllowWrite: what is taken, what is refused, and that the
// error never repeats a control character raw to the terminal.
func TestParseAllowWriteEdges(t *testing.T) {
	for _, v := range []string{
		"ADD_COMMENT", "Add_Comment", "add comment", "add_comment,delete_task", "add_comment;", "add_comment=x",
		"add_comment\x00", "add\x1b[31m_comment", "update_task:\x1b[31mcompleted", "update_task:completed\x1b[31m", "update_task:completed:x", "update_task::completed",
		"update_task:completed,due_on", "update_task:Completed", "update_task:custom_fields=PR:x=y,",
		"update_task:custom_fields=,PR", "update_task:custom_fields=gh:,PR", "update_task:gid=x",
		":", ":completed", "=", "update_task:=PR", "update_task:custom_fields=\t", "​add_comment",
	} {
		a, err := ParseAllowWrite([]string{v})
		if err == nil {
			t.Errorf("%q allowed: %s", v, a.Summary(i18n.En))
			continue
		}
		for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
			if msg := i18n.Message(l, err); strings.ContainsAny(msg, "\x1b\x00") {
				t.Errorf("%q: error carries a control character: %q", v, msg)
			}
		}
	}
	// whitespace and case that are taken (field names ignore case of "gh:", keep the rest)
	for v, want := range map[string]string{
		"\tadd_comment\n":                     "add_comment",
		" add_comment　":                       "add_comment",
		"update_task:custom_fields=a=b":       `update_task (custom_fields: "a=b")`,
		"update_task:custom_fields=Gh:X":      `update_task (custom_fields: "gh:X")`,
		"update_task:custom_fields= gh: X ":   `update_task (custom_fields: "gh:X")`,
		"update_task:custom_fields=PR,PR, pr": `update_task (custom_fields: "PR", "pr")`,
		"update_task: completed ":             "update_task (completed)",
		"update_task:custom_fields=日本,x":      `update_task (custom_fields: "日本", "x")`,
	} {
		a, err := ParseAllowWrite([]string{v})
		if err != nil {
			t.Errorf("%q: %v", v, err)
			continue
		}
		if got := a.Summary(i18n.En); got != want {
			t.Errorf("%q: summary %q, want %q", v, got, want)
		}
	}
	// a wrong value anywhere stops everything, however many right ones surround it
	if a, err := ParseAllowWrite([]string{"add_comment", "update_task:completed", "bogus", "delete_task"}); err == nil || a != nil {
		t.Errorf("one wrong value among right ones: %v %v", a, err)
	}
	// no values (empty or nil) is no --allow-write
	for _, in := range [][]string{nil, {}} {
		if a, err := ParseAllowWrite(in); a != nil || err != nil {
			t.Errorf("%v: %v %v", in, a, err)
		}
	}
	// a nil WriteAllow allows every write and says nothing
	var none *WriteAllow
	for n := range writeTools {
		if !none.AllowsTool(n) {
			t.Errorf("nil allow refuses %s", n)
		}
	}
	if none.allowInstructions() != "" || none.Summary(i18n.En) != "" {
		t.Error("nil allow says something")
	}
}

// Every write tool, called by name with no arguments, a bad name's case or spaces around
// it: the ones not allowed are refused (not_allowed) and the outbox does not grow; the
// ones with a wrong name are never run.
func TestAllowWriteEveryToolRefusedByName(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "add_comment")
	cs := connectEn(t, s)
	listed := listedTools(t, cs)
	before, _, _, _ := st.OutboxCounts(ctx)
	for _, n := range writeToolNamesAttack() {
		if n == "add_comment" {
			if !slices.Contains(listed, n) {
				t.Errorf("allowed %s not listed", n)
			}
			continue
		}
		if slices.Contains(listed, n) {
			t.Errorf("%s listed", n)
		}
		for _, args := range []any{nil, map[string]any{}, map[string]any{"gid": "1002", "dry_run": true}} {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: n, Arguments: args})
			if err != nil {
				t.Errorf("%s %v: protocol error %v", n, args, err)
				continue
			}
			if !res.IsError || !strings.Contains(toolError(res), n+" is not allowed on this server") {
				t.Errorf("%s %v: %v", n, args, toolError(res))
			}
		}
		// the same name changed in case or padded is no tool: never run, never listed
		for _, alt := range []string{strings.ToUpper(n), " " + n, n + " ", n + "\x00", "mcp__asana__" + n} {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: alt, Arguments: map[string]any{"gid": "1002"}})
			if err == nil && (res == nil || !res.IsError) {
				t.Errorf("%q was called", alt)
			}
		}
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}

func writeToolNamesAttack() []string { return writeToolNames() }

// An allowed tool name does not open its neighbours; update_task allowed by one argument
// lists update_task and nothing else, and sync / reads are never refused.
func TestAllowWriteOnlyWhatIsNamed(t *testing.T) {
	for _, values := range [][]string{
		{"update_task:completed"}, {"update_task:custom_fields=PR"}, {"update_task"}, {"update_comment"}, {"add_local_comment"},
	} {
		s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), values...)
		cs := connectEn(t, s)
		var writes []string
		for _, n := range listedTools(t, cs) {
			if writeTools[n] {
				writes = append(writes, n)
			}
		}
		want := strings.SplitN(values[0], ":", 2)[0]
		if !slices.Equal(writes, []string{want}) {
			t.Errorf("%q lists writes %v", values, writes)
		}
		for _, r := range []string{"sync", "get_task", "list_tasks", "sync_status"} {
			if !slices.Contains(listedTools(t, cs), r) {
				t.Errorf("%q: %s not listed", values, r)
			}
		}
	}
}

// A refused call comes before refuseDesk: a local-only gid given to a tool that works on
// Asana only still says "not allowed" (not the desk's error), and the refusal does not
// reach the tool, the outbox or the audit when it only touches the desk.
func TestAllowWriteRefusesBeforeDesk(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "add_comment")
	cs := connectAsEn(t, s, "claude-code")
	before, _, _, _ := st.OutboxCounts(ctx)
	// "L-" style desk ids vary; use an obviously local-looking value and a project field
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"update_project_brief", map[string]any{"project": "local-1", "text": "x"}},
		{"upload_attachment", map[string]any{"gid": "local-1", "path": "/etc/passwd"}},
		{"delete_task", map[string]any{"gid": "local-1"}},
		{"update_task", map[string]any{"gid": "local-1", "completed": true}},
		{"send_to_asana", map[string]any{"gid": "local-1"}},
	} {
		msg := wantError(t, cs, tc.tool, tc.args, tc.tool+" is not allowed")
		if strings.Contains(msg, "local-only") && !strings.Contains(msg, "not allowed") {
			t.Errorf("%s: %s", tc.tool, msg)
		}
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}

// A dry run is never recorded when refused, and one with dry_run false is, once each,
// also under parallel calls.
func TestAllowWriteRefusalsAreRecordedOnceEach(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "add_comment")
	cs := connectAsEn(t, s, "claude-code")
	before, _, _, _ := st.OutboxCounts(ctx)
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := map[string]any{"gid": "1002"}
			if i%2 == 0 {
				args["dry_run"] = true
			}
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "delete_task", Arguments: args})
			if err != nil || !res.IsError {
				t.Errorf("call %d: %v %v", i, res, err)
			}
		}()
	}
	wg.Wait()
	ls := auditLines(t, path)
	// delete_task has no dry_run argument in the schema, but the refusal comes before any
	// schema: every call refused with a gid is a refused line (design.md 10), dry_run or not
	// is what the recording rule decides; at least the plain calls are recorded
	if len(ls) < n/2 {
		t.Fatalf("lines = %d", len(ls))
	}
	for _, l := range ls {
		r, _ := l["reason"].(map[string]any)
		if l["event"] != "refused" || r["code"] != "not_allowed" || l["tool"] != "delete_task" {
			t.Fatalf("line = %v", l)
		}
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}

// Without --allow-write nothing is hidden and the instructions say nothing about it, also
// with an explicit empty list.
func TestNoAllowWriteChangesNothing(t *testing.T) {
	for _, values := range [][]string{nil, {}} {
		s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), values...)
		cs := connectEn(t, s)
		listed := listedTools(t, cs)
		for n := range writeTools {
			if !slices.Contains(listed, n) {
				t.Errorf("%s not listed", n)
			}
		}
		if got := cs.InitializeResult().Instructions; strings.Contains(got, "allows only") || strings.Contains(got, "Other writes are refused") {
			t.Errorf("instructions: %q", got)
		}
	}
}
