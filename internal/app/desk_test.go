package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// The local-only (desk) use cases of Issue #99 (tasks.md 2 章), on a real store with a
// small Asana cache: project p1 "新居" (sections s1, s2) with task t1, project p2
// "作業メモ 2024", and tasks a1..a3 assigned to me.

const deskBy = "mcp:claude-code"

type deskEnv struct {
	t      *testing.T
	ctx    context.Context
	st     *store.Store
	path   string
	uc     *app.UseCases
	backup string
	now    time.Time
	// clockMu guards now in clock: some tests write at the same time.
	clockMu sync.Mutex
	// deskCheck is cacheDeskGIDs' own connection and query (made at its first check).
	deskCheck *deskCheck
}

func newDeskEnv(t *testing.T) *deskEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertUser(ctx, asana.User{GID: "me", Name: "Me"}))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{
		{GID: "p1", Name: "新居", Members: []asana.Ref{{GID: "me"}}},
		{GID: "p2", Name: "作業メモ 2024", Members: []asana.Ref{{GID: "me"}}},
	}, "me"))
	must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}}))
	must(st.ReplaceSections(ctx, "p2", []asana.Section{{GID: "s3", Name: "メモ"}}))
	tasks := []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: ref("w1"),
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}}}
	for _, g := range []string{"a1", "a2", "a3"} {
		tasks = append(tasks, asana.Task{GID: g, Name: "担当 " + g, Workspace: ref("w1"), Assignee: ref("me"),
			Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s2")}}})
	}
	must(st.UpsertTasks(ctx, tasks))
	backup := filepath.Join(t.TempDir(), "backups")
	e := &deskEnv{t: t, ctx: ctx, st: st, path: path, backup: backup,
		now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	e.uc = wire.UseCases(st).WithDesk(deskBy, backup)
	return e
}

// clock moves a second forward at each reading, so that every write has its own time.
func (e *deskEnv) clock() time.Time {
	e.clockMu.Lock()
	defer e.clockMu.Unlock()
	e.now = e.now.Add(time.Second)
	return e.now
}

func (e *deskEnv) tasks() *app.Tasks         { return e.uc.Tasks(e.clock, nil) }
func (e *deskEnv) desk() *app.Desk           { return e.uc.Desk(e.clock) }
func (e *deskEnv) sections() *app.Sections   { return e.uc.Sections(e.clock) }
func (e *deskEnv) taskOps() *app.TaskOps     { return e.uc.TaskOps(e.clock) }
func (e *deskEnv) comments() *app.Comments   { return e.uc.Comments(e.clock) }
func (e *deskEnv) projects() *app.Projects   { return e.uc.Projects(e.clock) }
func (e *deskEnv) relations() *app.Relations { return e.uc.Relations(e.clock) }

// must fails the test when the last of vals (a call's results) is an error.
func (e *deskEnv) must(vals ...any) {
	e.t.Helper()
	if len(vals) == 0 {
		return
	}
	if err, ok := vals[len(vals)-1].(error); ok && err != nil {
		e.t.Fatal(err)
	}
}

// unsent is the number of outbox entries.
func (e *deskEnv) unsent() int {
	e.t.Helper()
	n, err := e.st.UnsentCount(e.ctx)
	e.must(err)
	return n
}

// noOutbox fails when anything was queued for Asana.
func (e *deskEnv) noOutbox() {
	e.t.Helper()
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) > 0 {
		e.t.Fatalf("the outbox has %d entries (first %s %s); the desk must queue nothing", len(ops), ops[0].Kind, ops[0].TaskGID)
	}
}

func (e *deskEnv) record(g string) readmodel.DeskTaskRow {
	e.t.Helper()
	r, err := e.st.DeskTaskRecord(e.ctx, g)
	e.must(err)
	return r
}

// sql runs SQL on the store's file (what later stages do, such as marking a task sent).
func (e *deskEnv) sql(q string, args ...any) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	_, err = db.ExecContext(e.ctx, q, args...)
	e.must(err)
}

func (e *deskEnv) project(name string) string {
	e.t.Helper()
	g, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: name})
	e.must(err)
	return g
}

func (e *deskEnv) task(nt desk.NewTask) string {
	e.t.Helper()
	g, err := e.desk().CreateTask(e.ctx, nt)
	e.must(err)
	return g
}

// --- 作り先 (design.md 3 章 create_task の作り先) ---

func TestDeskCreateDestinations(t *testing.T) {
	e := newDeskEnv(t)
	blog := e.project("ブログ下書き")
	blogFirst := mustProject(t, e, blog).Sections[0].GID
	parent := e.task(desk.NewTask{ProjectGID: blog, Name: "親"})

	for _, tc := range []struct {
		name        string
		in          app.CreateTaskInput
		wantProject string // "" with wantErr
		wantParent  string
		wantErr     error
		errHas      string
	}{
		{name: "a desk parent: a subtask, in its project", in: app.CreateTaskInput{Parent: parent},
			wantProject: blog, wantParent: parent},
		{name: "a desk parent with local_only", in: app.CreateTaskInput{Parent: parent, LocalOnly: true},
			wantProject: blog, wantParent: parent},
		{name: "local_only and a local project's name", in: app.CreateTaskInput{LocalOnly: true, Project: "ブログ"},
			wantProject: blog},
		{name: "local_only and a local project's gid", in: app.CreateTaskInput{LocalOnly: true, Project: blog},
			wantProject: blog},
		{name: "a desk project without local_only", in: app.CreateTaskInput{Project: blog},
			wantProject: blog},
		// Issue #151 段 2: placed in the Asana project, still local-only (by its whole name or gid).
		{name: "local_only and an Asana project's name", in: app.CreateTaskInput{LocalOnly: true, Project: "新居"},
			wantProject: "p1"},
		{name: "local_only and an Asana project's gid and section", in: app.CreateTaskInput{LocalOnly: true, Project: "p1", Section: "手続き"},
			wantProject: "p1"},
		{name: "local_only and a part of an Asana project's name", in: app.CreateTaskInput{LocalOnly: true, Project: "新"},
			wantErr: readmodel.ErrNotFound, errHas: "only a part of an Asana project's name"},
		{name: "local_only and an Asana task being created", in: app.CreateTaskInput{LocalOnly: true, Parent: "local:waiting"},
			wantErr: app.ErrDeskUnsupported, errHas: "local_only"},
		{name: "local_only and an Asana parent with a project", in: app.CreateTaskInput{LocalOnly: true, Parent: "t1", Project: "p1"},
			wantErr: app.ErrDeskUnsupported, errHas: "local_only"},
		{name: "an Asana parent and a desk project", in: app.CreateTaskInput{Parent: "t1", Project: blog},
			wantErr: app.ErrDeskUnsupported},
		{name: "a local project's name without local_only", in: app.CreateTaskInput{Project: "ブログ下書き"},
			wantErr: readmodel.ErrNotFound, errHas: "pass local_only: true"},
		{name: "local_only with tags", in: app.CreateTaskInput{LocalOnly: true, Tags: []string{"急ぎ"}},
			wantErr: app.ErrDeskUnsupported, errHas: "tags cannot be set"},
		{name: "local_only with someone else", in: app.CreateTaskInput{LocalOnly: true, Assignee: "hanako"},
			wantErr: desk.ErrAssignee, errHas: "hanako"},
		{name: "local_only with a local section by name", in: app.CreateTaskInput{LocalOnly: true, Project: blog, Section: desk.FirstSectionName(i18n.Ja)},
			wantProject: blog},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Name = "タスク " + tc.name
			before := e.unsent()
			g, err := gidOf(e.tasks().Create(e.ctx, tc.in))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || !strings.Contains(fmtErr(err), tc.errHas) {
					t.Fatalf("Create = %q, %v; want %v with %q", g, err, tc.wantErr, tc.errHas)
				}
				if g != "" {
					t.Errorf("a gid %q with the error", g)
				}
			} else {
				if err != nil || !gid.IsDesk(g) {
					t.Fatalf("Create = %q, %v; want a desk gid", g, err)
				}
				r := e.record(g)
				if r.ProjectGID != tc.wantProject || r.ParentGID != tc.wantParent {
					t.Errorf("in project %s parent %s; want %s %s", r.ProjectGID, r.ParentGID, tc.wantProject, tc.wantParent)
				}
				if r.ParentGID == "" && r.SectionGID != blogFirst && r.ProjectGID == blog {
					t.Errorf("in section %s; want the first one %s", r.SectionGID, blogFirst)
				}
				if r.CreatedBy != deskBy || r.ChangedBy != deskBy {
					t.Errorf("created / changed by %q %q; want %q", r.CreatedBy, r.ChangedBy, deskBy)
				}
			}
			if n := e.unsent(); n != before {
				t.Errorf("the outbox went from %d to %d", before, n)
			}
		})
	}

	// Without local_only and with an Asana project's name, the task goes to Asana as before.
	g, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "Asana に", Project: "新居"}))
	if err != nil || gid.IsDesk(g) || e.unsent() != 1 {
		t.Fatalf("Create in Asana = %q, %v (outbox %d)", g, err, e.unsent())
	}
}

func fmtErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func mustProject(t *testing.T, e *deskEnv, g string) readmodel.ProjectView {
	t.Helper()
	p, err := e.st.DeskProject(e.ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// local_only alone goes to 作業メモ, made once and remembered by gid: a rename does not make
// another, and an Asana project named like it is not used (部分一致で反対側に作らない).
func TestDeskDefaultProject(t *testing.T) {
	e := newDeskEnv(t)
	// No local 作業メモ yet; Asana has 作業メモ 2024: a project named for local_only is refused.
	if _, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", LocalOnly: true, Project: "作業メモ"}); !errors.Is(err, readmodel.ErrNotFound) ||
		!strings.Contains(err.Error(), "only a part of an Asana project's name") {
		t.Fatalf("local_only into 作業メモ before it exists: %v", err)
	}
	e.noOutbox()
	if ps, _ := e.st.DeskProjects(e.ctx); len(ps) != 0 {
		t.Fatalf("the refused create made projects %v", ps)
	}

	g1, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "手順", LocalOnly: true}))
	e.must(err)
	memo := e.record(g1).ProjectGID
	if p := mustProject(t, e, memo); p.Name != desk.DefaultProjectName(i18n.Ja) {
		t.Fatalf("local_only went to %q", p.Name)
	}
	_, _, err = e.projects().Update(e.ctx, memo, app.UpdateProjectInput{Name: ptr("メモ")})
	e.must(err)
	g2, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "次", LocalOnly: true}))
	e.must(err)
	if e.record(g2).ProjectGID != memo {
		t.Errorf("after the rename the task went to %s, not %s", e.record(g2).ProjectGID, memo)
	}
	if ps, _ := e.st.DeskProjects(e.ctx); len(ps) != 1 {
		t.Errorf("%d local projects; want the one renamed", len(ps))
	}
	e.noOutbox()
}

func ptr[T any](v T) *T { return &v }

// --- 振り分け: the use cases that write Asana take desk: gids to Desk ---

func TestDeskRouting(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("調べもの")
	parent, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "親", Project: p, Notes: "# 見出し\n\n- a"}))
	e.must(err)
	child, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "子", Parent: parent, Due: "2026-12-24"})
	e.must(err)
	if r := e.record(child); r.ParentGID != parent || r.DueOn != "2026-12-24" {
		t.Fatalf("CreateHere: %+v", r)
	}
	if r := e.record(parent); r.NotesMD != "# 見出し\n\n- a" {
		t.Errorf("notes kept as %q; want the Markdown as it is", r.NotesMD)
	}

	// Update: the fields a local task has, and its own assignee (Issue #296): me is set.
	u, _, err := e.tasks().Update(e.ctx, child, app.UpdateTaskInput{Name: ptr("子 2"), Completed: ptr(true), Due: ptr("2026-12-25"), Assignee: ptr("none")})
	e.must(err)
	// (none, not me: a task an agent made the user's is the user's to delete, with its parent)
	if u.Assignee == nil || *u.Assignee != "" {
		t.Errorf("assignee none resolved to %v; want \"\"", u.Assignee)
	}
	if r := e.record(child); r.Name != "子 2" || !r.Completed || r.DueOn != "2026-12-25" || r.ChangedBy != deskBy || r.Assignee != "" {
		t.Errorf("after Update: %+v", r)
	}

	// The second section, by name; moving there by MoveAt, Move and MoveHere.
	sec, err := gidOf(e.sections().Create(e.ctx, "調べもの", "あとで", app.SectionPlace{}))
	e.must(err)
	if !gid.IsDesk(sec) {
		t.Fatalf("section %q", sec)
	}
	e.must(e.sections().Move(e.ctx, parent, "", "あとで"))
	if e.record(parent).SectionGID != sec {
		t.Errorf("Move: in %s, want %s", e.record(parent).SectionGID, sec)
	}
	e.must(e.sections().MoveHere(e.ctx, parent, p, ""))
	first := mustProject(t, e, p).Sections[0].GID
	if e.record(parent).SectionGID != first {
		t.Errorf("MoveHere to the project: in %s, want the first section %s", e.record(parent).SectionGID, first)
	}
	other, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "別", Project: p, Section: sec})
	e.must(err)
	e.must(e.sections().MoveAt(e.ctx, parent, "", "", model.Position{Before: other}))
	if r := e.record(parent); r.SectionGID != sec || r.Position >= e.record(other).Position {
		t.Errorf("MoveAt before %s: %+v", other, r)
	}
	e.must(e.sections().MoveAt(e.ctx, other, p, "", model.Position{}))
	if e.record(other).SectionGID != first {
		t.Errorf("MoveAt to the project only: in %s, want its first section", e.record(other).SectionGID)
	}

	// Parents.
	e.must(e.taskOps().SetParent(e.ctx, other, parent, model.Position{}))
	if e.record(other).ParentGID != parent {
		t.Errorf("SetParent: parent %q", e.record(other).ParentGID)
	}
	e.must(e.taskOps().SetParent(e.ctx, other, "", model.Position{}))
	if e.record(other).ParentGID != "" {
		t.Errorf("SetParent to top: parent %q", e.record(other).ParentGID)
	}

	// Comments.
	c, err := gidOf(e.comments().Add(e.ctx, parent, "**メモ**"))
	e.must(err)
	e.must(e.comments().Edit(e.ctx, c, "メモ 2"))
	d, err := e.st.DeskTask(e.ctx, parent)
	e.must(err)
	if len(d.Stories) != 1 || d.Stories[0].Text != "メモ 2" {
		t.Errorf("comments %+v", d.Stories)
	}
	e.must(e.comments().Delete(e.ctx, c))

	// Sections: rename, reorder, delete, by name and by gid.
	e.must(e.sections().Rename(e.ctx, "調べもの", "あとで", "後回し"))
	e.must(e.sections().Reorder(e.ctx, p, "後回し", app.SectionPlace{Before: desk.FirstSectionName(i18n.Ja)}))
	if secs := mustProject(t, e, p).Sections; secs[0].Name != "後回し" {
		t.Errorf("sections %+v", secs)
	}
	e.must(e.sections().Move(e.ctx, parent, p, desk.FirstSectionName(i18n.Ja)))
	e.must(e.sections().Delete(e.ctx, p, "後回し"))
	g, err := e.sections().CreateHere(e.ctx, p, "末尾", "", "")
	e.must(err)
	e.must(e.sections().RenameHere(e.ctx, g, "末尾 2"))
	e.must(e.sections().ReorderHere(e.ctx, g, mustProject(t, e, p).Sections[0].GID, ""))
	e.must(e.sections().DeleteHere(e.ctx, g))

	// The project.
	_, pu, err := e.projects().Update(e.ctx, "調べもの", app.UpdateProjectInput{Notes: ptr("説明"), Color: ptr("red"), Archived: ptr(true)})
	e.must(err)
	if pu.Count() != 3 {
		t.Errorf("update count %d", pu.Count())
	}
	pv := mustProject(t, e, p)
	if !pv.Archived {
		t.Errorf("not archived: %+v", pv)
	}

	// Delete: the plan, then the task with its subtask.
	plan, err := e.taskOps().PlanDelete(e.ctx, parent)
	e.must(err)
	if plan.Name != "親" || plan.Subtasks != 1 || !plan.Local {
		t.Errorf("plan %+v", plan)
	}
	_, _, err = e.taskOps().Delete(e.ctx, parent)
	e.must(err)
	if _, err := e.st.DeskTaskRecord(e.ctx, child); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("the subtask is still there: %v", err)
	}
	e.noOutbox()
}

// --- 使えない項目 ---

func TestDeskUnsupported(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ"})
	before := e.record(g)

	checks := []struct {
		name   string
		err    error
		errHas []string
	}{}
	add := func(name string, err error, has ...string) {
		checks = append(checks, struct {
			name   string
			err    error
			errHas []string
		}{name, err, has})
	}
	// a milestone is a local-only task's own (Issue #293); an approval is not
	_, err := e.tasks().ResolveUpdateFor(e.ctx, g, app.UpdateTaskInput{Subtype: ptr("milestone"), Approval: ptr("approved"), Assignee: ptr("hanako"), Liked: ptr(true)})
	// (a local-only task has an assignee of its own, Issue #296: a person is refused apart)
	add("subtype, approval, assignee, liked", err, "task "+g+": approval_status, liked cannot be set on a local-only task",
		"supported: name, notes, completed, due_on, start_on, resource_subtype, assignee", "send_to_asana")
	_, err = e.relations().Resolve(e.ctx, g, app.RelationsInput{AddTags: []string{"急ぎ"}, AddFollowers: []string{"me"}})
	add("tags and followers", err, "tags, followers cannot be set on a local-only task")
	_, err = e.relations().ResolveFields(e.ctx, g, map[string]any{"優先度": "高"})
	add("custom fields", err, "custom_fields")
	add("tag", e.relations().SetTag(e.ctx, g, "tag1", true), "tags")
	add("dependency", e.relations().SetDependency(e.ctx, g, "t1", true), "dependencies")
	_, err = e.uc.Copies(t.TempDir(), e.clock).Duplicate(e.ctx, g, "")
	add("duplicate", err, "duplicate_task works on Asana only; "+g+" is local-only (send_to_asana it first)")
	_, err = e.uc.Copies(t.TempDir(), e.clock).Attach(e.ctx, g, "/nonexistent")
	add("attach", err, "upload_attachment works on Asana only")
	_, err = e.uc.TimeTracking(e.clock).Add(e.ctx, g, "30", "")
	add("time", err, "time tracking works on Asana only")
	_, err = e.uc.Status(e.clock).Create(e.ctx, app.StatusInput{Project: p, Status: "on_track", Text: "順調"})
	add("status", err, "create_status_update works on Asana only")
	_, _, err = e.uc.Briefs(e.clock).Save(e.ctx, p, app.BriefInput{Title: ptr("x")})
	add("brief", err, "project briefs works on Asana only")
	_, _, err = e.uc.ProjectFields(e.clock).List(e.ctx, p, false)
	add("project fields", err, "project custom fields works on Asana only")
	add("my tasks", e.sections().MoveMine(e.ctx, g, "今日"), "My Tasks sections")
	_, _, err = e.projects().Update(e.ctx, p, app.UpdateProjectInput{Owner: ptr("me"), DueOn: ptr("2026-12-31")})
	add("project owner", err, "project "+p+": owner, due_on cannot be set on a local-only project")
	// Across the desk and Asana.
	add("Asana task into a local project", e.sections().MoveHere(e.ctx, "t1", p, ""), "use copy_to_local")
	add("Asana task into a local project (MoveAt)", errOf(e.sections().MoveAt(e.ctx, "t1", p, "", model.Position{})), "use copy_to_local")
	add("local task under an Asana one not created yet", errOf(e.taskOps().SetParent(e.ctx, g, "local:x", model.Position{})), "use send_to_asana")
	add("Asana task under a local one", errOf(e.taskOps().SetParent(e.ctx, "t1", g, model.Position{})), "use copy_to_local")
	_, err = e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddDependencies: []string{g}})
	add("Asana task depending on a local one", err, "send_to_asana")
	_, err = e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddProjects: []string{p}})
	add("Asana task into a local project (relations)", err, "copy_to_local")

	for _, c := range checks {
		if !errors.Is(c.err, app.ErrDeskUnsupported) {
			t.Errorf("%s: %v; want ErrDeskUnsupported", c.name, c.err)
			continue
		}
		for _, h := range c.errHas {
			if !strings.Contains(c.err.Error(), h) {
				t.Errorf("%s: %q lacks %q", c.name, c.err, h)
			}
		}
	}
	if after := e.record(g); after != before {
		t.Errorf("the task changed:\n%+v\n%+v", before, after)
	}
	e.noOutbox()

	// An update with no field a local task lacks, and relations with nothing in them, pass.
	if _, err := e.relations().Resolve(e.ctx, g, app.RelationsInput{}); err != nil {
		t.Errorf("empty relations: %v", err)
	}
	if err := e.relations().Apply(e.ctx, g, app.RelationEdit{}, nil); err != nil {
		t.Errorf("empty apply: %v", err)
	}
}

// --- Query: where, the old gid of what was sent, the projects ---

func TestDeskQueryWhere(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	l1 := e.task(desk.NewTask{ProjectGID: p, Name: "担当なし 1"})
	l2 := e.task(desk.NewTask{ProjectGID: p, Name: "担当なし 2"})
	q := e.uc.Query()
	mine := readmodel.TaskFilter{AssigneeGIDs: []string{"me"}}

	gids := func(ts []readmodel.TaskSummary) []string {
		var out []string
		for _, x := range ts {
			out = append(out, x.GID)
		}
		return out
	}
	for _, tc := range []struct {
		name string
		in   app.TaskList
		want []string
	}{
		{"local, the default assignee", app.TaskList{Filter: mine, Where: app.WhereLocal, AssigneeDefaulted: true}, []string{l1, l2}},
		{"asana (the default)", app.TaskList{Filter: mine, AssigneeDefaulted: true}, []string{"a1", "a2", "a3"}},
		{"all, the default assignee", app.TaskList{Filter: mine, Where: app.WhereAll, AssigneeDefaulted: true}, []string{"a1", "a2", "a3", l1, l2}},
		{"all, an assignee asked for", app.TaskList{Filter: mine, Where: app.WhereAll}, []string{"a1", "a2", "a3"}},
		{"a local project reads the desk whatever where says", app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: p}}, []string{l1, l2}},
		{"a tag leaves the desk out", app.TaskList{Filter: readmodel.TaskFilter{Tags: []string{"x"}}, Where: app.WhereLocal}, nil},
		{"search all", app.TaskList{Filter: readmodel.TaskFilter{Query: "担当"}, Where: app.SearchWhere}, []string{"a1", "a2", "a3", l1, l2}},
		{"the limit over both", app.TaskList{Filter: readmodel.TaskFilter{Query: "担当", Limit: 4}, Where: app.WhereAll}, []string{"a1", "a2", "a3", l1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, err := q.ListTasksWhere(e.ctx, tc.in)
			e.must(err)
			if got := strings.Join(gids(ts), ","); got != strings.Join(tc.want, ",") {
				t.Errorf("got %s; want %s", got, strings.Join(tc.want, ","))
			}
			for _, x := range ts {
				if x.Place.IsDesk() != gid.IsDesk(x.GID) {
					t.Errorf("%s: local_only %v", x.GID, x.Place.IsDesk())
				}
			}
		})
	}
	for s, want := range map[string]app.Where{"": app.WhereAsana, "LOCAL": app.WhereLocal, "all": app.WhereAll} {
		if w, err := app.ParseWhere(s, app.ListWhere); err != nil || w != want {
			t.Errorf("ParseWhere(%q) = %q, %v", s, w, err)
		}
	}
	if w, _ := app.ParseWhere("", app.SearchWhere); w != app.WhereAll {
		t.Errorf("the search's default is %q", w)
	}
	if _, err := app.ParseWhere("both", app.ListWhere); err == nil {
		t.Error("ParseWhere(both) passed")
	}

	// The projects: Asana's first, then the local ones.
	ps, err := q.ProjectsWithDesk(e.ctx, false, "")
	e.must(err)
	if n := len(ps); n != 3 || ps[n-1].GID != p || !ps[n-1].Place.IsDesk() || ps[0].Place.IsDesk() || ps[n-1].OpenTasks != 2 {
		t.Errorf("projects %+v", ps)
	}
	for arg, want := range map[[2]string]string{{"手元", "local"}: p, {"手元", "all"}: p, {"新居", "all"}: "p1", {p, "asana"}: p} {
		if g, err := q.ResolveProjectWhere(e.ctx, arg[0], mustWhere(t, arg[1])); err != nil || g != want {
			t.Errorf("ResolveProjectWhere(%q, %s) = %q, %v; want %s", arg[0], arg[1], g, err, want)
		}
	}
	if _, err := q.ResolveProjectWhere(e.ctx, "手元", app.WhereAsana); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("a local name among Asana's: %v", err)
	}

	// A desk gid's detail is read from the desk.
	r, err := q.ReadTask(e.ctx, l1)
	e.must(err)
	if r.Task == nil || !r.Task.Place.IsDesk() || r.Task.Name != "担当なし 1" || r.MovedTo != "" || r.Note != "" {
		t.Errorf("ReadTask(%s) = %+v", l1, r)
	}
}

// Issue #144: with no Asana login (no "me" in the cache), a list of the local-only tasks
// (or of GitHub's items) does not need me: the default assignee filters only Asana's
// tasks. A list that reads Asana still asks for me, and an assignee asked for is still
// resolved.
func TestBuildFilterWhereWithoutMe(t *testing.T) {
	e := newDeskEnv(t)
	l1 := e.task(desk.NewTask{ProjectGID: e.project("手元"), Name: "手元のタスク"})
	e.must(e.st.SetMeGID(e.ctx, "")) // not logged in to Asana
	q := e.uc.Query()
	open := false
	spec := readmodel.FilterSpec{DefaultAssignee: "me", DefaultCompleted: &open}

	for _, w := range []app.Where{app.WhereLocal, app.WhereGitHub} {
		tl, err := q.BuildFilterWhere(e.ctx, spec, w, e.now)
		if err != nil {
			t.Fatalf("where %s without me: %v", w, err)
		}
		if !tl.AssigneeDefaulted || len(tl.Filter.AssigneeGIDs) != 0 {
			t.Errorf("where %s: %+v", w, tl)
		}
		if w != app.WhereLocal {
			continue
		}
		ts, err := q.ListTasksWhere(e.ctx, tl)
		e.must(err)
		if len(ts) != 1 || ts[0].GID != l1 {
			t.Errorf("local list without me = %+v; want %s", ts, l1)
		}
	}
	// Asana's tasks are still mine by default, so me is still needed.
	for _, w := range []app.Where{app.WhereAsana, app.WhereAll, {}} {
		if _, err := q.BuildFilterWhere(e.ctx, spec, w, e.now); err == nil {
			t.Errorf("where %q without me passed", w)
		}
	}
	// An assignee asked for is still resolved where Asana (or GitHub) is read; a local
	// list's me is the local-only tasks' own (Issue #296), which needs no me.
	asked := spec
	asked.Assignees = []string{"me"}
	if _, err := q.BuildFilterWhere(e.ctx, asked, app.WhereAll, e.now); err == nil {
		t.Error("an assignee of me asked for without me passed")
	}
	if _, err := q.BuildFilterWhere(e.ctx, asked, app.WhereLocal, e.now); err != nil {
		t.Errorf("a local list of me without me: %v", err)
	}
	// The values' shape is checked before the project's name is looked for (#240).
	bad := readmodel.FilterSpec{Project: "存在しないプロジェクト", TagMatch: "both"}
	_, err := q.BuildFilterWhere(e.ctx, bad, app.WhereLocal, e.now)
	if fe := (*readmodel.FilterError)(nil); !errors.As(err, &fe) || fe.Field != "tag_match" {
		t.Errorf("shape after the project: %v", err)
	}
}

// 上げた後の古い gid: reads give the Asana task it became (with a note and the memo task),
// writes are refused naming it; being sent refuses writes too.
func TestDeskSentGID(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	sent := e.task(desk.NewTask{ProjectGID: p, Name: "上げた"})
	memo := e.task(desk.NewTask{ProjectGID: p, Name: "「上げた」のメモ"})
	sending := e.task(desk.NewTask{ProjectGID: p, Name: "上げている"})
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "1209", Name: "上げた", Workspace: &asana.Ref{GID: "w1"}}}))
	e.sql("UPDATE desk_tasks SET notes_md = '' WHERE gid = ?", sent)
	e.setSent(sent, sentLink{state: "done", dst: "1209"})
	e.sql("UPDATE desk_tasks SET memo_for = ? WHERE gid = ?", sent, memo)
	e.setSent(sending, sentLink{state: "sending", dst: "local:5c"})

	r, err := e.uc.Query().ReadTask(e.ctx, sent)
	e.must(err)
	if r.MovedTo != "1209" || r.Task == nil || r.Task.GID != "1209" || r.MemoTask != memo ||
		!strings.Contains(r.Note, sent+" was sent to Asana as 1209") {
		t.Errorf("ReadTask(sent) = %+v", r)
	}
	e.sql("DELETE FROM tasks WHERE gid = '1209'") // not in the cache: where it went only
	if r, err := e.uc.Query().ReadTask(e.ctx, sent); err != nil || r.Task != nil || r.MovedTo != "1209" {
		t.Errorf("ReadTask(sent, not cached) = %+v, %v", r, err)
	}
	if r, err := e.uc.Query().ReadTask(e.ctx, sending); err != nil || r.Task == nil || !strings.Contains(r.Note, "being sent") {
		t.Errorf("ReadTask(sending) = %+v, %v", r, err)
	}

	writes := map[string]func(g string) error{
		"update": func(g string) error {
			_, _, err := e.tasks().Update(e.ctx, g, app.UpdateTaskInput{Completed: ptr(true)})
			return err
		},
		"comment": func(g string) error { _, err := e.comments().Add(e.ctx, g, "あとで"); return err },
		"move":    func(g string) error { return errOf(e.sections().MoveAt(e.ctx, g, p, "", model.Position{})) },
		"parent":  func(g string) error { return errOf(e.taskOps().SetParent(e.ctx, g, memo, model.Position{})) },
	}
	for name, w := range writes {
		err := w(sent)
		if !errors.Is(err, readmodel.ErrDeskSent) || !strings.Contains(err.Error(), "was sent to Asana as 1209") || !strings.Contains(err.Error(), "Use 1209") {
			t.Errorf("%s on the sent gid: %v", name, err)
		}
		err = w(sending)
		if !errors.Is(err, readmodel.ErrDeskSent) || !strings.Contains(err.Error(), "wait for sync, or use local:5c") {
			t.Errorf("%s on the gid being sent: %v", name, err)
		}
	}
	e.noOutbox()
	d, err := e.st.DeskTask(e.ctx, sent)
	e.must(err)
	if len(d.Stories) != 0 {
		t.Errorf("a comment was added to the sent task: %+v", d.Stories)
	}
}

// --- 削除の書き残しと戻す ---

func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestDeskDeleteKeepsAndRestores(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("調べもの")
	parent := e.task(desk.NewTask{ProjectGID: p, Name: "調査メモ", NotesMD: "## 結果\n\n[リンク](https://example.com)"})
	sub := e.task(desk.NewTask{ParentGID: parent, Name: "サブ"})
	sub2 := e.task(desk.NewTask{ParentGID: sub, Name: "孫"})
	c, err := gidOf(e.comments().Add(e.ctx, sub, "コメント"))
	e.must(err)
	keep := e.record(parent)

	del, err := e.desk().DeleteTask(e.ctx, parent)
	e.must(err)
	if want := filepath.Join(e.backup, app.DeskDeletedFile); del.BackupPath != want {
		t.Errorf("kept in %q; want %q", del.BackupPath, want)
	}
	if fi, err := os.Stat(del.BackupPath); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the backup: %v %v", fi, err)
	}
	lines := readLines(t, del.BackupPath)
	if len(lines) != 1 || lines[0]["gid"] != parent || lines[0]["kind"] != "task" || lines[0]["by"] != deskBy {
		t.Fatalf("the backup's lines: %v", lines)
	}
	for _, g := range []string{parent, sub, sub2} {
		if _, err := e.st.DeskTaskRecord(e.ctx, g); !errors.Is(err, readmodel.ErrNotFound) {
			t.Errorf("%s is still there", g)
		}
	}

	// Restored from the activity row of the delete, with the same gids and the notes as they were.
	acts, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)
	res, err := e.desk().RestoreActivity(e.ctx, acts[0])
	e.must(err)
	if len(res.Tasks) != 3 || len(res.Comments) != 1 || len(res.Moved) != 0 {
		t.Errorf("restored %+v", res)
	}
	r := e.record(parent)
	if r.NotesMD != keep.NotesMD || r.ProjectGID != p || r.SectionGID != keep.SectionGID || e.record(sub2).ParentGID != sub {
		t.Errorf("restored %+v", r)
	}
	d, err := e.st.DeskTask(e.ctx, sub)
	e.must(err)
	if len(d.Stories) != 1 || d.Stories[0].GID != c {
		t.Errorf("the comment: %+v", d.Stories)
	}
	if _, err := e.desk().Restore(e.ctx, parent); !errors.Is(err, store.ErrDeskExists) {
		t.Errorf("a second restore: %v", err)
	}
	if acts, _ := e.st.DeskActivity(e.ctx, 0, 1); acts[0].Action != string(desk.ActionRestore) {
		t.Errorf("the activity: %+v", acts[0])
	}

	// A comment deleted, restored by its activity row.
	e.must(e.comments().Delete(e.ctx, c))
	acts, _ = e.st.DeskActivity(e.ctx, 0, 1)
	if _, err := e.desk().RestoreActivity(e.ctx, acts[0]); err != nil {
		t.Errorf("restoring the comment: %v", err)
	}

	// The project deleted, then the task deleted before it restored alone: its project is
	// gone, so it goes to 作業メモ.
	_, err = e.desk().DeleteTask(e.ctx, sub)
	e.must(err)
	_, err = e.desk().DeleteProject(e.ctx, p)
	e.must(err)
	res, err = e.desk().Restore(e.ctx, sub)
	e.must(err)
	memo := e.record(sub).ProjectGID
	if mustProject(t, e, memo).Name != desk.DefaultProjectName(i18n.Ja) || e.record(sub).ParentGID != "" || len(res.Moved) != 1 {
		t.Errorf("restored without its project: %+v (%+v)", e.record(sub), res)
	}
	if e.record(sub2).ParentGID != sub || e.record(sub2).ProjectGID != memo {
		t.Errorf("its subtask: %+v", e.record(sub2))
	}
	// And the project back, with its task.
	if _, err := e.desk().Restore(e.ctx, p); err != nil {
		t.Fatal(err)
	}
	if e.record(parent).ProjectGID != p || len(mustProject(t, e, p).Sections) != 1 {
		t.Errorf("the project's task: %+v", e.record(parent))
	}
	recs, err := e.desk().Deleted(e.ctx)
	e.must(err)
	if len(recs) != 4 || recs[0].Kind != "project" || recs[0].Name() != "調べもの" {
		t.Errorf("records %+v", recs)
	}
	e.noOutbox()
}

// 書けなければ消さない: a backup that cannot be written leaves everything in place.
func TestDeskDeleteNotKeptNotDeleted(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "消さない"})
	blocked := filepath.Join(t.TempDir(), "file")
	e.must(os.WriteFile(blocked, []byte("x"), 0o600))
	bad := e.uc.WithDesk(deskBy, blocked) // a file where the folder should be

	if _, _, err := bad.TaskOps(e.clock).Delete(e.ctx, g); err == nil || !strings.Contains(err.Error(), "消していません") {
		t.Errorf("delete without a backup: %v", err)
	}
	if _, err := bad.Desk(e.clock).DeleteProject(e.ctx, p); err == nil {
		t.Error("the project was deleted without a backup")
	}
	e.record(g)
	mustProject(t, e, p)
	if _, err := e.uc.WithDesk(deskBy, "").Desk(e.clock).DeleteTask(e.ctx, g); err == nil {
		t.Error("deleted with no backup folder set")
	}
	e.record(g)

	// No one said who writes: nothing is written.
	if _, err := wire.UseCases(e.st).Tasks(e.clock, nil).Create(e.ctx, app.CreateTaskInput{Name: "x", LocalOnly: true}); err == nil {
		t.Error("a local-only task written without who writes it")
	}
}

// 同時の編集: a change saved over another process's keeps what it overwrote; a change
// that cannot be saved keeps what was given. Both in desk-overwritten.jsonl.
func TestDeskConcurrentEdit(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ", NotesMD: "利用者が読んだ説明"})
	read := e.record(g).ChangedAt

	ai := wire.UseCases(e.st).WithDesk("mcp:other", e.backup)
	_, _, err := ai.Tasks(e.clock, nil).Update(e.ctx, g, app.UpdateTaskInput{Notes: ptr("AI の説明")})
	e.must(err)

	saved, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("利用者の説明"), ReadChangedAt: read})
	e.must(err)
	if !saved.Overwritten || saved.BackupPath != filepath.Join(e.backup, app.DeskOverwrittenFile) {
		t.Fatalf("saved %+v", saved)
	}
	if r := e.record(g); r.NotesMD != "利用者の説明" {
		t.Errorf("notes %q", r.NotesMD)
	}
	lines := readLines(t, saved.BackupPath)
	if task, _ := lines[0]["task"].(map[string]any); lines[0]["kind"] != "overwritten" || task["notes_md"] != "AI の説明" || task["changed_by"] != "mcp:other" {
		t.Errorf("kept %v", lines[0])
	}
	if fi, _ := os.Stat(saved.BackupPath); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}

	// Up to date: nothing kept. Through Tasks.UpdateHere as the TUI calls it.
	cur := e.record(g).ChangedAt
	e.must(e.tasks().UpdateHere(e.ctx, g, app.TaskUpdate{Name: ptr("メモ 2"), ReadChangedAt: cur}))
	if n := len(readLines(t, saved.BackupPath)); n != 1 {
		t.Errorf("%d lines after an update read fresh", n)
	}

	// Deleted while being edited: not saved, what was given is kept, with where.
	_, err = ai.Desk(e.clock).DeleteTask(e.ctx, g)
	e.must(err)
	_, err = e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("書きかけの説明"), ReadChangedAt: cur})
	var ns *app.DeskNotSavedError
	if !errors.As(err, &ns) || ns.Path != saved.BackupPath || !strings.Contains(err.Error(), saved.BackupPath) || !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("update of a deleted task: %v", err)
	}
	lines = readLines(t, saved.BackupPath)
	last := lines[len(lines)-1]
	if given, _ := last["given"].(map[string]any); last["kind"] != "not_saved" || given["notes_md"] != "書きかけの説明" || last["gid"] != g {
		t.Errorf("kept %v", last)
	}
	// A comment to it is kept too.
	if _, err := e.comments().Add(e.ctx, g, "書きかけのコメント"); !errors.As(err, &ns) {
		t.Errorf("a comment to a deleted task: %v", err)
	}
	// A bad date is not kept: nothing was lost, the input is to be fixed.
	g2 := e.task(desk.NewTask{ProjectGID: p, Name: "日付"})
	n := len(readLines(t, saved.BackupPath))
	if _, err := e.desk().UpdateTask(e.ctx, g2, desk.TaskChanges{DueOn: ptr("12/24")}); err == nil || errors.As(err, &ns) {
		t.Errorf("a bad date: %v", err)
	}
	if len(readLines(t, saved.BackupPath)) != n {
		t.Error("a bad date was kept")
	}
	e.noOutbox()
}

// racingStore is the store with another process writing task g just before each update
// of it (after the caller's read), and backups that fail with failKeep.
type racingStore struct {
	*store.Store
	other    func()
	failKeep bool
}

func (s *racingStore) DeskUpdateTask(ctx context.Context, g string, c desk.TaskChanges, by string, now time.Time,
	keep func(readmodel.DeskTaskRow) error) (*readmodel.DeskTaskRow, error) {
	if s.other != nil {
		s.other()
	}
	return s.Store.DeskUpdateTask(ctx, g, c, by, now, keep)
}

func (s *racingStore) DeskAppendBackup(dir, name string, line []byte) (string, error) {
	if s.failKeep {
		return "", errors.New("disk full")
	}
	return s.Store.DeskAppendBackup(dir, name, line)
}

// 同時の編集, written between the read and the write: what it overwrote is kept in the
// same transaction as the save; when it cannot be kept, nothing is saved (the other
// process's text is not lost).
func TestDeskConcurrentEditRace(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ", NotesMD: "読んだ説明"})
	read := e.record(g).ChangedAt
	n := 0
	rs := &racingStore{Store: e.st, failKeep: true}
	rs.other = func() {
		n++
		_, err := e.st.DeskUpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr(fmt.Sprint("AI の説明 ", n))}, "mcp:other", e.clock(), nil)
		e.must(err)
	}
	d := &app.Desk{Store: rs, Clock: e.clock, By: desk.ByTUI, BackupDir: e.backup}
	if _, err := d.UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("利用者の説明"), ReadChangedAt: read}); err == nil {
		t.Fatal("saved though what it overwrote could not be kept")
	}
	if r := e.record(g); r.NotesMD != "AI の説明 1" {
		t.Fatalf("notes %q: the other process's text is lost", r.NotesMD)
	}
	rs.failKeep = false
	saved, err := d.UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("利用者の説明"), ReadChangedAt: read})
	e.must(err)
	if r := e.record(g); r.NotesMD != "利用者の説明" || !saved.Overwritten {
		t.Fatalf("notes %q, %+v", r.NotesMD, saved)
	}
	lines := readLines(t, saved.BackupPath)
	if len(lines) != 1 {
		t.Fatalf("%d lines kept", len(lines))
	}
	if task, _ := lines[0]["task"].(map[string]any); task["notes_md"] != "AI の説明 2" {
		t.Fatalf("kept %v", lines[0])
	}
}

// local export: every project with its sections, tasks and comments; no marks of what was sent.
func TestDeskExport(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "残す"})
	sub := e.task(desk.NewTask{ParentGID: a, Name: "サブ"})
	sent := e.task(desk.NewTask{ProjectGID: p, Name: "上げた"})
	_, err := e.comments().Add(e.ctx, a, "コメント")
	e.must(err)
	e.setSent(sent, sentLink{state: "done", dst: "1209"})
	gone := e.project("上げたプロジェクト")
	e.setSent(gone, sentLink{state: "done", dst: "999"})

	x, err := e.desk().Export(e.ctx)
	e.must(err)
	if len(x.Projects) != 1 || x.Projects[0].Project.GID != p {
		t.Fatalf("projects %+v", x.Projects)
	}
	xp := x.Projects[0]
	var got []string
	for _, tk := range xp.Tasks {
		got = append(got, tk.GID)
	}
	if strings.Join(got, ",") != a+","+sub || len(xp.Comments) != 1 || len(xp.Sections) != 1 || x.ExportedAt == "" {
		t.Errorf("export %+v", xp)
	}
	if _, err := json.Marshal(x); err != nil {
		t.Error(err)
	}
}

// A desk gid in a field of an Asana write (a follower, the assignee, a section or a tag of
// a new task) is refused by the application, as an operation across the two sides, before
// the store's outbox check (its second guard) has to.
func TestDeskGIDsInAsanaWritesStopInTheApplication(t *testing.T) {
	e := newDeskEnv(t)
	dp := e.project("手元")
	dt := e.task(desk.NewTask{ProjectGID: dp, Name: "メモ"})
	ds, err := e.desk().CreateSection(e.ctx, dp, "節", model.Position{})
	e.must(err)
	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, app.ErrDeskUnsupported) || errors.Is(err, store.ErrNotAsanaInOutbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
	check("follower", e.relations().SetFollower(e.ctx, "t1", dt, true))
	_, err = e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Parent: "t1", Assignee: &dt})
	check("assignee under an Asana parent", err)
	_, err = e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Assignee: &dt})
	check("assignee in an Asana project", err)
	_, err = e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Section: ds})
	check("a local section of an Asana project", err)
	_, err = e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Tags: []task.TagRef{{GID: dt}}})
	check("tag", err)
	e.noOutbox()
	// and an Asana task is still made as before
	g, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "ふつう", Project: "p1"})
	if err != nil || g == "" {
		t.Fatalf("CreateHere = %q, %v", g, err)
	}
}

// mustWhere is the Where an entry point reads from s.
func mustWhere(t *testing.T, s string) app.Where {
	t.Helper()
	w, err := app.ParseWhere(s, app.Where{})
	if err != nil {
		t.Fatal(err)
	}
	return w
}
