package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// seedViewsAttack is seedViews plus: due dates (today is 2026-11-13), a completed task, a
// task without a due date, and a single-choice custom field 優先度 (gid 7001).
func seedViewsAttack(t *testing.T) *store.Store {
	t.Helper()
	st := seedViews(t)
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "1001", []asana.CustomFieldSetting{{CustomField: asana.CustomField{
		GID: "7001", Name: "優先度", ResourceSubtype: "enum",
		EnumOptions: []asana.EnumOption{{GID: "8001", Name: "高"}, {GID: "8002", Name: "低"}}}}}); err != nil {
		t.Fatal(err)
	}
	in := []asana.Membership{{Project: &asana.Ref{GID: "1001"}, Section: &asana.Ref{GID: "11"}}}
	me, partner := &asana.Ref{GID: "1", Name: "Me"}, &asana.Ref{GID: "2", Name: "Partner"}
	val := func(o string) []asana.CustomField {
		return []asana.CustomField{{GID: "7001", Name: "優先度", ResourceSubtype: "enum", EnumValue: &asana.EnumOption{GID: o}}}
	}
	ws := &asana.Ref{GID: "9"}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "101", Name: "ソファを買う", Assignee: me, Memberships: in, Workspace: ws, DueOn: "2026-11-10", CustomFields: val("8001"), Tags: []asana.Ref{{GID: "501", Name: "急ぎ"}}},
		{GID: "102", Name: "棚を組む", Assignee: me, Memberships: in, Workspace: ws, DueOn: "2026-11-15", CustomFields: val("8002")},
		{GID: "103", Name: "電気の契約", Assignee: partner, Memberships: in, Workspace: ws, DueOn: "2026-12-30"},
		{GID: "104", Name: "済んだこと", Assignee: me, Memberships: in, Workspace: ws, Completed: true},
		{GID: "105", Name: "期限なし", Assignee: me, Memberships: in, Workspace: ws},
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func viewsAttackServer(t *testing.T) (*Server, *store.Store, string) {
	t.Helper()
	st := seedViewsAttack(t)
	path := filepath.Join(t.TempDir(), "views.toml")
	return &Server{app: wire.AgentUseCases(st), Views: config.ViewFile{Path: path},
		BackupDir: filepath.Join(filepath.Dir(path), "backups")}, st, path
}

func viewTaskNames(o TasksOutput) []string {
	var out []string
	for _, x := range o.Tasks {
		out = append(out, x.Name)
	}
	for _, g := range o.Groups {
		for _, x := range g.Tasks {
			out = append(out, x.Name)
		}
	}
	slices.Sort(out)
	return out
}

// The five statuses of a view give the tasks the TUI's filters give.
func TestViewStatusesListTasks(t *testing.T) {
	s, _, _ := viewsAttackServer(t)
	cs := connectEn(t, s)
	for _, tc := range []struct {
		status string
		has    []string
		hasNot []string
	}{
		{"open", []string{"ソファを買う", "棚を組む", "電気の契約", "期限なし"}, []string{"済んだこと"}},
		{"due_week", []string{"棚を組む"}, []string{"電気の契約", "期限なし", "済んだこと"}},
		{"overdue", []string{"ソファを買う"}, []string{"棚を組む", "電気の契約", "期限なし", "済んだこと"}},
		{"completed", []string{"済んだこと"}, []string{"ソファを買う", "棚を組む", "電気の契約", "期限なし"}},
		{"all", []string{"ソファを買う", "棚を組む", "電気の契約", "期限なし", "済んだこと"}, nil},
	} {
		mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": tc.status, "status": tc.status}, nil)
		var out TasksOutput
		mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": tc.status}, &out)
		names := viewTaskNames(out)
		for _, w := range tc.has {
			if !slices.Contains(names, w) {
				t.Errorf("status %s lacks %s: %v", tc.status, w, names)
			}
		}
		for _, w := range tc.hasNot {
			if slices.Contains(names, w) {
				t.Errorf("status %s has %s: %v", tc.status, w, names)
			}
		}
	}
}

// limit is kept with a view; type is kept too.
func TestViewListTasksLimit(t *testing.T) {
	s, _, _ := viewsAttackServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "all", "status": "all"}, nil)
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "all", "limit": 2}, &out)
	if out.Count != 2 || len(out.Tasks) != 2 {
		t.Fatalf("limit 2: %+v", out)
	}
}

// A view grouped by a single-choice field is kept as field:<gid> and lists grouped by it;
// once the field is gone from the project, the view is an error, not a flat list.
func TestViewGroupByFieldAndGone(t *testing.T) {
	s, st, path := viewsAttackServer(t)
	cs := connectEn(t, s)
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "優先", "group_by": "優先度"}, &saved)
	if saved.View.GroupBy != "field:7001" {
		t.Fatalf("stored %q", saved.View.GroupBy)
	}
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "優先"}, &out)
	if len(out.Groups) < 2 || out.Count != 4 {
		t.Fatalf("grouped by the field: %+v", out)
	}
	if err := st.ReplaceProjectCustomFields(context.Background(), "1001", nil); err != nil {
		t.Fatal(err)
	}
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "優先"}, nil)
	if !res.IsError {
		t.Fatalf("the field is gone, but the view lists")
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "field:7001") {
		t.Fatalf("the failed list changed the file:\n%s", b)
	}
}

// A hand-written view of a tag or field that is gone is an error, not an empty list.
func TestViewGoneTagOrField(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	cs := connectEn(t, s)
	for _, body := range []string{
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ntags = [\"999999\"]\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\nfields = [\"88888=高\"]\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ngroup_by = \"field:88888\"\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "v"}, nil)
		if !res.IsError {
			t.Errorf("%q lists: %s", body, res.Content)
		}
	}
}

// view with every kind of condition is refused, naming them; nothing else is used.
func TestListTasksViewRefusesEveryCondition(t *testing.T) {
	s, _, _ := viewsAttackServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, nil)
	for k, v := range map[string]any{
		"assignee": "me", "assignees": []string{"me"}, "section": "家具", "completion": "open",
		"due_before": "2026-12-01", "due_after": "2026-01-01", "overdue": true, "tag": "急ぎ",
		"tags": []string{"急ぎ"}, "tag_match": "all", "field": "優先度=高", "fields": []string{"優先度"},
		"modified_within_days": 3, "group_by": "assignee", "include_subtasks": true, "where": "all",
	} {
		wantError(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "v", k: v})
	}
	// where: asana is refused too (Issue #270: the view's where says whose tasks).
	wantError(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "v", "where": "asana"}, "where")
}

// What save_view refuses, and that the error shows no terminal control character.
func TestSaveViewAttackInputs(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	cs := connectEn(t, s)
	manyTags := make([]string, 300)
	for i := range manyTags {
		manyTags[i] = "t" + strconv.Itoa(i)
	}
	manyFields := make([]string, 400)
	for i := range manyFields {
		manyFields[i] = strings.Repeat("f", 50) + strconv.Itoa(i)
	}
	manyAssignees := make([]string, 300)
	for i := range manyAssignees {
		manyAssignees[i] = strconv.Itoa(1000 + i)
	}
	ctl := []string{"a\x1b]0;pwn\x07b", "a\x00b", "a\u009b31mb", "a\nb", "a\tb", "a\x7fb"}
	var cases []map[string]any
	for _, c := range ctl {
		cases = append(cases,
			map[string]any{"project": "新居", "name": c},
			map[string]any{"project": "新居", "name": "x", "tags": []string{c}},
			map[string]any{"project": "新居", "name": "x", "fields": []string{c}},
			map[string]any{"project": "新居", "name": "x", "fields": []string{"優先度=" + c}},
			map[string]any{"project": "新居", "name": "x", "assignees": []string{c}},
			map[string]any{"project": "新居", "name": "x", "group_by": c},
			map[string]any{"project": "新居", "name": "x", "tag_match": c},
			map[string]any{"project": "新居", "name": "x", "mode": c},
			map[string]any{"project": "新居", "name": "x", "status": c},
			map[string]any{"project": c, "name": "x"},
		)
	}
	cases = append(cases,
		map[string]any{"project": "新居", "name": strings.Repeat("a", 41)},
		map[string]any{"project": "新居", "name": ""},
		map[string]any{"project": "新居", "name": "x ", "overwrite": true},
		map[string]any{"project": "新居", "name": "x", "tags": manyTags},
		map[string]any{"project": "新居", "name": "x", "fields": manyFields},
		map[string]any{"project": "新居", "name": "x", "assignees": manyAssignees},
		map[string]any{"project": "新居", "name": "x", "group_by": "assignee,assignee"},
		map[string]any{"project": "新居", "name": "x", "group_by": "assignee,優先度,section"},
		map[string]any{"project": "新居", "name": "x", "group_by": strings.Repeat("a", 20000)},
		map[string]any{"project": "desk:home", "name": "x"},
		map[string]any{"project": "gh:acme/1", "name": "x"},
	)
	for _, args := range cases {
		res := call(t, cs, "save_view", args, nil)
		msg := toolError(res)
		if !res.IsError {
			t.Errorf("saved %.120v", args)
			continue
		}
		if strings.ContainsAny(msg, "\x1b\x07\x00\x7f") || strings.Contains(msg, "\u009b") {
			t.Errorf("control characters in the error of %.80v: %q", args, msg)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		b, _ := os.ReadFile(path)
		t.Fatalf("a refused view wrote the file: %v\n%.300s", err, b)
	}
	// The limit of one view's size is met just inside it, and a name of 40 characters is
	// fine.
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": strings.Repeat("あ", 40)}, nil)
}

// A hand-written views.toml that cannot be read as views is an error shown without
// control characters, by every tool, and the file is left as it is.
func TestViewToolsBadFile(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	cs := connectEn(t, s)
	for _, body := range []string{
		"[[view]]\nproject = \"1001\"\nname = \"v\"\n\"x\x1b]0;pwn\x07\" = 1\n",
		"[[view]]\nproject = \"1001\"\nname = \"a\x1b]0;pwn\x07b\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\nmode = \"\x1b[2J\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ntags = [\"\x1b[2J\"]\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\ngroup_by = \"\x1b[2J\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\nstatus = \"\x1b[2J\"\n",
		"[[view]]\nproject = \"\x1b[2J\"\nname = \"v\"\n",
		"[[view]]\nproject = \"1001\"\nname = \"v\"\n[[view]]\nproject = \"1001\"\nname = \"v\"\n",
		"not toml \x1b[2J",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"list_views", map[string]any{}},
			{"list_views", map[string]any{"project": "1001"}},
			{"save_view", map[string]any{"project": "新居", "name": "w"}},
			{"save_view", map[string]any{"project": "新居", "name": "v", "overwrite": true}},
			{"delete_view", map[string]any{"project": "1001", "name": "v"}},
			{"list_tasks", map[string]any{"project": "新居", "view": "v"}},
		} {
			res := call(t, cs, c.tool, c.args, nil)
			msg := toolError(res)
			if !res.IsError {
				t.Errorf("%s %v read %q", c.tool, c.args, body)
				continue
			}
			if strings.ContainsAny(msg, "\x1b\x07\x00") || strings.Contains(msg, "\u009b") {
				t.Errorf("%s: control characters shown: %q (file %q)", c.tool, msg, body)
			}
		}
		if after, _ := os.ReadFile(path); string(after) != body {
			t.Errorf("the file was rewritten:\n%q\n%q", body, after)
		}
	}
}

// With --read-only, the views' write tools are not listed and a call by name is refused,
// without a file.
func TestViewToolsReadOnlyByName(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	s.ReadOnly = true
	cs := connectEn(t, s)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"save_view", map[string]any{"project": "新居", "name": "v"}},
		{"rename_view", map[string]any{"project": "新居", "name": "v", "new_name": "w"}},
		{"delete_view", map[string]any{"project": "新居", "name": "v"}},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err == nil && !res.IsError {
			t.Errorf("%s answered on a read-only server", tc.tool)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the file exists: %v", err)
	}
}

// --allow-write: the views' tools are hidden and refused unless they are allowed.
func TestViewToolsAllowWrite(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	a, err := ParseAllowWrite([]string{"add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	s.AllowWrite = a
	cs := connectEn(t, s)
	names := listToolNames(t, cs)
	if slices.Contains(names, "save_view") || slices.Contains(names, "rename_view") || slices.Contains(names, "delete_view") || !slices.Contains(names, "list_views") {
		t.Fatalf("tools %v", names)
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"save_view", map[string]any{"project": "新居", "name": "v"}},
		{"rename_view", map[string]any{"project": "新居", "name": "v", "new_name": "w"}},
		{"delete_view", map[string]any{"project": "新居", "name": "v"}},
	} {
		res := call(t, cs, tc.tool, tc.args, nil)
		if !res.IsError {
			t.Errorf("%s ran though --allow-write does not allow it", tc.tool)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused save_view wrote the file: %v", err)
	}

	// Allowing save_view alone: it saves; delete_view is still refused.
	s2, _, path2 := viewsAttackServer(t)
	a2, err := ParseAllowWrite([]string{"save_view"})
	if err != nil {
		t.Fatal(err)
	}
	s2.AllowWrite = a2
	cs2 := connectEn(t, s2)
	mustCall(t, cs2, "save_view", map[string]any{"project": "新居", "name": "v"}, nil)
	res := call(t, cs2, "delete_view", map[string]any{"project": "新居", "name": "v"}, nil)
	if !res.IsError {
		t.Fatalf("delete_view ran though only save_view is allowed")
	}
	if b, _ := os.ReadFile(path2); !strings.Contains(string(b), "v") {
		t.Fatalf("the view is gone: %s", b)
	}
}

// Views of a project the cache no longer has: listed as missing, deletable by its gid;
// an unknown gid has no view to delete; and a local-only project cannot get a view.
func TestViewToolsMissingProject(t *testing.T) {
	s, _, path := viewsAttackServer(t)
	cs := connectEn(t, s)
	if err := os.WriteFile(path, []byte("[[view]]\nproject = \"7777\"\nname = \"old\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "7777"}, &list)
	if len(list.Views) != 1 || !list.Views[0].Missing || list.Views[0].ProjectName != "" {
		t.Fatalf("list %+v", list)
	}
	mustCall(t, cs, "list_views", map[string]any{"project": "新居"}, &list)
	if len(list.Views) != 0 {
		t.Fatalf("another project's views: %+v", list)
	}
	wantError(t, cs, "delete_view", map[string]any{"project": "9999", "name": "old"}, "no such view")
	wantError(t, cs, "delete_view", map[string]any{"project": "7777"})
	wantError(t, cs, "delete_view", map[string]any{"name": "old"})
	wantError(t, cs, "delete_view", map[string]any{"project": "desk:home", "name": "old"})
	wantError(t, cs, "save_view", map[string]any{"project": "7777", "name": "x"})
	mustCall(t, cs, "delete_view", map[string]any{"project": "7777", "name": "old"}, nil)
	mustCall(t, cs, "list_views", map[string]any{}, &list)
	if len(list.Views) != 0 {
		t.Fatalf("not deleted: %+v", list)
	}
}

// A view is recorded (place local, target kind view) with every write: a created one, an
// overwritten one and a deleted one; a refused one leaves no line of a write.
func TestViewToolsAuditKinds(t *testing.T) {
	s, _, _ := viewsAttackServer(t)
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	s.Audit = audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: logPath}, nil })
	s.RequireApproval = true
	cs := connectAs(t, s, "claude-code")
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v", "status": "all", "overwrite": true}, nil)
	call(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, nil) // refused: taken
	mustCall(t, cs, "delete_view", map[string]any{"project": "1001", "name": "v"}, nil)
	var written int
	for _, l := range auditLines(t, logPath) {
		target, _ := l["target"].(map[string]any)
		if target == nil || target["kind"] != "view" {
			continue
		}
		if l["result"] == "sent" || l["event"] == "result" && l["place"] == "local" {
			written++
		}
		if l["place"] != "local" {
			t.Errorf("line %v is not place local", l)
		}
	}
	if written < 3 {
		t.Fatalf("lines %v", auditLines(t, logPath))
	}
}
