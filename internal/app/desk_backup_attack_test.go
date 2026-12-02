package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

func newDeskWriter(e *deskEnv, by string) *app.Desk {
	return wire.UseCases(e.st).WithDesk(by, e.backup).Desk(e.clock)
}

// fillBackup writes n filler lines to the backup file name (as many deletes would have).
func fillBackup(e *deskEnv, name string, n int) {
	e.t.Helper()
	e.must(os.MkdirAll(e.backup, 0o700))
	path := filepath.Join(e.backup, name)
	old, _ := os.ReadFile(path)
	filler := `{"at":"2026-01-01T00:00:00Z","by":"tui","kind":"task","gid":"filler","rows":{}}` + "\n"
	e.must(os.WriteFile(path, append(old, strings.Repeat(filler, n)...), 0o600))
}

// A deleted comment is put back from the older file after a turn over, by its activity row
// (matched by the time of the row).
func TestDeskBackupAttackRestoreCommentAfterTurnOver(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("調べもの")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "T"})
	c, err := gidOf(e.comments().Add(e.ctx, g, "消すコメント"))
	e.must(err)
	_, err = e.desk().DeleteComment(e.ctx, c)
	e.must(err)
	act, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)
	fillBackup(e, app.DeskDeletedFile, desk.ActivityKept-1) // full now
	other := e.task(desk.NewTask{ProjectGID: p, Name: "O"})
	_, err = e.desk().DeleteTask(e.ctx, other) // turns it over
	e.must(err)
	older := filepath.Join(e.backup, store.DeskBackupOlder(app.DeskDeletedFile))
	if got := readLines(t, older); len(got) != desk.ActivityKept {
		t.Fatalf("older has %d lines", len(got))
	}
	if _, err := e.desk().RestoreActivity(e.ctx, act[0]); err != nil {
		t.Fatalf("restoring the comment: %v", err)
	}
	cs, err := e.st.DeskTaskRecord(e.ctx, g)
	e.must(err)
	_ = cs
}

// Deleted twice across a turn over: Restore by gid puts back the newest record (in the
// new file), not the one in the older file.
func TestDeskBackupAttackRestoreNewestAcrossFiles(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("調べもの")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "古い名前"})
	_, err := e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	fillBackup(e, app.DeskDeletedFile, desk.ActivityKept-1)
	_, err = e.desk().Restore(e.ctx, g) // same gid back
	e.must(err)
	e.must(e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{Name: ptr("新しい名前")}))
	_, err = e.desk().DeleteTask(e.ctx, g) // turns over
	e.must(err)
	older := filepath.Join(e.backup, store.DeskBackupOlder(app.DeskDeletedFile))
	if _, err := os.Stat(older); err != nil {
		t.Fatalf("no older file: %v", err)
	}
	_, err = e.desk().Restore(e.ctx, g)
	e.must(err)
	if r := e.record(g); r.Name != "新しい名前" {
		t.Errorf("restored %q", r.Name)
	}
}

// desk-overwritten.jsonl turns over too, on the overwrite path (UpdateTask) and the
// not-saved path, and what is kept for the write at hand is in the new file.
func TestDeskBackupAttackOverwrittenTurnsOver(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "メモ", NotesMD: "元"})
	read := e.record(g).ChangedAt
	other := newDeskWriter(e, "mcp:other")
	e.must(other.UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("AI の説明")}))
	fillBackup(e, app.DeskOverwrittenFile, desk.ActivityKept)

	saved, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("利用者の説明"), ReadChangedAt: read})
	e.must(err)
	file := filepath.Join(e.backup, app.DeskOverwrittenFile)
	if !saved.Overwritten || saved.BackupPath != file {
		t.Fatalf("saved %+v", saved)
	}
	if got := readLines(t, file); len(got) != 1 || got[0]["kind"] != "overwritten" {
		t.Fatalf("the file: %v", got)
	}
	if got := readLines(t, filepath.Join(e.backup, store.DeskBackupOlder(app.DeskOverwrittenFile))); len(got) != desk.ActivityKept {
		t.Errorf("older has %d lines", len(got))
	}
	// The not-saved path appends to the same new file.
	_, err = e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	_, err = e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("書きかけ")})
	var ns *app.DeskNotSavedError
	if err == nil || !errors.As(err, &ns) || ns.Path != file {
		t.Fatalf("not saved: %v", err)
	}
	if got := readLines(t, file); len(got) != 2 || got[1]["kind"] != "not_saved" {
		t.Errorf("the file: %v", got)
	}
}

// When the backup cannot be written (the older file's place is a directory, so the turn
// over fails), the delete and the overwrite do not happen: nothing is lost.
func TestDeskBackupAttackNothingDeletedWhenTurnOverFails(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	g := e.task(desk.NewTask{ProjectGID: p, Name: "消さない", NotesMD: "元"})
	fillBackup(e, app.DeskDeletedFile, desk.ActivityKept)
	fillBackup(e, app.DeskOverwrittenFile, desk.ActivityKept)
	for _, n := range []string{app.DeskDeletedFile, app.DeskOverwrittenFile} {
		e.must(os.MkdirAll(filepath.Join(e.backup, store.DeskBackupOlder(n)), 0o700))
	}
	if _, err := e.desk().DeleteTask(e.ctx, g); err == nil {
		t.Error("deleted with the backup unwritable")
	}
	if r := e.record(g); r.Name != "消さない" {
		t.Errorf("record %+v", r)
	}
	other := newDeskWriter(e, "mcp:other")
	read := e.record(g).ChangedAt
	e.must(other.UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("AI")}))
	if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: ptr("上書き"), ReadChangedAt: read}); err == nil {
		t.Error("overwrote with the backup unwritable")
	}
	if r := e.record(g); r.NotesMD != "AI" {
		t.Errorf("notes %q", r.NotesMD)
	}
	if got := readLines(t, filepath.Join(e.backup, app.DeskDeletedFile)); len(got) != desk.ActivityKept {
		t.Errorf("deleted file has %d lines", len(got))
	}
}

// The backup dir is read-only: a delete is refused and the task stays; restoring what was
// kept earlier still reads.
func TestDeskBackupAttackReadOnlyBackupDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	e := newDeskEnv(t)
	p := e.project("手元")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "A"})
	b := e.task(desk.NewTask{ProjectGID: p, Name: "B"})
	_, err := e.desk().DeleteTask(e.ctx, a)
	e.must(err)
	fillBackup(e, app.DeskDeletedFile, desk.ActivityKept-1) // full: the turn over needs the dir
	e.must(os.Chmod(e.backup, 0o500))
	t.Cleanup(func() { os.Chmod(e.backup, 0o700) })
	if _, err := e.desk().DeleteTask(e.ctx, b); err == nil {
		t.Error("deleted with the backup dir read-only")
	}
	if r := e.record(b); r.Name != "B" {
		t.Errorf("record %+v", r)
	}
	recs, err := e.desk().Deleted(e.ctx)
	if err != nil || len(recs) != desk.ActivityKept {
		t.Errorf("reading the kept: %d %v", len(recs), err)
	}
}
