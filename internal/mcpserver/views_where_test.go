package mcpserver

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Issue #270: save_view keeps where; list_tasks with view reads the view's where (none:
// Asana's and the local-only tasks); where given with view is an error.
func TestViewWhere(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)

	// No local-only task in the project yet: a local view lists none.
	var saved SaveViewOutput
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "手元", "where": " Local "}, &saved)
	if saved.View.Where != "local" {
		t.Fatalf("saved %+v", saved)
	}
	var tasks TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "手元"}, &tasks)
	if tasks.Count != 0 || len(tasks.Tasks) != 0 {
		t.Fatalf("local view without local tasks: %+v", tasks)
	}

	mustCall(t, cs, "create_task", map[string]any{"name": "手元のメモ", "local_only": true, "project": "新居"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "両方"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "全部", "where": "all"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "Asana", "where": "asana"}, nil)
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "手元の担当者別", "where": "local", "group_by": "assignee"}, nil)

	for view, want := range map[string][]string{
		"手元":    {"手元のメモ"},
		"両方":    {"ソファを買う", "棚を組む", "電気の契約", "手元のメモ"},
		"全部":    {"ソファを買う", "棚を組む", "電気の契約", "手元のメモ"},
		"Asana": {"ソファを買う", "棚を組む", "電気の契約"},
	} {
		mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": view}, &tasks)
		got := taskNames(tasks.Tasks)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("view %s: %q, want %q", view, got, want)
		}
	}
	// Grouped, a local view's groups hold the local-only task only.
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "手元の担当者別"}, &tasks)
	if tasks.Count != 1 {
		t.Errorf("grouped local view: %+v", tasks)
	}

	var list ListViewsOutput
	mustCall(t, cs, "list_views", map[string]any{"project": "新居"}, &list)
	wheres := map[string]string{}
	for _, v := range list.Views {
		wheres[v.Name] = v.Where
	}
	if wheres["手元"] != "local" || wheres["Asana"] != "asana" || wheres["全部"] != "" || wheres["両方"] != "" {
		t.Errorf("list_views: %+v", wheres)
	}
	b, _ := os.ReadFile(path)
	if strings.Count(string(b), "where =") != 3 {
		t.Errorf("file (all is not written):\n%s", b)
	}

	for _, w := range []string{"asana", "local", "all", "github"} {
		wantError(t, cs, "list_tasks", map[string]any{"project": "新居", "view": "手元", "where": w}, "where")
	}
	wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "gh", "where": "github"}, "where")

	// Without a view, where local with group_by lists the local-only tasks only (as the CLI).
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "where": "local", "group_by": "assignee"}, &tasks)
	if tasks.Count != 1 {
		t.Errorf("where local, grouped: %+v", tasks)
	}
	long := "x" + strings.Repeat("y", 5000)
	if msg := wantError(t, cs, "save_view", map[string]any{"project": "新居", "name": "big", "where": long}, "where"); strings.Contains(msg, strings.Repeat("y", 64)) {
		t.Errorf("the where given is not cut: %d bytes", len(msg))
	}
}
