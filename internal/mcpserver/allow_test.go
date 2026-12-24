package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// The values --allow-write refuses before the server starts (design.md 2.4), each with
// the words that say why.
func TestParseAllowWriteRefuses(t *testing.T) {
	for _, tc := range []struct {
		values []string
		want   string
	}{
		{[]string{""}, "empty"},
		{[]string{"  "}, "empty"},
		{[]string{"update_tsk"}, "not a write tool"},
		{[]string{"Delete_Task"}, "not a write tool"}, // names are exact
		{[]string{"get_task"}, "a read tool"},
		{[]string{"list_tasks"}, "a read tool"},
		{[]string{"sync"}, "sync (sending and fetching)"},
		{[]string{"update_task:append_custom_fields=gh:PR"}, "custom_fields only"},
		{[]string{"update_task:custom_field=PR"}, `has no argument "custom_field"`},
		{[]string{"update_task:Completed"}, `has no argument "Completed"`},
		{[]string{"update_task:completed=true"}, `after "="`},
		{[]string{"add_comment:text"}, "only update_task can be narrowed"},
		{[]string{"update_task:gid"}, "gid, dry_run and confirm"},
		{[]string{"update_task:dry_run"}, "gid, dry_run and confirm"},
		{[]string{"update_task:confirm"}, "gid, dry_run and confirm"},
		{[]string{"update_task:custom_fields=PR,,Status"}, "a field name is empty"},
		{[]string{"update_task:custom_fields=gh:"}, "a field name is empty"},
		{[]string{"update_task:"}, `nothing after ":"`},
		{[]string{"update_task:custom_fields="}, `nothing after "="`},
		{[]string{"update_task:custom_fields= "}, `nothing after "="`},
		{[]string{"update_task:append_separator"}, "append_separator works only with append_custom_fields"},
		{[]string{"update_task:custom_fields", "update_task:append_separator"}, "append_separator works only"},
		{[]string{"update_task:add_missing_options"}, "add_missing_options works only with custom_fields"},
		{[]string{"update_task:append_custom_fields=PR", "update_task:add_missing_options"}, "add_missing_options works only"},
		{[]string{"add_comment", "nope"}, `"nope"`}, // one wrong value among right ones
	} {
		a, err := ParseAllowWrite(tc.values)
		if err == nil || a != nil {
			t.Errorf("%q: allowed %v", tc.values, a)
			continue
		}
		if msg := i18n.Message(i18n.En, err); !strings.Contains(msg, tc.want) || !strings.Contains(msg, "--allow-write") {
			t.Errorf("%q: %q lacks %q", tc.values, msg, tc.want)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("%q: not in Japanese: %q", tc.values, ja)
		}
	}
}

// The values --allow-write takes, and what they allow: the same tool given twice adds up,
// spaces around are dropped, update_task given whole covers its arguments.
func TestParseAllowWriteAllows(t *testing.T) {
	for _, tc := range []struct {
		values  []string
		summary string
		tools   []string // write tools allowed
	}{
		{nil, "", writeToolNames()},
		{[]string{"add_comment"}, "add_comment", []string{"add_comment"}},
		{[]string{" add_comment ", "add_comment"}, "add_comment", []string{"add_comment"}},
		{[]string{"update_task:completed", "add_comment"}, "add_comment, update_task (completed)", []string{"add_comment", "update_task"}},
		{[]string{"update_task : custom_fields = PR , Status", "update_task:append_custom_fields=PR"},
			`update_task (custom_fields: "PR", "Status"; append_custom_fields: "PR")`, []string{"update_task"}},
		{[]string{"update_task:custom_fields=Status,GH:Status"}, `update_task (custom_fields: "Status", "gh:Status")`, []string{"update_task"}},
		{[]string{"update_task:custom_fields=PR", "update_task:custom_fields"}, "update_task (custom_fields)", []string{"update_task"}},
		{[]string{"update_task:completed", "update_task"}, "update_task", []string{"update_task"}},
		{[]string{"update_task", "update_task:append_separator"}, "update_task", []string{"update_task"}},
		{[]string{"update_task:append_custom_fields=PR", "update_task:append_separator"},
			`update_task (append_custom_fields: "PR"; append_separator)`, []string{"update_task"}},
		{[]string{"update_task:custom_fields=PR", "update_task:add_missing_options"},
			`update_task (custom_fields: "PR"; add_missing_options)`, []string{"update_task"}},
		{[]string{"update_task:custom_fields=a,b"}, `update_task (custom_fields: "a", "b")`, []string{"update_task"}},
		{[]string{"update_task:custom_fields=\x1b[31mX"}, `update_task (custom_fields: "[31mX")`, []string{"update_task"}},
	} {
		a, err := ParseAllowWrite(tc.values)
		if err != nil {
			t.Errorf("%q: %v", tc.values, err)
			continue
		}
		if got := a.Summary(i18n.En); got != tc.summary {
			t.Errorf("%q: summary %q, want %q", tc.values, got, tc.summary)
		}
		var got []string
		for _, n := range writeToolNames() {
			if a.AllowsTool(n) {
				got = append(got, n)
			}
		}
		if !slices.Equal(got, tc.tools) {
			t.Errorf("%q: allows %v, want %v", tc.values, got, tc.tools)
		}
	}
	a, _ := ParseAllowWrite([]string{"update_task:custom_fields=PR,Status", "add_comment"})
	if got := a.Summary(i18n.Ja); got != `add_comment、update_task (custom_fields: "PR"・"Status")` {
		t.Errorf("ja summary %q", got)
	}
}

func writeToolNames() []string {
	var out []string
	for n := range writeTools {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// writeTools is exactly the tools the server registers without --read-only and not with
// it (design.md 3.1): a write tool added without being listed fails here.
func TestWriteToolsAreTheHiddenOnes(t *testing.T) {
	// a store whose plan has every feature (goals, time tracking), and a context folder
	// (get_context): every tool is registered
	uc := wire.UseCases(seedNumeric(t))
	all := &Server{app: uc.ForAgents(), ContextDir: t.TempDir()}
	all.New(context.Background())
	ro := &Server{ReadOnly: true, app: uc.ForAgents(), ContextDir: t.TempDir()}
	ro.New(context.Background())
	var read []string
	for _, n := range ro.registered {
		if n != "sync" {
			read = append(read, n)
		}
	}
	sort.Strings(read)
	var wantRead []string
	for n := range readTools {
		wantRead = append(wantRead, n)
	}
	sort.Strings(wantRead)
	if !slices.Equal(read, wantRead) {
		t.Errorf("read-only server registers %v\nreadTools %v", read, wantRead)
	}
	var hidden []string
	for _, n := range all.registered {
		if !slices.Contains(ro.registered, n) {
			hidden = append(hidden, n)
		}
	}
	sort.Strings(hidden)
	if want := writeToolNames(); !slices.Equal(hidden, want) {
		t.Fatalf("hidden by --read-only %v\nwriteTools %v", hidden, want)
	}
	for _, n := range ro.registered {
		if writeTools[n] {
			t.Errorf("read-only server registers the write tool %s", n)
		}
	}
	// the arguments of update_task, from UpdateTaskInput
	args := updateTaskArgs()
	for _, want := range []string{"gid", "completed", "name", "custom_fields", "append_custom_fields", "append_separator", "add_missing_options", "dry_run", "confirm"} {
		if !slices.Contains(args, want) {
			t.Errorf("updateTaskArgs lacks %s: %v", want, args)
		}
	}
}

// allowServer is an offline server with the store, recording to path, started with
// --allow-write values.
func allowServer(t *testing.T, path string, values ...string) (*Server, *store.Store) {
	t.Helper()
	st := seedNumeric(t)
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	a, err := ParseAllowWrite(values)
	if err != nil {
		t.Fatal(err)
	}
	return &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups"), Audit: log, AllowWrite: a}, st
}

func listedTools(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	var out []string
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, tool.Name)
	}
	return out
}

// The write tools --allow-write does not allow are not listed; the reads and sync are.
func TestAllowWriteListsOnlyAllowed(t *testing.T) {
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "update_task:due_on", "add_comment")
	listed := listedTools(t, connectEn(t, s))
	for _, n := range []string{"update_task", "add_comment", "get_task", "list_tasks", "sync", "list_inbox"} {
		if !slices.Contains(listed, n) {
			t.Errorf("%s not listed", n)
		}
	}
	for _, n := range listed {
		if writeTools[n] && n != "update_task" && n != "add_comment" {
			t.Errorf("%s listed", n)
		}
	}
	// without --allow-write every write tool is listed
	s2, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"))
	listed = listedTools(t, connectEn(t, s2))
	for n := range writeTools {
		if !slices.Contains(listed, n) {
			t.Errorf("no --allow-write: %s not listed", n)
		}
	}
}

// A write tool not allowed, called by name, is refused with what is allowed; nothing is
// queued; the refusal is recorded as not_allowed. The allowed one works.
func TestAllowWriteRefusesByName(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "update_task:due_on", "add_comment")
	cs := connectAsEn(t, s, "claude-code")
	before, _, _, _ := st.OutboxCounts(ctx)
	wantError(t, cs, "delete_task", map[string]any{"gid": "1002"},
		"delete_task is not allowed on this server", "add_comment, update_task (due_on)", "Nothing was written")
	wantError(t, cs, "create_task", map[string]any{"name": "x"}, "create_task is not allowed")
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
	ls := auditLines(t, path)
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	r, _ := l["reason"].(map[string]any)
	tg, _ := l["target"].(map[string]any)
	if l["event"] != "refused" || l["by"] != "mcp:claude-code" || l["tool"] != "delete_task" || l["call"] == nil ||
		r["code"] != "not_allowed" || !strings.Contains(r["message"].(string), "delete_task is not allowed") ||
		tg["gid"] != "1002" {
		t.Fatalf("line = %v", l)
	}
	if ls[1]["tool"] != "create_task" {
		t.Fatalf("line = %v", ls[1])
	}

	// a dry run not allowed is recorded too, so that dry_run cannot hide the attempt
	// (Issue #204); a call on the local-only data alone is refused, not recorded
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c1", "dry_run": true}, "delete_comment is not allowed")
	wantError(t, cs, "add_local_comment", map[string]any{"gid": "1002", "text": "x"}, "add_local_comment is not allowed")
	if ls := auditLines(t, path); len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	} else if r, _ := ls[2]["reason"].(map[string]any); ls[2]["event"] != "refused" || ls[2]["tool"] != "delete_comment" || r["code"] != "not_allowed" {
		t.Fatalf("dry run line = %v", ls[2])
	}

	// a name that is no tool stays the SDK's error
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "Delete_Task", Arguments: map[string]any{"gid": "1002"}})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatal("Delete_Task was called")
	}

	// update_task narrowed to arguments refuses those not allowed (stage 2), on a local-only
	// task and as a dry run too
	for _, args := range []map[string]any{
		{"gid": "1002", "name": "x"},
		{"gid": "desk:nothing", "name": "x"},
		{"gid": "1002", "custom_fields": map[string]any{"x": "y"}, "dry_run": true},
		{"gid": "1002", "due_on": "2026-11-12", "completed": true},
	} {
		wantError(t, cs, "update_task", args, "not allowed on this server")
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("narrowed update_task: outbox %d -> %d", before, after)
	}
	// three lines: the local-only task is not recorded, the dry run is (Issue #204)
	if ls := auditLines(t, path); len(ls) != 6 {
		t.Fatalf("lines = %v", ls)
	} else {
		for _, l := range ls[3:] {
			if r, _ := l["reason"].(map[string]any); l["tool"] != "update_task" || r["code"] != "not_allowed" {
				t.Fatalf("line = %v", l)
			}
		}
	}

	// update_task allowed whole works
	s2, st2 := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "update_task")
	cs2 := connectEn(t, s2)
	before2, _, _, _ := st2.OutboxCounts(ctx)
	var out WriteOutput
	mustCall(t, cs2, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12"}, &out)
	if after, _, _, _ := st2.OutboxCounts(ctx); after != before2+1 {
		t.Fatalf("allowed write: outbox %d -> %d", before2, after)
	}
}

// The refusal is in the server's language.
func TestAllowWriteRefusalInJapanese(t *testing.T) {
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "add_comment")
	cs := connect(t, s)
	wantError(t, cs, "delete_task", map[string]any{"gid": "1002"},
		"この MCP サーバーでは delete_task を使えません", "許されているのは add_comment だけです")
}

// The instructions end with what --allow-write allows; without it they do not say so.
func TestAllowWriteInstructions(t *testing.T) {
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "update_task:custom_fields=Status", "update_task:append_custom_fields=PR")
	got := connectEn(t, s).InitializeResult().Instructions
	want := "This server allows only these writes (set when it was started; tools cannot change them):\n  " +
		`update_task (custom_fields: "Status"; append_custom_fields: "PR"). Other writes are refused.`
	if !strings.Contains(got, want) {
		t.Fatalf("instructions end %q", got[max(0, len(got)-300):])
	}
	s2, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"))
	if got := connectEn(t, s2).InitializeResult().Instructions; strings.Contains(got, "allows only these writes") {
		t.Fatal("said without --allow-write")
	}
}

// The fields --allow-write names that the cache has no field for (by gid or name, any case).
func TestUnknownAllowedFields(t *testing.T) {
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.log"),
		"update_task:custom_fields=priority,f9,Nope,gh:Status", "update_task:append_custom_fields=PR")
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []model.CustomFieldSetting{
		{GID: "s1", CustomField: model.CustomField{GID: "f1", Name: " Priority ", ResourceSubtype: "text"}},
		{GID: "s2", CustomField: model.CustomField{GID: "f9", Name: "Other", ResourceSubtype: "text"}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.UnknownAllowedFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Nope", "gh:Status", "PR"}; !slices.Equal(got, want) {
		t.Fatalf("unknown %v, want %v", got, want)
	}
}

// RefusalCode says not_allowed for a write --allow-write refused.
func TestWriteNotAllowedIsNotAllowed(t *testing.T) {
	err := error(&WriteNotAllowedError{Tool: "delete_task"})
	if !errors.Is(err, app.ErrWriteNotAllowed) || app.RefusalCode(err) != audit.ReasonNotAllowed {
		t.Fatal(app.RefusalCode(err))
	}
}
