package app_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #213: branches of desk_route.go no test went through: a refused move or edit of a
// local-only task must leave it as it was, and queue nothing for Asana.

func TestDeskMoveAtRefusals213(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ"})
	parent := e.task(desk.NewTask{ProjectGID: p, Name: "親"})
	child, err := e.tasks().CreateHere(e.ctx, app.CreateHereInput{Name: "子", Parent: parent})
	e.must(err)
	before := e.record(g)

	for _, c := range []struct {
		name string
		err  error
		has  string
	}{
		{"no target", errOf(e.sections().MoveAt(e.ctx, g, "", "", model.Position{})), ""},
		{"next to an Asana task", errOf(e.sections().MoveAt(e.ctx, g, "", "", model.Position{Before: "t1"})), "use send_to_asana"},
		{"after an Asana task", errOf(e.sections().MoveAt(e.ctx, g, "", "", model.Position{After: "t1"})), "use send_to_asana"},
		{"next to a subtask", errOf(e.sections().MoveAt(e.ctx, g, "", "", model.Position{Before: child})), "is a subtask"},
	} {
		if c.err == nil {
			t.Errorf("%s: moved; want refused", c.name)
			continue
		}
		if msg := i18n.Message(i18n.En, c.err); c.has != "" && !strings.Contains(msg, c.has) && !strings.Contains(c.err.Error(), c.has) {
			t.Errorf("%s: %q; want it to say %q", c.name, msg, c.has)
		}
	}
	if after := e.record(g); after.SectionGID != before.SectionGID || after.ProjectGID != before.ProjectGID ||
		after.ParentGID != "" || after.Position != before.Position {
		t.Errorf("after the refused moves: %+v; want as before %+v", after, before)
	}
	if r := e.record(child); r.ParentGID != parent {
		t.Errorf("the subtask anchor lost its parent: %+v", r)
	}
	e.noOutbox()

	// Next to a task of its own project: placed in that task's section, before it.
	other := e.task(desk.NewTask{ProjectGID: p, Name: "別"})
	e.must(e.sections().MoveAt(e.ctx, g, "", "", model.Position{Before: other}))
	if r, o := e.record(g), e.record(other); r.SectionGID != o.SectionGID || r.Position >= o.Position {
		t.Errorf("MoveAt before %s: %+v (other %+v)", other, r, o)
	}
	e.noOutbox()
}

func TestDeskDatesRefused213(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ", DueOn: "2026-12-20"})
	before := e.record(g)

	var fe *app.FieldError
	_, _, err := e.tasks().Update(e.ctx, g, app.UpdateTaskInput{Name: ptr("変えた"), Start: ptr("not a date")})
	if !errors.As(err, &fe) || fe.Field != "start_on" {
		t.Errorf("bad start: %v; want a start_on FieldError", err)
	}
	_, _, err = e.tasks().Update(e.ctx, g, app.UpdateTaskInput{Name: ptr("変えた"), Due: ptr("not a date")})
	if !errors.As(err, &fe) || fe.Field != "due" {
		t.Errorf("bad due: %v; want a due FieldError", err)
	}
	if after := e.record(g); after.Name != before.Name || after.DueOn != before.DueOn || after.StartOn != before.StartOn {
		t.Errorf("after the refused edits: %+v; want as before %+v", after, before)
	}

	// Created with the start after the due date: refused, nothing made.
	n := e.deskTasks213()
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "逆", Project: p, Due: "2026-12-01", Start: "2026-12-05"})
	if !errors.As(err, &fe) || fe.Field != "start_on" {
		t.Errorf("start after due: %v; want a start_on FieldError", err)
	}
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "日付なし", Project: p, Due: "not a date"})
	if !errors.As(err, &fe) || fe.Field != "due" {
		t.Errorf("bad due on create: %v; want a due FieldError", err)
	}
	if got := e.deskTasks213(); got != n {
		t.Errorf("%d local tasks; want %d (nothing created)", got, n)
	}
	e.noOutbox()
}

// deskTasks213 counts the local-only tasks in the store's file.
func (e *deskEnv) deskTasks213() int {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	var n int
	e.must(db.QueryRowContext(e.ctx, "SELECT count(*) FROM desk_tasks").Scan(&n))
	return n
}
