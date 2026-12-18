package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Who does a local task (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md 10 章 1〜4).

const aiBy = "mcp:claude-code"

// waitOn records that waiting waits on dep (the edges stage 2 writes).
func waitOn(t *testing.T, s *Store, waiting, dep string) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), `INSERT INTO desk_task_deps(task_gid, dependency_gid) VALUES(?, ?)`, waiting, dep)
	must(t, err)
}

// 10 章 1: the tasks from before the migration have no assignee.
func TestDeskAssigneeMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	idx := slices.IndexFunc(migrations, func(m string) bool {
		return strings.Contains(m, "ALTER TABLE desk_tasks ADD COLUMN assignee ")
	})
	if idx < 0 {
		t.Fatal("no migration of desk_tasks.assignee")
	}
	g := newDeskGID()
	rollbackTo(t, s.db, idx)
	_, err := s.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, name) VALUES(?, '', '', '前からある')`, g)
	must(t, err)
	s.Close()
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	r, err := s.DeskTaskRecord(ctx, g)
	must(t, err)
	if r.Assignee != "" || r.AssigneeBy != "" || r.AssigneeAt != "" {
		t.Fatalf("assignee %q by %q at %q", r.Assignee, r.AssigneeBy, r.AssigneeAt)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM desk_task_deps`).Scan(&n))
}

// 10 章 2: an assignee not given is the writer's; given, it is kept with who and when.
func TestDeskAssigneeCreate(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	for _, c := range []struct {
		by, given, want, wantBy string
	}{
		{desk.ByTUI, "", "me", desk.ByTUI},
		{desk.ByCLI, "", "me", desk.ByCLI},
		{desk.ByCLIAgent, "", "agent", desk.ByCLIAgent},
		{aiBy, "", "agent", aiBy},
		{desk.BySystem, "", "", ""},
		{aiBy, "me", "me", aiBy},
		{aiBy, "none", "", ""},
		{desk.ByTUI, "agent", "agent", desk.ByTUI},
	} {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", Assignee: c.given}, c.by, testNow)
		must(t, err)
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		wantAt := ""
		if c.want != "" {
			wantAt = r.ChangedAt
		}
		if r.Assignee != c.want || r.AssigneeBy != c.wantBy || r.AssigneeAt != wantAt || (c.want != "" && r.AssigneeAt == "") {
			t.Errorf("%s gives %q: %q by %q at %q", c.by, c.given, r.Assignee, r.AssigneeBy, r.AssigneeAt)
		}
	}
	before := deskCounts(t, s)
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", Assignee: "Partner"}, aiBy, testNow); !errors.Is(err, desk.ErrAssignee) {
		t.Errorf("a person: %v", err)
	}
	if after := deskCounts(t, s); after != before {
		t.Errorf("a refused create wrote rows: %v → %v", before, after)
	}
}

// 10 章 4: what an agent may not do to the user's task, and what it may.
func TestDeskAssigneeProtectedUpdate(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	asked, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", Assignee: "me"}, aiBy, testNow)
	must(t, err)
	mine, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "人の手順"}, desk.ByTUI, testNow)
	must(t, err)
	waited, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "人が待たれる"}, desk.ByTUI, testNow)
	must(t, err)
	waiting, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "待つ"}, aiBy, testNow)
	must(t, err)
	waitOn(t, s, waiting, waited)

	for _, c := range []struct {
		g string
		c desk.TaskChanges
	}{
		{asked, desk.TaskChanges{Completed: ptr(true)}},
		{asked, desk.TaskChanges{Assignee: ptr("agent")}},
		{asked, desk.TaskChanges{Assignee: ptr("none")}},
		{asked, desk.TaskChanges{Assignee: ptr("")}},
		{asked, desk.TaskChanges{Name: ptr("名前も"), Completed: ptr(true)}},
		{waited, desk.TaskChanges{Completed: ptr(true)}},
		{waited, desk.TaskChanges{Assignee: ptr("agent")}},
	} {
		before, err := s.DeskTaskRecord(ctx, c.g)
		must(t, err)
		if _, err := s.DeskUpdateTask(ctx, c.g, c.c, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("%s %+v: %v, want ErrProtected", before.Name, c.c, err)
		}
		if after, err := s.DeskTaskRecord(ctx, c.g); err != nil || after.Name != before.Name || after.Completed || after.Assignee != "me" || after.ChangedAt != before.ChangedAt {
			t.Errorf("a refused update changed %+v → %+v", before, after)
		}
	}
	// What it may: rename, give it to the user again, complete the user's task nobody waits on.
	_, err = s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Name: ptr("確認して 2"), Assignee: ptr("me")}, aiBy, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, mine, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	// Once the waiting task is done, the user's task is not waited on. (The agent may not
	// end the wait itself, Issue #296 段 2: the user completes the waiting task.)
	if _, err := s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("the agent completed the task waiting on the user's: %v", err)
	}
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waited, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	// The user may do anything.
	_, err = s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Assignee: ptr("agent"), Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	r, err := s.DeskTaskRecord(ctx, asked)
	must(t, err)
	if r.Assignee != "agent" || r.AssigneeBy != desk.ByTUI || !r.Completed {
		t.Errorf("the user's change: %+v", r)
	}
	// Unassigned, who decided it is cleared.
	_, err = s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Assignee: ptr("none")}, desk.ByTUI, testNow, nil)
	must(t, err)
	if r, _ := s.DeskTaskRecord(ctx, asked); r.Assignee != "" || r.AssigneeBy != "" || r.AssigneeAt != "" {
		t.Errorf("none: %+v", r)
	}
}

// 10 章 4: deleting the user's task, its parent, its project, or what is placed on an
// Asana task with it, is refused for an agent: nothing deleted, nothing kept.
func TestDeskAssigneeProtectedDelete(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, desk.ByTUI, testNow)
	must(t, err)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親", ProjectGID: p}, aiBy, testNow)
	must(t, err)
	asked, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", ParentGID: parent, Assignee: "me"}, aiBy, testNow)
	must(t, err)
	placed, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "置いた", ParentGID: anchorGID}, aiBy, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "置いた確認", ParentGID: placed, Assignee: "me"}, aiBy, testNow)
	must(t, err)

	before := deskCounts(t, s)
	kept := 0
	keep := func(readmodel.DeskRows) error { kept++; return nil }
	for name, del := range map[string]func() error{
		"the task":         func() error { _, err := s.DeskDeleteTask(ctx, asked, aiBy, testNow, keep); return err },
		"its parent":       func() error { _, err := s.DeskDeleteTask(ctx, parent, aiBy, testNow, keep); return err },
		"its project":      func() error { _, err := s.DeskDeleteProject(ctx, p, aiBy, testNow, keep); return err },
		"the Asana task's": func() error { _, err := s.DeskDeleteAnchored(ctx, anchorGID, aiBy, testNow, keep); return err },
	} {
		if err := del(); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("%s: %v, want ErrProtected", name, err)
		}
	}
	if after := deskCounts(t, s); after != before || kept != 0 {
		t.Errorf("refused deletes: rows %v → %v, kept %d", before, after, kept)
	}
	// The user deletes it.
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, nil)
	must(t, err)
}

// 10 章 4: sending the user's task (alone, with its parent, or its project) is refused for
// an agent, and the dry run's check says so too.
func TestDeskAssigneeProtectedSend(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "上げる"}, desk.ByTUI, testNow)
	must(t, err)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親", ProjectGID: p}, aiBy, testNow)
	must(t, err)
	asked, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", ParentGID: parent, Assignee: "me"}, aiBy, testNow)
	must(t, err)
	other, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "ほか"}, aiBy, testNow)
	must(t, err)

	if _, err := s.DeskSendTask(ctx, sendInput(asked), aiBy, testNow); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("send the task: %v", err)
	}
	if _, err := s.DeskSendTask(ctx, sendInput(parent), aiBy, testNow); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("send its parent with subtasks: %v", err)
	}
	for name, err := range map[string]error{
		"dry run of the task":   s.DeskCheckAgentSend(ctx, aiBy, []string{asked}, false, ""),
		"dry run of the parent": s.DeskCheckAgentSend(ctx, aiBy, []string{parent}, true, ""),
		"dry run of a project":  s.DeskCheckAgentSend(ctx, aiBy, nil, false, p),
	} {
		if !errors.Is(err, desk.ErrProtected) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r, _ := s.DeskTaskRecord(ctx, asked); r.SentTo != "" {
		t.Errorf("a refused send went: %+v", r)
	}
	if ops, _ := s.PendingOps(ctx); len(ops) != 0 {
		t.Errorf("a refused send queued %d", len(ops))
	}
	// Without its subtasks the parent goes; another task goes; the user sends anything.
	must(t, s.DeskCheckAgentSend(ctx, aiBy, []string{parent}, false, ""))
	must(t, s.DeskCheckAgentSend(ctx, desk.ByTUI, nil, false, p))
	_, err = s.DeskSendTask(ctx, sendInput(other), aiBy, testNow)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(parent), desk.ByTUI, testNow)
	must(t, err)
}

// 10 章 4: agents make at most 200 incomplete tasks the user's; completed ones and the
// user's own do not count.
func TestDeskAgentAssignedMeLimit(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	var last string
	for i := range desk.MaxAgentAssignedMe {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認", Assignee: "me"}, aiBy, testNow)
		if err != nil {
			t.Fatalf("create %d: %v", i+1, err)
		}
		last = g
	}
	_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認", Assignee: "me"}, aiBy, testNow)
	if !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Fatalf("201st create: %v", err)
	}
	own, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "自分の"}, aiBy, testNow)
	must(t, err)
	if _, err := s.DeskUpdateTask(ctx, own, desk.TaskChanges{Assignee: ptr("me")}, aiBy, testNow, nil); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("201st by a change: %v", err)
	}
	// A completed one does not count, and is not counted when made the user's.
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "済み", Assignee: "me", Completed: true}, aiBy, testNow)
	must(t, err)
	// The user's own tasks do not count.
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "人の"}, desk.ByTUI, testNow)
	must(t, err)
	// The user completes one: there is room again.
	_, err = s.DeskUpdateTask(ctx, last, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, own, desk.TaskChanges{Assignee: ptr("me")}, aiBy, testNow, nil)
	must(t, err)
	// Reopening a 201st by an agent is refused.
	if _, err := s.DeskUpdateTask(ctx, last, desk.TaskChanges{Completed: ptr(false)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("reopen past the limit: %v", err)
	}
}

// 10 章 7: the list narrows local tasks by their own assignee.
func TestDeskTasksByLocalAssignee(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	me, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "人"}, desk.ByTUI, testNow)
	must(t, err)
	ag, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "AI"}, aiBy, testNow)
	must(t, err)
	no, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "未定", Assignee: "none"}, desk.ByTUI, testNow)
	must(t, err)
	gids := func(f readmodel.TaskFilter) []string {
		ts, err := s.DeskTasks(ctx, f)
		must(t, err)
		var out []string
		for _, x := range ts {
			out = append(out, x.GID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(g ...string) []string { slices.Sort(g); return g }
	for _, c := range []struct {
		local []string
		want  []string
	}{
		{nil, sorted(me, ag, no)},
		{[]string{}, nil},
		{[]string{"me"}, []string{me}},
		{[]string{"agent"}, []string{ag}},
		{[]string{""}, []string{no}},
		{[]string{"me", ""}, sorted(me, no)},
	} {
		if got := gids(readmodel.TaskFilter{LocalAssignees: c.local}); !slices.Equal(got, c.want) {
			t.Errorf("LocalAssignees %q: %v, want %v", c.local, got, c.want)
		}
	}
	ts, err := s.DeskTasks(ctx, readmodel.TaskFilter{LocalAssignees: []string{"agent"}})
	must(t, err)
	if len(ts) != 1 || ts[0].LocalAssignee != "agent" || ts[0].LocalAssigneeBy != aiBy || ts[0].LocalAssigneeAt == "" {
		t.Errorf("summary: %+v", ts)
	}
}

// A send to GitHub takes the task off the desk as a send to Asana does: an agent may not
// send the user's task there either (alone or as a subtask), nor see it as sendable in the
// dry run; the user may.
func TestDeskAssigneeProtectedGitHubSend(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, aiBy, testNow)
	must(t, err)
	asked, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", ParentGID: parent, Assignee: "me"}, aiBy, testNow)
	must(t, err)
	send := func(g, by string) readmodel.GitHubSend {
		return readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Viewer: "U_1", By: by,
			Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
				body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
				return root.Name, body, err
			}}
	}
	for _, g := range []string{asked, parent} {
		if _, err := st.PlanGitHubSend(ctx, send(g, aiBy)); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("dry run of %s: %v", g, err)
		}
		if _, err := st.QueueGitHubSend(ctx, send(g, aiBy), testNow); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("send of %s: %v", g, err)
		}
	}
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	if len(ops) != 0 {
		t.Fatalf("a refused send queued %+v", ops)
	}
	if r, _ := st.DeskTaskRecord(ctx, asked); r.SentTo != "" {
		t.Errorf("a refused send took it: %+v", r)
	}
	_, err = st.PlanGitHubSend(ctx, send(parent, desk.ByTUI))
	must(t, err)
	_, err = st.QueueGitHubSend(ctx, send(parent, desk.ByTUI), testNow)
	must(t, err)
}

// 10 章 11: a restored backup keeps the assignee, on one line, and drops one it cannot have.
func TestDeskRestoredAssigneeAttack(t *testing.T) {
	for _, c := range []struct {
		in             readmodel.DeskTaskRow
		want, wantByIs string
	}{
		{readmodel.DeskTaskRow{Assignee: "me", AssigneeBy: aiBy, AssigneeAt: "2026-12-18T00:00:00Z"}, "me", aiBy},
		{readmodel.DeskTaskRow{Assignee: "Partner", AssigneeBy: aiBy}, "", ""},
		{readmodel.DeskTaskRow{Assignee: "agent", AssigneeBy: "mcp:x\n\x1b[31m" + strings.Repeat("y", 200)}, "agent", "mcp:x [31m" + strings.Repeat("y", 54)},
	} {
		a, by, _ := restoredAssignee(c.in)
		if a != c.want || by != c.wantByIs {
			t.Errorf("restored %+v: %q by %q", c.in, a, by)
		}
	}
}
