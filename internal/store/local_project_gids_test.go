package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #319 (openspec/changes/archive/2026-12-22-local-project-gids design.md 10 章): the rows of the Asana
// tasks listed in local projects by reference, and of what is under them, carry the local
// projects (local_project_gids).

// listIn makes a local project listing tasks by reference and returns its gid.
func listIn(t *testing.T, s *Store, name string, tasks ...string) string {
	t.Helper()
	ctx := context.Background()
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: name}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskLink(ctx, tasks, p, "", desk.ByTUI, testNow)
	must(t, err)
	return p
}

func sorted(s ...string) []string { return slices.Sorted(slices.Values(s)) }

// theirs is another's task gid under parent ("" for none), named name.
func theirs(gid, parent, name string) model.Task {
	t := model.Task{GID: gid, Name: name, Assignee: &model.Ref{GID: "u2"}, ModifiedAt: chOld}
	if parent != "" {
		t.Parent = &model.Ref{GID: parent}
	}
	return t
}

func TestPulledListedTaskOfAnother(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	p := listIn(t, s, "窓口", "t2")
	t2 := othersTask()
	t2.Completed, t2.ModifiedAt = true, chNew
	pullMine(t, s, t2)
	pullMine(t, s, t2)
	got := changes(t, s)
	if len(got) != 1 || got[0].Op != readmodel.AsanaChangeTaskChanged || !slices.Equal(got[0].Changed, []string{"completed"}) ||
		!slices.Equal(got[0].LocalProjectGIDs, []string{p}) || !slices.Equal(got[0].ProjectGIDs, []string{"p1"}) {
		t.Fatalf("rows = %+v", got)
	}
	// taken off: no more rows, and the one there is as it was
	_, _, err := s.DeskUnlink(ctx, []string{"t2"}, "", desk.ByTUI, testNow)
	must(t, err)
	t2.Name = "Renamed"
	pullMine(t, s, t2)
	if got := changes(t, s); len(got) != 1 || !slices.Equal(got[0].LocalProjectGIDs, []string{p}) {
		t.Fatalf("rows after unlinking = %+v", got)
	}
}

// My task has the local projects too, all of them, sorted; without one it has none.
func TestPulledMineInSeveralLocalProjects(t *testing.T) {
	s := changesStore(t)
	t1 := myTask()
	t1.Name = "Before"
	pullMine(t, s, t1)
	a, b := listIn(t, s, "A", "t1"), listIn(t, s, "B", "t1")
	t1.Name = "After"
	pullMine(t, s, t1)
	got := changes(t, s)
	if len(got) != 2 || got[0].LocalProjectGIDs != nil || !slices.Equal(got[1].LocalProjectGIDs, sorted(a, b)) ||
		!slices.Equal(got[1].ProjectGIDs, []string{"p1"}) {
		t.Fatalf("rows = %+v", got)
	}
}

// Subtasks are listed as those above them are, up to maxProjectHops tasks, and every
// listed one on the way counts.
func TestPulledSubtasksOfListedTask(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	chain := []model.Task{theirs("a0", "", "x")}
	for i := 1; i <= maxProjectHops; i++ {
		chain = append(chain, theirs(fmt.Sprintf("a%d", i), fmt.Sprintf("a%d", i-1), "x"))
	}
	must(t, s.UpsertTasks(ctx, chain))
	top, mid := listIn(t, s, "上", "a0"), listIn(t, s, "中", "a2")
	for _, c := range chain {
		c.Name = "y"
		pullMine(t, s, c)
	}
	got := map[string][]string{}
	for _, c := range changes(t, s) {
		got[c.TaskGID] = c.LocalProjectGIDs
	}
	for i := range chain {
		want := []string{top}
		switch {
		case i == maxProjectHops: // (a0 is the 9th from it)
			want = []string{mid}
		case i >= 2:
			want = sorted(top, mid)
		}
		if g := fmt.Sprintf("a%d", i); !slices.Equal(got[g], want) {
			t.Errorf("%s: %v, want %v", g, got[g], want)
		}
	}
	if len(got) != len(chain) {
		t.Errorf("rows of %d tasks, want %d", len(got), len(chain))
	}
	// 9 tasks from the only listed one: nothing
	_, _, err := s.DeskUnlink(ctx, []string{"a2"}, "", desk.ByTUI, testNow)
	must(t, err)
	n := len(changes(t, s))
	far := chain[maxProjectHops]
	far.Name = "z"
	pullMine(t, s, far)
	if got := changes(t, s); len(got) != n {
		t.Errorf("a row past %d tasks: %+v", maxProjectHops, got[n:])
	}
}

// A subtask moved from under one listed task to under another tells both local projects;
// moved in from, or out to, an unlisted one, the one.
func TestPulledSubtaskMovedBetweenListed(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpsertTasks(ctx, []model.Task{theirs("a", "", "A"), theirs("b", "", "B"), theirs("c", "", "C"), theirs("sub", "c", "S")}))
	pa, pb := listIn(t, s, "A", "a"), listIn(t, s, "B", "b")
	for i, step := range []struct {
		parent string
		want   []string
	}{{"a", []string{pa}}, {"b", sorted(pa, pb)}, {"c", []string{pb}}} {
		pullMine(t, s, theirs("sub", step.parent, "S"))
		got := changes(t, s)
		if len(got) != i+1 || !slices.Equal(got[i].Changed, []string{"parent"}) || !slices.Equal(got[i].LocalProjectGIDs, step.want) {
			t.Fatalf("under %s: rows = %+v, want %v", step.parent, got, step.want)
		}
	}
}

// An unsent set_parent keeps the task away from the listed parent Asana has: no row, as it
// is in no local project here.
func TestPulledUnsentParentIsNotListed(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpsertTasks(ctx, []model.Task{theirs("a", "", "A"), theirs("c", "", "C"), theirs("sub", "a", "S")}))
	must(t, s.SetParentLocal(ctx, "sub", "c", Position{}, chNew))
	listIn(t, s, "A", "a")
	sub := theirs("sub", "a", "Renamed")
	pullMine(t, s, sub)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

// What is not recorded of a listed task of another: one new to the cache, the first sync,
// a prune, and what an UpsertTasks brings.
func TestPulledListedNotRecorded(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	listIn(t, s, "窓口", "t2")
	if _, err := s.PruneTasks(ctx, map[string]bool{"t1": true}); err != nil {
		t.Fatal(err)
	}
	t2 := othersTask()
	t2.ModifiedAt = chNew
	pullMine(t, s, t2) // (fetched again by its gid)
	t2.Name = "First sync"
	must(t, s.UpsertPulledTasks(ctx, []model.Task{t2}, "me", time.Time{}))
	t2.Name = "Search"
	must(t, s.UpsertTasks(ctx, []model.Task{t2}))
	pullMine(t, s, t2)
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

// The echo of my send to a listed task of another ends 2 minutes after the send; to mine,
// only the next pull ends it.
func TestPulledEchoOfListedTask(t *testing.T) {
	sent := chNew
	for _, c := range []struct {
		name  string
		task  model.Task
		after time.Duration
		rows  int
	}{
		{"others, at 2 minutes", othersTask(), 2 * time.Minute, 0},
		{"others, past 2 minutes", othersTask(), 2*time.Minute + time.Second, 1},
		{"others, before the send", othersTask(), -time.Minute, 0},
		{"mine, 15 minutes", myTask(), 15 * time.Minute, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := changesStore(t)
			old := recordNow
			recordNow = func() time.Time { return sent }
			t.Cleanup(func() { recordNow = old })
			listIn(t, s, "窓口", c.task.GID)
			must(t, s.tx(context.Background(), func(tx *sql.Tx) error { return markSent(context.Background(), tx, c.task.GID) }))
			recordNow = func() time.Time { return sent.Add(time.Hour) }
			c.task.ModifiedAt = sent.Add(c.after)
			pullMine(t, s, c.task)
			got := changes(t, s)
			if len(got) != c.rows || (c.rows == 1 && !slices.Equal(got[0].Changed, []string{"other"})) {
				t.Fatalf("rows = %+v, want %d", got, c.rows)
			}
			// the pull ended it either way
			c.task.ModifiedAt = c.task.ModifiedAt.Add(time.Minute)
			pullMine(t, s, c.task)
			if got := changes(t, s); len(got) != c.rows+1 {
				t.Fatalf("the next change: rows = %+v", got)
			}
		})
	}
}

func TestRemovedAndDroppedOfListedTask(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	must(t, s.UpsertTasks(ctx, []model.Task{theirs("sub", "t2", "S"), theirs("t9", "", "Not listed")}))
	p := listIn(t, s, "窓口", "t1", "t2")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	_, _, err = s.WithdrawMilestone(ctx, ops[0].ID, "r", chNew)
	must(t, err)
	for range 2 { // (the second finds nothing)
		if _, err := s.DeleteGoneTasks(ctx, []string{"t2", "t9"}); err != nil {
			t.Fatal(err)
		}
	}
	got := changes(t, s)
	if len(got) != 3 || got[0].Op != readmodel.AsanaChangeWriteDropped || got[1].Op != readmodel.AsanaChangeTaskRemoved ||
		got[2].Op != readmodel.AsanaChangeTaskRemoved || !slices.Equal(sorted(got[1].TaskGID, got[2].TaskGID), []string{"sub", "t2"}) {
		t.Fatalf("rows = %+v", got)
	}
	for _, c := range got {
		if !slices.Equal(c.LocalProjectGIDs, []string{p}) {
			t.Errorf("%s %s: %v, want [%s]", c.Op, c.TaskGID, c.LocalProjectGIDs, p)
		}
	}
	if linkCount(t, s) != 2 {
		t.Error("a reference went with its task")
	}
}

// A row from before the column, or one that cannot be read, has none; another account
// empties them all.
func TestLocalProjectsUnreadable(t *testing.T) {
	s := changesStore(t)
	for _, v := range []string{"[]", "", "{", `"x"`, `[1]`} {
		_, err := s.db.Exec(`INSERT INTO asana_changes(at, op, task_gid, local_project_gids) VALUES('x', 'task_changed', 't1', ?)`, v)
		must(t, err)
		_, err = s.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, name, local_project_gids) VALUES('x', 'tui', 'add_comment', 't1', '', ?)`, v)
		must(t, err)
	}
	for _, c := range changes(t, s) {
		if c.LocalProjectGIDs != nil {
			t.Errorf("%+v", c)
		}
	}
	acts, err := s.DeskActivity(context.Background(), 0, 0)
	must(t, err)
	if len(acts) != 5 {
		t.Fatalf("%d activity rows", len(acts))
	}
	for _, a := range acts {
		if a.LocalProjectGIDs != nil {
			t.Errorf("%+v", a)
		}
	}
}

// The query a pull runs for each task looks its references (and parents) up by their keys:
// it reads neither table whole (design 5.4).
func TestLinkedProjectsQueryPlan(t *testing.T) {
	s := newTestStore(t)
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+linkedProjectsSQL, "1", maxProjectHops)
	must(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		must(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	must(t, rows.Err())
	for _, want := range []string{"SEARCH l USING", "SEARCH t USING"} {
		if !slices.ContainsFunc(plan, func(d string) bool { return strings.HasPrefix(d, want) }) {
			t.Errorf("no %q in the plan:\n%s", want, strings.Join(plan, "\n"))
		}
	}
}

// newestRow is the newest activity row, which must be of action.
func newestRow(t *testing.T, s *Store, action desk.Action) readmodel.DeskActivity {
	t.Helper()
	acts, err := s.DeskActivity(context.Background(), 0, 1)
	must(t, err)
	if len(acts) != 1 || acts[0].Action != string(action) {
		t.Fatalf("newest row = %+v, want %s", acts, action)
	}
	return acts[0]
}

func TestActivityOfListedTask(t *testing.T) {
	s, p, _, week := linkStore(t)
	ctx := context.Background()
	want := func(action desk.Action, locals ...string) {
		t.Helper()
		if a := newestRow(t, s, action); !slices.Equal(a.LocalProjectGIDs, locals) {
			t.Errorf("%s: local projects %v, want %v (%+v)", action, a.LocalProjectGIDs, locals, a)
		}
	}
	_, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionLinkTask)
	_, err = s.DeskMoveLink(ctx, "1301", p, week, desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionMoveLink)
	child, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "1301", Name: "子"}, desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionCreateTask, p)
	grand, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: child, Name: "孫"}, desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionCreateTask, p)
	_, err = s.DeskAddComment(ctx, grand, "メモ", desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionAddComment, p)
	_, err = s.DeskAddComment(ctx, "1301", "会話", desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionAddComment, p)
	_, err = s.DeskDeleteTask(ctx, grand, desk.ByTUI, testNow, nil)
	must(t, err)
	want(desk.ActionDeleteTask, p)
	// not in the cache: the reference alone tells it
	_, err = s.db.Exec("DELETE FROM tasks WHERE gid = '1301'")
	must(t, err)
	_, err = s.DeskDeleteAnchored(ctx, "1301", desk.ByTUI, testNow, nil)
	must(t, err)
	want(desk.ActionDeleteAnchored, p)
	// a task in the local project itself, and an unlisted Asana task's thread
	_, err = s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "中"}, desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionCreateTask)
	_, err = s.DeskAddComment(ctx, "1302", "会話", desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionAddComment)
	_, _, err = s.DeskUnlink(ctx, []string{"1301"}, p, desk.ByTUI, testNow)
	must(t, err)
	want(desk.ActionUnlinkTask)
}

func TestApprovalRowsOfListedTask(t *testing.T) {
	for _, how := range []string{"discarded", "reset"} {
		t.Run(how, func(t *testing.T) {
			s := textFieldStore(t)
			p := listIn(t, s, "窓口", "t1")
			must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
			sealed(t, s, apvA)
			if how == "reset" {
				if _, err := s.ResetUpTo(context.Background(), AnyUnsent, testNow); err != nil {
					t.Fatal(err)
				}
			} else {
				must(t, s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false))
			}
			a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
			if !slices.Equal(a.LocalProjectGIDs, []string{p}) || !slices.Equal(a.ProjectGIDs, []string{"p1"}) {
				t.Fatalf("row = %+v, want local project %s", a, p)
			}
		})
	}
}
