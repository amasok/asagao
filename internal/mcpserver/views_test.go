package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// seedViews is a store of an Asana project 1001 (新居) whose tasks are synced: two of
// mine (one tagged 急ぎ), one of Partner's.
func seedViews(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.UpsertUsers(ctx, []asana.User{{GID: "1", Name: "Me"}, {GID: "2", Name: "Partner"}}))
	must(st.SetMeGID(ctx, "1"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "9", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "9", []asana.Project{{GID: "1001", Name: "新居", Members: []asana.Ref{{GID: "1"}}}}, "1"))
	must(st.SetProjectTaskState(ctx, "1001", readmodel.TasksAll))
	must(st.ReplaceSections(ctx, "1001", []asana.Section{{GID: "11", Name: "家具"}}))
	in := []asana.Membership{{Project: &asana.Ref{GID: "1001"}, Section: &asana.Ref{GID: "11"}}}
	me, partner := &asana.Ref{GID: "1", Name: "Me"}, &asana.Ref{GID: "2", Name: "Partner"}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "101", Name: "ソファを買う", Assignee: me, Memberships: in, Workspace: &asana.Ref{GID: "9"}, Tags: []asana.Ref{{GID: "501", Name: "急ぎ"}}},
		{GID: "102", Name: "棚を組む", Assignee: me, Memberships: in, Workspace: &asana.Ref{GID: "9"}},
		{GID: "103", Name: "電気の契約", Assignee: partner, Memberships: in, Workspace: &asana.Ref{GID: "9"}},
	}))
	return st
}

func viewsServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "views.toml")
	return &Server{app: wire.AgentUseCases(seedViews(t)), Views: config.ViewFile{Path: path},
		BackupDir: filepath.Join(filepath.Dir(path), "backups")}, path
}

func TestViewToolsSaveListTasksDelete(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "急ぎ", "tags": []string{"急ぎ"}, "mode": "board"}, &saved)
	if saved.View.Project != "1001" || len(saved.View.Tags) != 1 || saved.View.Tags[0] != "501" || saved.Overwritten {
		t.Fatalf("saved %+v", saved)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": "1001", "name": "担当者別", "group_by": "assignee"}, &saved)

	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "新居"}, &list)
	if len(list.Views) != 2 || list.Views[0].ProjectName != "新居" || list.Views[1].Number != 2 || list.Views[1].GroupBy != "assignee" {
		t.Fatalf("list %+v", list)
	}

	var tasks TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "急ぎ"}, &tasks)
	if tasks.Count != 1 || tasks.Tasks[0].Name != "ソファを買う" {
		t.Fatalf("view 急ぎ: %+v", tasks)
	}
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "担当者別"}, &tasks)
	if tasks.Count != 3 || len(tasks.Groups) == 0 {
		t.Fatalf("view 担当者別: %+v", tasks)
	}

	// A taken name needs overwrite.
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "急ぎ"}, "overwrite")
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "急ぎ", "assignees": []string{"Partner"}, "overwrite": true}, &saved)
	if !saved.Overwritten || saved.View.Assignees[0] != "2" {
		t.Fatalf("overwritten %+v", saved)
	}

	var del DeleteViewOutput
	mustCall(t, cs, "delete_view", map[string]any{"project": "新居", "name": "急ぎ"}, &del)
	if del.Deleted.Name != "急ぎ" {
		t.Fatalf("deleted %+v", del)
	}
	wantError(t, cs, "delete_view", map[string]any{"project": "新居", "name": "急ぎ"}, "no such view")
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "急ぎ") || !strings.Contains(string(b), "担当者別") {
		t.Fatalf("file:\n%s", b)
	}
}

func TestListTasksViewRefusesWith(t *testing.T) {
	s, _ := viewsServer(t)
	cs := connectEn(t, s)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, nil)
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"project": "新居", "view": "v", "tag": "急ぎ"}, "tag"},
		{map[string]any{"project": "新居", "view": "v", "completion": "all"}, "completion"},
		{map[string]any{"project": "新居", "view": "v", "group_by": "assignee"}, "group_by"},
		{map[string]any{"project": "新居", "view": "v", "include_subtasks": true}, "include_subtasks"},
		{map[string]any{"project": "新居", "view": "v", "where": "local"}, "where"},
		{map[string]any{"view": "v"}, "project"},
		{map[string]any{"project": "新居", "view": "ない"}, "no such view"},
	} {
		wantError(t, cs, "list_tasks", tc.args, tc.want)
	}
}

// save_view checks its input before it writes: names with control characters, too long,
// too large, wrong modes; nothing is written then.
func TestSaveViewRefusesBadInput(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	for _, args := range []map[string]any{
		{"project": "新居", "name": "a\x1b[2Jb"},
		{"project": "新居", "name": strings.Repeat("あ", 41)},
		{"project": "新居", "name": " x"},
		{"project": "新居", "name": "x", "mode": "grid"},
		{"project": "新居", "name": "x", "status": "soon"},
		{"project": "新居", "name": "x", "fields": []string{strings.Repeat("f", 20000)}},
		{"project": "新居", "name": "x", "tags": []string{"ない"}},
		{"project": "新居", "name": "x", "group_by": "ない"},
		{"project": "7777", "name": "x"},
		{"name": "x"},
	} {
		res := call(t, cs, "save_view", args, nil)
		if !res.IsError {
			t.Errorf("%v saved", args)
		}
		if strings.ContainsAny(toolError(res), "\x1b") {
			t.Errorf("%v: control characters in the error %q", args, toolError(res))
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused view wrote the file: %v", err)
	}
	// 20 views a project at most.
	for i := range 20 {
		mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v" + string(rune('a'+i))}, nil)
	}
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "one-more"}, "at most 20")
}

// The read-only server has no save_view, rename_view nor delete_view; list_views is there.
func TestViewToolsReadOnly(t *testing.T) {
	s, _ := viewsServer(t)
	s.ReadOnly = true
	cs := connectEn(t, s)
	tools := listToolNames(t, cs)
	has := func(n string) bool {
		for _, x := range tools {
			if x == n {
				return true
			}
		}
		return false
	}
	if !has("list_views") || has("save_view") || has("rename_view") || has("delete_view") {
		t.Fatalf("tools %v", tools)
	}
}

// With approval required, a view is written at once (it is a file on this computer), and
// recorded; delete_view is marked destructive.
func TestViewToolsApprovalAndAudit(t *testing.T) {
	s, path := viewsServer(t)
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	s.Audit = audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: logPath}, nil })
	s.RequireApproval = true
	cs := connectAs(t, s, "claude-code")
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "v"}, &saved)
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"v"`) && !strings.Contains(string(b), `'v'`) {
		t.Fatalf("not written at once: %v\n%s", err, b)
	}
	mustCall(t, cs, "delete_view", map[string]any{"project": "1001", "name": "v"}, nil)
	ls := auditLines(t, logPath)
	if len(ls) != 2 {
		t.Fatalf("lines %v", ls)
	}
	for i, tool := range []string{"save_view", "delete_view"} {
		l := ls[i]
		target, _ := l["target"].(map[string]any)
		if l["tool"] != tool || l["by"] != "mcp:claude-code" || l["place"] != "local" || l["event"] != "result" ||
			target["kind"] != "view" || target["gid"] != "1001" || target["name"] != "v" {
			t.Fatalf("line %d: %v", i, l)
		}
	}

	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		switch tool.Name {
		case "delete_view", "save_view":
			if a := tool.Annotations; a == nil || a.DestructiveHint == nil || !*a.DestructiveHint || strings.Contains(tool.Description, strings.TrimSpace(approvalToolNote)) {
				t.Errorf("%s: %+v %q", tool.Name, a, tool.Description)
			}
		}
	}
}
