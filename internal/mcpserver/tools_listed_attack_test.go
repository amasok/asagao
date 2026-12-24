package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on Issue #314 段 1 (design.md 3, 4, 6): a tool the server does not list, called by
// name, writes nothing anywhere.

// A core server refuses save_view, resolve_outbox, update_comment and create_section sent
// straight to tools/call, whatever the shape of the arguments (even the wrong ones: the
// refusal comes before the arguments are read): nothing reaches the store, the outbox,
// views.toml or Asana.
func TestToolsListedAttackDirectCallsWriteNothing(t *testing.T) {
	asana := newDeskAsana(t)
	st := seedNumeric(t)
	views := filepath.Join(t.TempDir(), "views.toml")
	s := &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "core"),
		Views:     config.ViewFile{Path: views},
		BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			return asana.syncer(st)(context.Background())
		}, nil)}
	cs := connectAsEn(t, s, "claude-code")

	calls := []struct {
		tool string
		args []map[string]any
	}{
		{"save_view", []map[string]any{{"project": "1001", "name": "x"}, {}, {"project": 5, "name": []int{1}}, {"project": "1001", "name": "x", "overwrite": true}}},
		{"resolve_outbox", []map[string]any{{"id": 1, "action": "discard"}, {}, {"id": "x", "action": 3}}},
		{"update_comment", []map[string]any{{"gid": "c1", "text": "x"}, {}, {"gid": "c1", "text": "x", "dry_run": true}}},
		{"create_section", []map[string]any{{"project": "1001", "name": "x"}, {}, {"project": "1001", "name": 7}}},
	}
	for _, c := range calls {
		for _, a := range c.args {
			wantError(t, cs, c.tool, a, "is not on this server", "Nothing was done")
		}
	}
	if reqs := asana.requests(); len(reqs) != 0 {
		t.Fatalf("Asana got %v", reqs)
	}
	if _, err := os.Stat(views); !os.IsNotExist(err) {
		t.Fatalf("views.toml: %v", err)
	}
	if p, c, f, _ := st.OutboxCounts(context.Background()); p+c+f != 0 {
		t.Fatalf("outbox %d %d %d", p, c, f)
	}
	if awaiting, _, _ := st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("approvals %d", awaiting)
	}
}

// The groups hold the same way for a server of one group, and a name in another case or with
// spaces is not a way round: it is an unknown tool, and nothing is written.
func TestToolsListedAttackNameVariants(t *testing.T) {
	asana := newDeskAsana(t)
	st := seedNumeric(t)
	s := &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "core"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			return asana.syncer(st)(context.Background())
		}, nil)}
	cs := connectAsEn(t, s, "claude-code")
	for _, name := range []string{"UPDATE_COMMENT", " update_comment", "update_comment ", "asagao_update_comment", "update_comment\x00"} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{"gid": "c1", "text": "x"}})
		if err == nil && (res == nil || !res.IsError) {
			t.Errorf("%q was not refused", name)
		}
	}
	if reqs := asana.requests(); len(reqs) != 0 {
		t.Fatalf("Asana got %v", reqs)
	}
}

// write_batch is not refused by the group of its writes (design.md 3.3): on a core server a
// set_parent (project) works in it; with --allow-write that names write_batch but not
// set_parent, it is refused as not allowed, as before groups.
func TestToolsListedAttackWriteBatchSetParent(t *testing.T) {
	batch := map[string]any{"writes": []any{
		map[string]any{"op": "set_parent", "args": map[string]any{"gid": "t2", "parent": "t1"}},
	}}

	s := auditServer(t, filepath.Join(t.TempDir(), "audit.log"))
	s.Tools = toolSet(t, "core")
	cs := connectAsEn(t, s, "claude-code")
	res := call(t, cs, "write_batch", batch, nil)
	if res.IsError {
		t.Fatalf("core, no --allow-write: %s", toolError(res))
	}

	allow, err := ParseAllowWrite([]string{"write_batch", "add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	s = auditServer(t, filepath.Join(t.TempDir(), "audit.log"))
	s.Tools = toolSet(t, "core")
	s.AllowWrite = allow
	if added := s.Tools.AddAllowed(allow); slices.Contains(added, "set_parent") {
		t.Fatalf("added = %v", added)
	}
	cs = connectAsEn(t, s, "claude-code")
	res = call(t, cs, "write_batch", batch, nil)
	msg := toolError(res)
	if !res.IsError || !strings.Contains(msg, "set_parent") || !strings.Contains(msg, "not allowed") ||
		strings.Contains(msg, "not on this server") {
		t.Fatalf("allow-write without set_parent: %q", msg)
	}
	if names := listedNames(t, cs); slices.Contains(names, "set_parent") {
		t.Fatalf("set_parent listed: %v", names)
	}

	// allowed by name: it is listed too (design.md 3.2) and works in the batch
	allow, err = ParseAllowWrite([]string{"write_batch", "set_parent"})
	if err != nil {
		t.Fatal(err)
	}
	s = auditServer(t, filepath.Join(t.TempDir(), "audit.log"))
	s.Tools = toolSet(t, "core")
	s.Tools.AddAllowed(allow)
	s.AllowWrite = allow
	cs = connectAsEn(t, s, "claude-code")
	if names := listedNames(t, cs); !slices.Contains(names, "set_parent") {
		t.Fatalf("set_parent not listed: %v", names)
	}
	if res := call(t, cs, "write_batch", batch, nil); res.IsError {
		t.Fatalf("allowed set_parent: %s", toolError(res))
	}
}

// --allow-write save_view with the core group: save_view is listed, can be called and writes
// views.toml; no other view tool is listed, and the other write tools of core stay refused
// as not allowed.
func TestToolsListedAttackAllowWriteSaveView(t *testing.T) {
	allow, err := ParseAllowWrite([]string{"save_view"})
	if err != nil {
		t.Fatal(err)
	}
	set := toolSet(t, "core")
	if added := set.AddAllowed(allow); !slices.Equal(added, []string{"save_view"}) {
		t.Fatalf("added = %v", added)
	}
	path := filepath.Join(t.TempDir(), "views.toml")
	s := &Server{app: wire.AgentUseCases(seedViews(t)), Tools: set, AllowWrite: allow, Views: config.ViewFile{Path: path},
		BackupDir: filepath.Join(filepath.Dir(path), "backups")}
	cs := connectEn(t, s)
	names := listedNames(t, cs)
	for _, n := range []string{"list_views", "delete_view", "list_saved_searches", "run_saved_search", "list_my_sections"} {
		if slices.Contains(names, n) {
			t.Errorf("%s is listed", n)
		}
	}
	if !slices.Contains(names, "save_view") || !slices.Contains(names, "list_tasks") {
		t.Fatalf("names = %v", names)
	}
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, &saved)
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "v") {
		t.Fatalf("views.toml = %q, %v", b, err)
	}
	// a tool of the group not allowed nor listed is refused as before
	wantError(t, cs, "delete_view", map[string]any{"project": "新居", "number": 1}, "not allowed")
	wantError(t, cs, "update_task", map[string]any{"gid": "1001", "name": "x"}, "not allowed")
}

// The refused line of a not-listed call keeps the inner name of the tool under --tool-prefix,
// and get_project_brief (removed) is answered with its replacement under the prefix, for the
// public name; it writes no line (a read).
func TestToolsListedAttackPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s := auditServer(t, path)
	s.Tools = toolSet(t, "core")
	s.ToolPrefix, _ = ParseToolPrefix("asagao_")
	cs := connectAsEn(t, s, "claude-code")

	wantError(t, cs, "asagao_update_comment", map[string]any{"gid": "c1", "text": "x"},
		"asagao_update_comment is not on this server", `"comment_edit"`)
	ls := auditLines(t, path)
	if len(ls) != 1 || ls[0]["tool"] != "update_comment" || ls[0]["event"] != "refused" {
		t.Fatalf("lines = %v", ls)
	}
	if r, _ := ls[0]["reason"].(map[string]any); r["code"] != "tool_not_listed" {
		t.Fatalf("reason = %v", ls[0]["reason"])
	}

	msg := wantError(t, cs, "asagao_get_project_brief", map[string]any{"project": "1001"}, "get_project")
	if strings.Contains(msg, "not on this server") {
		t.Fatalf("a removed tool is not a group's: %q", msg)
	}
	if n := len(auditLines(t, path)); n != 1 {
		t.Fatalf("lines = %d, get_project_brief wrote one", n)
	}
}

// A dry run of a tool of remoteWriteTools that has one, called on a server that does not
// list it, writes no refused line (the rule of the record: a dry run writes nothing); a call
// that is not a dry run does, and so does dry_run on a tool without one (Issue #204).
func TestToolsListedAttackDryRunWritesNoRefusedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s := auditServer(t, path)
	s.Tools = toolSet(t, "core")
	cs := connectAsEn(t, s, "claude-code")

	wantError(t, cs, "update_comment", map[string]any{"gid": "c1", "text": "x", "dry_run": true}, "is not on this server")
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c1", "dry_run": true}, "is not on this server")
	wantError(t, cs, "delete_section", map[string]any{"section": "s1", "dry_run": true}, "is not on this server")
	if ls := auditLines(t, path); len(ls) != 0 {
		t.Fatalf("a dry run wrote %v", ls)
	}
	wantError(t, cs, "update_comment", map[string]any{"gid": "c1", "text": "x", "dry_run": false}, "is not on this server")
	wantError(t, cs, "create_section", map[string]any{"project": "1001", "name": "x", "dry_run": true}, "is not on this server")
	if ls := auditLines(t, path); len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
}

// approvalRig is a server whose writes wait for approval (the flag), with a record, over a
// made-up Asana that counts every request.
func approvalRig(t *testing.T, tools ...string) (*Server, *store.Store, *deskAsana, string) {
	t.Helper()
	st := seed(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	a := newDeskAsana(t)
	s := &Server{app: wire.AgentUseCases(st), RequireApproval: true, Audit: log,
		BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			return a.syncer(st)(context.Background())
		}, nil)}
	if len(tools) > 0 {
		s.Tools = toolSet(t, tools...)
	}
	return s, st, a, path
}

var approvalHiddenCalls = []struct {
	tool   string
	args   map[string]any
	remote bool // in remoteWriteTools: its refused line is written
}{
	{"resolve_outbox", map[string]any{"id": 1, "action": "retry"}, false},
	{"create_task_from_template", map[string]any{"template": "x", "name": "x"}, true},
	{"create_project_from_template", map[string]any{"template": "x", "name": "x"}, true},
	{"duplicate_project", map[string]any{"project": "p1", "name": "x"}, true},
}

// With approvals required the four tools are not listed with --tools all, nor with their
// groups; called, each is refused as before (the same text with --tools all and with the
// default), asks Asana nothing and, when it is a remote write, leaves a refused line with a
// reason.
func TestApprovalHiddenAttack(t *testing.T) {
	for _, tools := range [][]string{nil, {"all"}, {"core", "template", "outbox", "project"}} {
		s, _, asana, path := approvalRig(t, tools...)
		cs := connectAsEn(t, s, "claude-code")
		names := listedNames(t, cs)
		for _, c := range approvalHiddenCalls {
			if slices.Contains(names, c.tool) {
				t.Errorf("tools %v: %s is listed", tools, c.tool)
			}
		}
		wantRemote := 0
		for _, c := range approvalHiddenCalls {
			res := call(t, cs, c.tool, c.args, nil)
			if !res.IsError || strings.Contains(toolError(res), "not on this server") {
				t.Errorf("tools %v: %s: %q", tools, c.tool, toolError(res))
			}
			if c.remote {
				wantRemote++
			}
		}
		if reqs := asana.requests(); len(reqs) != 0 {
			t.Fatalf("tools %v: Asana got %v", tools, reqs)
		}
		ls := auditLines(t, path)
		got := map[string]string{}
		for _, l := range ls {
			r, _ := l["reason"].(map[string]any)
			code, _ := r["code"].(string)
			if l["event"] != "refused" || code == "" || code == "tool_not_listed" {
				t.Errorf("tools %v: line = %v", tools, l)
			}
			got[l["tool"].(string)] = code
		}
		for _, c := range approvalHiddenCalls {
			if _, ok := got[c.tool]; c.remote && !ok {
				t.Errorf("tools %v: no refused line for %s: %v", tools, c.tool, ls)
			}
		}
		if len(ls) < wantRemote {
			t.Errorf("tools %v: lines = %v", tools, ls)
		}
	}
}

// The text of the refusal of a hidden tool is the one it gave when listed (design.md 4).
func TestApprovalHiddenAttackSameRefusalAsBefore(t *testing.T) {
	s, _, _, _ := approvalRig(t)
	cs := connectAsEn(t, s, "claude-code")
	for _, c := range approvalHiddenCalls {
		msg := toolError(call(t, cs, c.tool, c.args, nil))
		want := "this write cannot wait for approval"
		if c.tool == "resolve_outbox" {
			want = "agents cannot work on the outbox"
		}
		if !strings.Contains(msg, want) || strings.Contains(msg, "restarting") {
			t.Errorf("%s: %q", c.tool, msg)
		}
	}
}

// Writes that waited for approval at the start and no longer do: the hidden tools stay
// unlisted and a call says that restarting lists them, and still asks Asana nothing. The
// other way (not required at the start, required later): the tools are listed and the call is
// refused by the app, without the restart sentence.
func TestApprovalHiddenAttackSettingChangesAfterStart(t *testing.T) {
	writeConfig(t, "[write]\napproval = \"required\"\n", 0o600)
	st := seed(t)
	a := newDeskAsana(t)
	s := &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "all"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) { return a.syncer(st)(context.Background()) }, nil)}
	cs := connectAsEn(t, s, "claude-code")
	if slices.Contains(listedNames(t, cs), "duplicate_project") {
		t.Fatal("duplicate_project is listed")
	}
	if err := os.WriteFile(config.FilePath(), []byte("[write]\napproval = \"off\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range approvalHiddenCalls {
		msg := wantError(t, cs, c.tool, c.args, "restarting the server")
		if strings.Contains(msg, "not on this server") {
			t.Errorf("%s: %q", c.tool, msg)
		}
	}
	if reqs := a.requests(); len(reqs) != 0 {
		t.Fatalf("Asana got %v", reqs)
	}

	// not required at the start, required later: listed, and the call is refused by the app
	writeConfig(t, "[write]\napproval = \"off\"\n", 0o600)
	a2 := newDeskAsana(t)
	s2 := &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "all"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) { return a2.syncer(st)(context.Background()) }, nil)}
	cs2 := connectAsEn(t, s2, "claude-code")
	if !slices.Contains(listedNames(t, cs2), "duplicate_project") {
		t.Fatal("duplicate_project is not listed")
	}
	if err := os.WriteFile(config.FilePath(), []byte("[write]\napproval = \"required\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := wantError(t, cs2, "duplicate_project", map[string]any{"project": "p1", "name": "x"}, "cannot wait for approval")
	if strings.Contains(msg, "restarting") {
		t.Errorf("%q", msg)
	}
	for _, r := range a2.requests() {
		if strings.HasPrefix(r, "POST") || strings.HasPrefix(r, "PUT") {
			t.Errorf("Asana got %s", r)
		}
	}
}

// --pull-only and approvals together: duplicate_project is refused as pull_only first (the
// requirement of --pull-only), not as an approval, and not as a group; its line says pull_only.
func TestApprovalHiddenAttackPullOnlyFirst(t *testing.T) {
	s, _, asana, path := approvalRig(t, "core") // duplicate_project's group is not listed either
	s.PullOnly = true
	cs := connectAsEn(t, s, "claude-code")
	msg := wantError(t, cs, "duplicate_project", map[string]any{"project": "1001", "name": "x"}, "--pull-only")
	if strings.Contains(msg, "approval") || strings.Contains(msg, "not on this server") {
		t.Fatalf("%q", msg)
	}
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	if r, _ := ls[0]["reason"].(map[string]any); r["code"] != "pull_only" {
		t.Fatalf("reason = %v", ls[0]["reason"])
	}
	if reqs := asana.requests(); len(reqs) != 0 {
		t.Fatalf("Asana got %v", reqs)
	}
}
