package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// write-allow stage 2 (Issue #188, design.md 3.2・3.3): update_task narrowed to arguments
// and fields.

func mustAllow(t *testing.T, values ...string) *WriteAllow {
	t.Helper()
	a, err := ParseAllowWrite(values)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// checkUpdateArgs names every argument not allowed; gid, dry_run and confirm always pass,
// append_separator with append_custom_fields, add_missing_options only when named.
func TestCheckUpdateArgs(t *testing.T) {
	yes, s, sep := true, "x", "newline"
	for _, c := range []struct {
		allow []string
		in    UpdateTaskInput
		want  []string // refused; none: allowed
	}{
		{[]string{"update_task:due_on"}, UpdateTaskInput{GID: "1", DueOn: &s}, nil},
		{[]string{"update_task:due_on"}, UpdateTaskInput{GID: "1", DueOn: &s, Name: &s, AddProjects: []string{"p"}}, []string{"name", "add_projects"}},
		{[]string{"update_task:due_on"}, UpdateTaskInput{GID: "1", Name: &s, DryRun: true, Confirm: &s}, []string{"name"}},
		{[]string{"update_task:due_on"}, UpdateTaskInput{GID: "1", DryRun: true, Confirm: &s}, nil},
		{[]string{"update_task:completed"}, UpdateTaskInput{GID: "1", AddTags: []string{}}, []string{"add_tags"}}, // empty, not nil
		{[]string{"update_task:custom_fields=PR"}, UpdateTaskInput{GID: "1", CustomFields: map[string]any{"PR": "x"}, AddMissingOptions: true}, []string{"add_missing_options"}},
		{[]string{"update_task:custom_fields=PR", "update_task:add_missing_options"}, UpdateTaskInput{GID: "1", CustomFields: map[string]any{"PR": "x"}, AddMissingOptions: true}, nil},
		{[]string{"update_task:custom_fields=PR"}, UpdateTaskInput{GID: "1", AppendCustomFields: map[string]string{"PR": "x"}}, []string{"append_custom_fields"}},
		{[]string{"update_task:custom_fields"}, UpdateTaskInput{GID: "1", AppendSeparator: &sep}, []string{"append_separator"}},
		{[]string{"update_task:append_custom_fields=PR"}, UpdateTaskInput{GID: "1", AppendCustomFields: map[string]string{"PR": "x"}, AppendSeparator: &sep}, nil},
		{[]string{"update_task:append_custom_fields=PR"}, UpdateTaskInput{GID: "1", AppendCustomFields: map[string]string{"PR": "x"}, CustomFields: map[string]any{"PR": nil}}, []string{"custom_fields"}},
		{[]string{"update_task:completed"}, UpdateTaskInput{GID: "1", Completed: &yes, Liked: &yes}, []string{"liked"}},
		{[]string{"update_task"}, UpdateTaskInput{GID: "1", Name: &s, Liked: &yes}, nil},
		{[]string{"add_comment"}, UpdateTaskInput{GID: "1"}, nil}, // the tool is refused before (receive)
	} {
		err := mustAllow(t, c.allow...).checkUpdateArgs(c.in)
		var na *WriteNotAllowedError
		switch {
		case c.want == nil && err != nil:
			t.Errorf("%v %+v: %v", c.allow, c.in, err)
		case c.want != nil && (!errors.As(err, &na) || !slices.Equal(na.Args, c.want)):
			t.Errorf("%v %+v: %v, want %v refused", c.allow, c.in, err, c.want)
		case c.want != nil && !errors.Is(err, app.ErrWriteNotAllowed):
			t.Errorf("%v: %v is not ErrWriteNotAllowed", c.allow, err)
		}
	}
	if err := (*WriteAllow)(nil).checkUpdateArgs(UpdateTaskInput{GID: "1", Name: &s}); err != nil {
		t.Errorf("no --allow-write: %v", err)
	}
}

// Fields are compared as resolved: gid or name (case and spaces not minded); "gh:" names
// GitHub items' fields only, plain names Asana's and the local ones only.
func TestCheckFields(t *testing.T) {
	a := mustAllow(t, "update_task:custom_fields= priority ,cf4,gh:Status", "update_task:append_custom_fields=PR")
	for _, c := range []struct {
		arg    string
		github bool
		f      allowField
		ok     bool
	}{
		{"custom_fields", false, allowField{"cf1", " Priority "}, true},
		{"custom_fields", false, allowField{"cf4", "PR"}, true},
		{"custom_fields", false, allowField{"cf9", "Status"}, false}, // gh:Status is GitHub's only
		{"custom_fields", false, allowField{"cf9", "cf4"}, true},     // its gid or its name (design.md 3.3)
		{"custom_fields", false, allowField{"cf1", "cf4x"}, false},
		{"custom_fields", true, allowField{"F_S", "status"}, true},
		{"custom_fields", true, allowField{"F_P", "priority"}, false}, // plain names are not GitHub's
		{"custom_fields", true, allowField{"cf4", "x"}, false},
		{"append_custom_fields", false, allowField{"cf4", "pr"}, true},
		{"append_custom_fields", false, allowField{"cf1", "Priority"}, false},
		{"custom_fields", false, allowField{"", ""}, false},
	} {
		err := a.checkFields(c.arg, c.github, []allowField{c.f})
		if c.ok != (err == nil) {
			t.Errorf("%s gh=%v %+v: %v", c.arg, c.github, c.f, err)
		}
	}
	// the first refused is named; the error says which field and what is allowed
	err := a.checkFields("custom_fields", false, []allowField{{"cf1", "Priority"}, {"cf7", "Size\x1b[31m"}})
	var na *WriteNotAllowedError
	if !errors.As(err, &na) || na.FieldID != "cf7" {
		t.Fatalf("%v", err)
	}
	msg := na.Error()
	if strings.Contains(msg, "\x1b") || !strings.Contains(msg, `"Size[31m"`) {
		t.Errorf("message: %q", msg)
	}
	if !strings.Contains(na.Localize(i18n.En), `update_task: the custom field "Size[31m" (cf7) is not allowed on this server (--allow-write allows custom_fields: "priority", "cf4", "gh:Status"). Nothing was written.`) {
		t.Errorf("en: %q", na.Localize(i18n.En))
	}
	// any field when custom_fields is allowed without "=" (Asana's and GitHub's)
	any := mustAllow(t, "update_task:custom_fields")
	if any.checkFields("custom_fields", true, []allowField{{"F", "x"}}) != nil || any.checkFields("custom_fields", false, []allowField{{"c", "x"}}) != nil {
		t.Error("custom_fields without = refused a field")
	}
	if any.checkFields("append_custom_fields", false, []allowField{{"c", "x"}}) == nil {
		t.Error("append_custom_fields allowed by custom_fields")
	}
}

// fieldsServer is a server on confirmFields' store (t1: 優先度 cf1, PR cf4) narrowed by
// values, recording to an audit log at path.
func fieldsServer(t *testing.T, st *store.Store, path string, values ...string) *mcp.ClientSession {
	t.Helper()
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	return connectAsEn(t, &Server{app: wire.AgentUseCases(st), Audit: log, AllowWrite: mustAllow(t, values...),
		BackupDir: filepath.Join(t.TempDir(), "backups")}, "claude-code")
}

func outboxCount(t *testing.T, st *store.Store) int {
	t.Helper()
	n, _, _, err := st.OutboxCounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// update_task's arguments on an Asana task, through MCP: what is allowed is written, the
// rest refused whole (dry_run, a key in another case and null too), and recorded.
func TestAllowWriteUpdateTaskArgs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "update_task:due_on")
	cs := connectAsEn(t, s, "claude-code")
	before := outboxCount(t, st)
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12"}, nil)
	if n := outboxCount(t, st); n != before+1 {
		t.Fatalf("allowed: outbox %d -> %d", before, n)
	}
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-13", "name": nil}, nil) // null: not given
	before = outboxCount(t, st)
	wantError(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-14", "name": "x", "add_projects": []any{"p"}},
		"update_task: name, add_projects are not allowed on this server (--allow-write allows due_on). Nothing was written.")
	wantError(t, cs, "update_task", map[string]any{"gid": "1002", "Name": "x"}) // the schema refuses another case
	wantError(t, cs, "update_task", map[string]any{"gid": "1002", "custom_fields": map[string]any{"x": "y"}, "dry_run": true}, "custom_fields is not allowed")
	wantError(t, cs, "update_task", map[string]any{"gid": "desk:nothing", "name": "x"}, "update_task: name is not allowed on this server")
	if n := outboxCount(t, st); n != before {
		t.Fatalf("refused: outbox %d -> %d", before, n)
	}
	var refused []map[string]any
	for _, l := range auditLines(t, path) {
		if l["event"] == "refused" {
			refused = append(refused, l)
		}
	}
	// the local-only task is not recorded (design.md 10); the dry run is (Issue #204)
	if len(refused) != 2 {
		t.Fatalf("refused lines: %v", refused)
	}
	for _, l := range refused {
		if r, _ := l["reason"].(map[string]any); r["code"] != "not_allowed" || l["tool"] != "update_task" || l["by"] != "mcp:claude-code" {
			t.Errorf("line %v", l)
		}
	}
}

// Fields of an Asana task: by name, gid or another case when allowed; refused by gid or
// name when not, as a dry run, with confirm or without, and nothing is written.
func TestAllowWriteAsanaFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	st := confirmFields(t)
	cs := fieldsServer(t, st, path, "update_task:custom_fields=優先度", "update_task:append_custom_fields=pr")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"cf1": "高"}}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "confirm": w.Confirm, "custom_fields": map[string]any{"cf1": "高"}}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "低"}}, nil)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"cf4": "B"}, "append_separator": "newline"}, nil)
	before := outboxCount(t, st)
	snap := take(t, st, "t1")
	for _, args := range []map[string]any{
		{"custom_fields": map[string]any{"PR": "x"}},                   // set, only append is allowed
		{"custom_fields": map[string]any{"cf4": "x"}},                  // by gid
		{"custom_fields": map[string]any{"pr": "x"}},                   // another case
		{"custom_fields": map[string]any{"優先度": "高", "PR": "x"}},       // with an allowed one
		{"custom_fields": map[string]any{"PR": "x"}, "dry_run": true},  // dry run
		{"custom_fields": map[string]any{"PR": "x"}, "confirm": "abc"}, // confirm
	} {
		args["gid"] = "t1"
		wantError(t, cs, "update_task", args, "update_task: the custom field", "is not allowed on this server", "Nothing was written")
	}
	// another case of the key: the schema refuses it; a field append_custom_fields cannot
	// take: refused either way
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}, "CUSTOM_FIELDS": map[string]any{"PR": "x"}})
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"優先度": "x"}})
	if n := outboxCount(t, st); n != before {
		t.Fatalf("refused: outbox %d -> %d", before, n)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(snap, after) {
		t.Errorf("t1 changed: %+v -> %+v", snap, after)
	}
	n := 0
	for _, l := range auditLines(t, path) {
		if r, _ := l["reason"].(map[string]any); l["event"] == "refused" && r["code"] == "not_allowed" {
			n++
		}
	}
	if n != 6 { // each field refusal, the dry run's too (Issue #204)
		t.Errorf("refused not_allowed lines: %d", n)
	}
}

// gh:<name> allows a field of Asana tasks nothing: "gh:優先度" does not open 優先度.
func TestAllowWriteGitHubNameIsNotAsanas(t *testing.T) {
	st := confirmFields(t)
	cs := fieldsServer(t, st, filepath.Join(t.TempDir(), "audit.log"), "update_task:custom_fields=gh:優先度")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}, "is not allowed")
}

// A local-only task placed in an Asana project goes through the same check.
func TestAllowWriteDeskFields(t *testing.T) {
	st := seedFields(t)
	full := connectAs(t, deskServer(t, st), "claude-code")
	var w WriteOutput
	mustCall(t, full, "create_task", map[string]any{"name": "棚を測る", "local_only": true, "project": "p1"}, &w)
	g := w.TaskGID
	cs := connectAsEn(t, &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "b"),
		AllowWrite: mustAllow(t, "update_task:custom_fields=優先度")}, "claude-code")
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "高"}}, nil)
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "dry_run": true, "custom_fields": map[string]any{"cf1": "中"}}, nil)
	for _, args := range []map[string]any{
		{"custom_fields": map[string]any{"見積": 3}},
		{"custom_fields": map[string]any{"cf2": 3}},
		{"custom_fields": map[string]any{"優先度": "中", "見積": 3}},
		{"custom_fields": map[string]any{"見積": 3}, "dry_run": true},
		{"custom_fields": map[string]any{"見積": 3}, "confirm": "abc"},
	} {
		args["gid"] = g
		wantError(t, cs, "update_task", args, `the custom field "見積" (cf2) is not allowed`)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, &got)
	if f := fieldByName(t, got.Task, "優先度"); f.Display != "高" {
		t.Errorf("優先度: %+v", f)
	}
	if f := fieldByName(t, got.Task, "見積"); f.Display != "" {
		t.Errorf("見積 written: %+v", f)
	}
}

// A GitHub item's field: only a "gh:" name or id allows it; a refusal queues nothing and
// does not use up the hour's writes.
func TestAllowWriteGitHubFields(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		allow string
		in    map[string]any
		ok    bool
	}{
		{"update_task:custom_fields=Status", map[string]any{"Status": "Done"}, false},
		{"update_task:custom_fields=gh:Status", map[string]any{"Status": "Done"}, true},
		{"update_task:custom_fields=gh:status", map[string]any{"F_S": "Done"}, true},
		{"update_task:custom_fields=gh:F_S", map[string]any{"status": "Done"}, true},
		{"update_task:custom_fields=gh:Status", map[string]any{"F_D": "2026-12-01"}, false},
		{"update_task:custom_fields=gh:Status", map[string]any{"Status": "Done", "Due date": "+1d"}, false},
		{"update_task:custom_fields", map[string]any{"Status": "Done", "Due date": "+1d"}, true},
	} {
		s, st := projectsServer(t, &ghProvider{})
		s.AllowWrite = mustAllow(t, c.allow)
		_, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: c.in})
		ops, _ := st.PendingGitHubOps(ctx)
		if c.ok {
			if err != nil || len(ops) == 0 {
				t.Errorf("%s %v: %v, ops %d", c.allow, c.in, err, len(ops))
			}
			continue
		}
		if !errors.Is(err, app.ErrWriteNotAllowed) || len(ops) != 0 {
			t.Errorf("%s %v: %v, ops %d", c.allow, c.in, err, len(ops))
		}
		if len(s.githubFieldWrites.calls) != 0 {
			t.Errorf("%s %v: %d writes counted", c.allow, c.in, len(s.githubFieldWrites.calls))
		}
	}
}

// update_task's description says what this server allows of it, only when narrowed.
func TestAllowWriteUpdateTaskDescription(t *testing.T) {
	for _, c := range []struct {
		allow []string
		want  string
	}{
		{[]string{"update_task:custom_fields=Status", "update_task:append_custom_fields=PR"},
			`On this server only: custom_fields: "Status"; append_custom_fields: "PR". Other arguments are refused.`},
		{[]string{"update_task"}, ""},
		{nil, ""},
	} {
		s := &Server{app: wire.AgentUseCases(seed(t)), AllowWrite: mustAllow(t, c.allow...)}
		var desc string
		for tool, err := range connectEn(t, s).Tools(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			if tool.Name == "update_task" {
				desc = tool.Description
			}
		}
		if c.want == "" && strings.Contains(desc, "On this server only") || !strings.Contains(desc, c.want) {
			t.Errorf("%v: %q", c.allow, desc)
		}
	}
}
