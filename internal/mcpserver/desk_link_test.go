package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Issue #313: an Asana task listed in local projects by reference, through update_task,
// list_tasks and get_task (design-tests.md 5・6・8・18).

// linkProject makes the local project 窓口 (sections 受付 and 今週) with a local task in
// each, and returns its gid and the section 今週's.
func linkProject(t *testing.T, st *store.Store) (string, string) {
	t.Helper()
	ctx := context.Background()
	p, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "窓口"}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	week, err := st.DeskCreateSection(ctx, p, "今週", store.Position{}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "受付のメモ", ProjectGID: p}, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "今週のメモ", ProjectGID: p, SectionGID: week}, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	return p, week
}

func pendingCount(t *testing.T, st *store.Store) int {
	t.Helper()
	ops, err := st.PendingOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

func TestUpdateTaskLocalProjects(t *testing.T) {
	st := seed(t)
	p, week := linkProject(t, st)
	cs := connectAsEn(t, deskServer(t, st), "test")

	// with a name: the reference at once, the name in the outbox
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "ソファを選ぶ", "add_local_projects": []string{"窓口"}}, &w)
	if !slices.Equal(w.LocalProjectsAdded, []string{p}) || !strings.Contains(w.Note, "this computer only") {
		t.Errorf("update = %+v", w)
	}
	if n := pendingCount(t, st); n != 1 {
		t.Errorf("%d ops queued, want the name's", n)
	}
	// only references: nothing queued, local only
	mustCall(t, cs, "update_task", map[string]any{"gid": "t3", "add_local_projects": []string{week}}, &w)
	if !w.LocalOnly || w.Sent || !slices.Equal(w.LocalProjectsAdded, []string{p}) {
		t.Errorf("references only = %+v", w)
	}
	if n := pendingCount(t, st); n != 1 {
		t.Errorf("%d ops queued after a reference only, want 1", n)
	}
	// one wrong: nothing changes
	wantError(t, cs, "update_task", map[string]any{"gid": "t2", "name": "変えない", "add_local_projects": []string{"無いプロジェクト"}}, "local project not found")
	wantError(t, cs, "update_task", map[string]any{"gid": "t2", "add_local_projects": []string{"窓口", week}}, "given twice")
	wantError(t, cs, "update_task", map[string]any{"gid": "t2", "remove_local_projects": []string{week}}, "not sections")
	wantError(t, cs, "update_task", map[string]any{"gid": "t2", "add_local_projects": []string{"窓口"}, "dry_run": true})
	if n := pendingCount(t, st); n != 1 {
		t.Errorf("%d ops queued after refusals, want 1", n)
	}
	// a local task is moved, not listed
	var made WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "メモ", "local_only": true}, &made)
	wantError(t, cs, "update_task", map[string]any{"gid": made.TaskGID, "add_local_projects": []string{"窓口"}}, "use move_task")

	// the list of the local project: its local tasks, then the references, section by section
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"受付のメモ", "ソファを選ぶ", "今週のメモ", "電気の契約"}) {
		t.Errorf("list = %v", got)
	}
	for _, tk := range list.Tasks {
		if tk.Place.IsDesk() == tk.Linked {
			t.Errorf("%s: local %v, linked %v", tk.Name, tk.Place.IsDesk(), tk.Linked)
		}
		if tk.Linked && (tk.Link == nil || tk.Link.ProjectGID != p) {
			t.Errorf("%s: link %+v", tk.Name, tk.Link)
		}
	}
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "asana"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"ソファを選ぶ", "電気の契約"}) {
		t.Errorf("where asana = %v", got)
	}
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "local"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"受付のメモ", "今週のメモ"}) {
		t.Errorf("where local = %v", got)
	}
	// the assignee asked for narrows the references too
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "asana", "assignee": "u2"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"電気の契約"}) {
		t.Errorf("assignee u2 = %v", got)
	}

	// get_task says where it is listed
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "t3", "offline": true}, &got)
	if len(got.Task.LocalProjects) != 1 || got.Task.LocalProjects[0].GID != p || got.Task.LocalProjects[0].SectionName != "今週" {
		t.Errorf("local_projects = %+v", got.Task.LocalProjects)
	}
	// listed there already: nothing added
	mustCall(t, cs, "update_task", map[string]any{"gid": "t3", "add_local_projects": []string{"窓口"}}, &w)
	if len(w.LocalProjectsAdded) != 0 {
		t.Errorf("listed again = %+v", w)
	}
	wantError(t, cs, "list_tasks", map[string]any{"project": p, "where": "github"}, "local, asana or all")
	// taken off
	mustCall(t, cs, "update_task", map[string]any{"gid": "t3", "remove_local_projects": []string{"窓口"}}, &w)
	if !slices.Equal(w.LocalProjectsRemoved, []string{p}) {
		t.Errorf("remove = %+v", w)
	}
}

// --allow-write update_task:name lets the references through; naming them refuses to start.
func TestAllowWriteLocalProjects(t *testing.T) {
	if _, err := ParseAllowWrite([]string{"update_task:add_local_projects"}); err == nil {
		t.Error("--allow-write update_task:add_local_projects was taken")
	}
	s, st := allowServer(t, filepath.Join(t.TempDir(), "audit.jsonl"), "update_task:name")
	p, _ := linkProject(t, st)
	cs := connectAsEn(t, s, "test")
	before := pendingCount(t, st)
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "add_local_projects": []string{p}}, &w)
	if !w.LocalOnly || pendingCount(t, st) != before {
		t.Errorf("reference only under update_task:name = %+v", w)
	}
}
