package app_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// #115: local-only writes are allowed without asking, so names, notes and comments have a
// limit; text over it is refused before anything is written, the store and the backup
// files alike (a write to a task that is gone keeps what was given in a backup file).
func TestDeskTextLimits(t *testing.T) {
	e := newDeskEnv(t)
	long := strings.Repeat("あ", desk.MaxTextLen+1)
	longName := strings.Repeat("名", desk.MaxNameLen+1)
	p := e.project("メモ")
	before := e.deskCounts()

	if _, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: longName}); err == nil {
		t.Error("project with a long name was created")
	}
	if _, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: "p", NotesMD: long}); err == nil {
		t.Error("project with long notes was created")
	}
	if err := e.desk().UpdateProject(e.ctx, p, desk.ProjectChanges{Name: ptr("p"), NotesMD: ptr(long)}); err == nil {
		t.Error("project notes over the limit were saved")
	}
	if _, err := e.desk().CreateSection(e.ctx, p, longName, model.Position{}); err == nil {
		t.Error("section with a long name was created")
	}
	if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: longName}); err == nil {
		t.Error("task with a long name was created")
	}
	if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: "a", NotesMD: long}); err == nil {
		t.Error("task with long notes was created")
	}
	if after := e.deskCounts(); after != before {
		t.Errorf("rows %v -> %v: something was written", before, after)
	}

	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ"})
	if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr(long)}); err == nil {
		t.Error("task notes over the limit were saved")
	}
	if _, err := e.comments().Add(e.ctx, g, long); err == nil {
		t.Error("a comment over the limit was added")
	}
	c, err := gidOf(e.comments().Add(e.ctx, g, "短いコメント"))
	e.must(err)
	if _, err := e.comments().Edit(e.ctx, c, long); err == nil {
		t.Error("a comment was edited over the limit")
	}
	if r := e.record(g); r.NotesMD != "" {
		t.Errorf("notes %d bytes, want none", len(r.NotesMD))
	}

	// Gone: a write to it is kept in desk-overwritten.jsonl, but not when it is too long.
	_, err = e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	overwritten := filepath.Join(e.backup, app.DeskOverwrittenFile)
	size := func() int64 {
		fi, err := os.Stat(overwritten)
		if err != nil {
			return 0
		}
		return fi.Size()
	}
	was := size()
	var ns *app.DeskNotSavedError
	if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr(long)}); err == nil || errors.As(err, &ns) {
		t.Errorf("long notes to a deleted task: %v, want refused for the length", err)
	}
	if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{Name: ptr(longName)}); err == nil || errors.As(err, &ns) {
		t.Errorf("long name to a deleted task: %v, want refused for the length", err)
	}
	if _, err := e.comments().Add(e.ctx, g, long); err == nil || errors.As(err, &ns) {
		t.Errorf("long comment to a deleted task: %v, want refused for the length", err)
	}
	if _, err := e.comments().Edit(e.ctx, c, long); err == nil || errors.As(err, &ns) {
		t.Errorf("long edit of a deleted comment: %v, want refused for the length", err)
	}
	if now := size(); now != was {
		t.Errorf("%s grew from %d to %d bytes", app.DeskOverwrittenFile, was, now)
	}
}

// deskCounts is the number of rows in each desk table.
func (e *deskEnv) deskCounts() [4]int {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	var out [4]int
	for i, table := range []string{"desk_projects", "desk_sections", "desk_tasks", "desk_comments"} {
		e.must(db.QueryRowContext(e.ctx, "SELECT count(*) FROM "+table).Scan(&out[i]))
	}
	return out
}
