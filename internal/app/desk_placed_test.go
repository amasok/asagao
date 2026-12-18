package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 2: local-only tasks placed in an Asana project ("新居" p1, sections s1 家具 and
// s2 手続き, with Asana task t1 in s1): made, moved and listed through the use cases, and
// never in the outbox.
func TestDeskPlacedThroughUseCases(t *testing.T) {
	e := newDeskEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "計測の手順を決める", LocalOnly: true, Project: "新居"})
	e.must(err)
	if r.Placed == nil || !r.Placed.InAsana || r.Placed.ProjectName != "新居" || r.Placed.SectionName != "家具" {
		t.Fatalf("placed: %+v", r.Placed)
	}
	if s := r.Placed.Said(i18n.Ja); s != "Asana のプロジェクト「新居」の「家具」にローカルのタスクとして置きました（Asana には送りません）" {
		t.Errorf("said %q", s)
	}
	if n := r.Placed.Note(i18n.En); !strings.Contains(n, `placed in Asana project "新居" as a local-only task`) {
		t.Errorf("note %q", n)
	}
	g := r.GID()
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "下書き", Parent: g})
	e.must(err)
	_, err = e.comments().Add(e.ctx, g, "メモ")
	e.must(err)
	exp, err := e.desk().Export(e.ctx)
	e.must(err)
	if len(exp.Placed) != 1 || exp.Placed[0].Kind != "project" || exp.Placed[0].GID != "p1" || exp.Placed[0].Name != "新居" ||
		len(exp.Placed[0].Tasks) != 2 || exp.Placed[0].Tasks[0].GID != g || len(exp.Placed[0].Comments) != 1 {
		t.Errorf("export: %+v", exp.Placed)
	}

	// Listed with the Asana tasks of the project, after them; only the Asana ones by default.
	all, err := e.uc.Query().ListTasksWhere(e.ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: "p1", SectionGID: "s1"}, Where: app.WhereAll})
	e.must(err)
	if len(all) != 2 || all[0].GID != "t1" || all[1].GID != g || all[1].Place.String() != "desk" {
		t.Fatalf("where all: %+v", all)
	}
	asana, err := e.uc.Query().ListTasksWhere(e.ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: "p1", SectionGID: "s1"}, Where: app.ListWhere})
	e.must(err)
	if len(asana) != 1 || asana[0].GID != "t1" {
		t.Errorf("the default: %+v", asana)
	}

	// where local with the Asana project (and section) by name: its local-only tasks only.
	tl, err := e.uc.Query().BuildFilterWhere(e.ctx, readmodel.FilterSpec{Project: "新居", Section: "家具"}, app.WhereLocal, e.now)
	e.must(err)
	local, err := e.uc.Query().ListTasksWhere(e.ctx, tl)
	e.must(err)
	if len(local) != 1 || local[0].GID != g {
		t.Errorf("where local in 新居 / 家具: %+v", local)
	}
	if _, err := e.uc.Query().BuildFilterWhere(e.ctx, readmodel.FilterSpec{Project: "新"}, app.WhereLocal, e.now); err == nil {
		t.Error("where local with a part of an Asana project's name: no error")
	}

	// Moved to another Asana section (by its gid, or the project's name and the section's),
	// to a local project and back: still local-only.
	e.must(e.sections().MoveHere(e.ctx, g, "", "s2"))
	if rec := e.record(g); rec.ProjectGID != "p1" || rec.SectionGID != "s2" {
		t.Errorf("moved to s2: %+v", rec)
	}
	blog, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: "ブログ"})
	e.must(err)
	_, err = e.sections().MoveAt(e.ctx, g, blog, "", model.Position{})
	e.must(err)
	_, err = e.sections().MoveAt(e.ctx, g, "新居", "家具", model.Position{})
	e.must(err)
	if rec := e.record(g); rec.ProjectGID != "p1" || rec.SectionGID != "s1" {
		t.Errorf("moved back: %+v", rec)
	}
	e.noOutbox()

	// A local project's name wins over the same Asana name, and says so.
	_, err = e.desk().CreateProject(e.ctx, desk.NewProject{Name: "新居"})
	e.must(err)
	r, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", LocalOnly: true, Project: "新居"})
	e.must(err)
	if r.Placed == nil || r.Placed.InAsana || !r.Placed.AlsoInAsana || !strings.Contains(r.Placed.Said(i18n.Ja), "同じ名前の Asana のプロジェクトもあります") {
		t.Errorf("both: %+v", r.Placed)
	}
	// The Asana one by its gid.
	r, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "y", LocalOnly: true, Project: "p1"})
	e.must(err)
	if r.Placed == nil || !r.Placed.InAsana {
		t.Errorf("by gid: %+v", r.Placed)
	}
	e.noOutbox()
}

// 段 2b: the TUI's a / S switched to the desk with tab (CreateHereInput.Local), and a
// section made offline refused in words when a local-only task is moved there.
func TestDeskPlacedHere(t *testing.T) {
	e := newDeskEnv(t)
	g, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "計測", Project: "p1", Section: "s2", Due: "2026-12-01", Local: true})
	e.must(err)
	if rec := e.record(g); rec.ProjectGID != "p1" || rec.SectionGID != "s2" || rec.DueOn != "2026-12-01" {
		t.Errorf("in s2: %+v", rec)
	}
	sub, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "採寸", Parent: "t1", Local: true})
	e.must(err)
	if rec := e.record(sub); rec.ParentGID != "t1" || rec.ProjectGID != "" {
		t.Errorf("under t1: %+v", rec)
	}
	person := "u2" // a local-only task's assignee is me, agent or none (Issue #296)
	if _, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Local: true, Assignee: &person}); err == nil {
		t.Error("a person as a local-only task's assignee: no error")
	}
	agent := "agent"
	if g, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Local: true, Assignee: &agent}); err != nil {
		t.Errorf("agent as a local-only task's assignee: %v", err)
	} else if rec := e.record(g); rec.Assignee != "agent" {
		t.Errorf("agent: %+v", rec)
	}
	if _, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "x", Project: "p1", Local: true, Subtype: "approval"}); err == nil {
		t.Error("an approval on a local-only task: no error") // a task or a milestone only (Issue #293)
	}
	e.noOutbox()

	// A section made offline: refused, saying it is not in Asana yet.
	r, err := e.sections().Create(e.ctx, "p1", "まだ送っていない", app.SectionPlace{})
	e.must(err)
	offline := r.GID()
	for _, move := range []func() error{
		func() error { return e.sections().MoveHere(e.ctx, g, "p1", offline) },
		func() error {
			_, err := e.sections().MoveAt(e.ctx, g, "p1", "まだ送っていない", model.Position{})
			return err
		},
	} {
		if err := move(); err == nil || !strings.Contains(err.Error(), "not in Asana yet") {
			t.Errorf("into a section made offline: %v", err)
		}
	}
	if rec := e.record(g); rec.SectionGID != "s2" {
		t.Errorf("moved: %+v", rec)
	}
	// Nor made there (nor under an Asana task not sent yet), in words.
	unsent, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "未送信", Project: "p1", Section: "s1"})
	e.must(err)
	for _, in := range []app.CreateHereInput{{Name: "x", Project: "p1", Section: offline, Local: true}, {Name: "x", Parent: unsent, Local: true}} {
		_, err := e.tasks().CreateHere(e.ctx, in)
		var u *app.DeskUnsupportedError
		if !errors.As(err, &u) || !strings.Contains(u.TUIText(i18n.Ja), "まだ Asana に送っていない") {
			t.Errorf("%+v: %v", in, err)
		}
	}
}
