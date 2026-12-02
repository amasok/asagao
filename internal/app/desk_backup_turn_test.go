package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// Issue #119: desk-deleted.jsonl is turned over when it has as many lines as 手元の動き
// keeps, and what was deleted is still put back from either file: by the activity row (the
// TUI's 戻す) and by gid.
func TestDeskRestoreAfterTheBackupTurnsOver(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("調べもの")
	old := e.task(desk.NewTask{ProjectGID: p, Name: "前に消したもの"})
	a := e.task(desk.NewTask{ProjectGID: p, Name: "A", NotesMD: "A の説明"})
	b := e.task(desk.NewTask{ProjectGID: p, Name: "B"})

	_, err := e.desk().DeleteTask(e.ctx, old)
	e.must(err)
	// The file one short of full (as an agent's many deletes leave it).
	file := filepath.Join(e.backup, app.DeskDeletedFile)
	data, err := os.ReadFile(file)
	e.must(err)
	filler := `{"at":"2026-01-01T00:00:00Z","by":"tui","kind":"task","gid":"filler","rows":{}}` + "\n"
	e.must(os.WriteFile(file, append(data, strings.Repeat(filler, desk.ActivityKept-2)...), 0o600))

	_, err = e.desk().DeleteTask(e.ctx, a) // the last line of the full file
	e.must(err)
	actA, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)
	delB, err := e.desk().DeleteTask(e.ctx, b) // turns it over
	e.must(err)
	actB, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)

	if delB.BackupPath != file {
		t.Errorf("B kept in %s", delB.BackupPath)
	}
	if got := readLines(t, file); len(got) != 1 || got[0]["gid"] != b {
		t.Fatalf("the file after the turn over: %d lines", len(got))
	}
	older := filepath.Join(e.backup, store.DeskBackupOlder(app.DeskDeletedFile))
	if got := readLines(t, older); len(got) != desk.ActivityKept || got[len(got)-1]["gid"] != a {
		t.Fatalf("the older file: %d lines", len(got))
	}
	recs, err := e.desk().Deleted(e.ctx)
	e.must(err)
	if len(recs) != desk.ActivityKept+1 || recs[0].GID != b || recs[1].GID != a || recs[len(recs)-1].GID != old {
		t.Errorf("records: %d, newest %s %s", len(recs), recs[0].GID, recs[1].GID)
	}

	// 戻す from the activity rows: A from the older file, B from the new one.
	if _, err := e.desk().RestoreActivity(e.ctx, actA[0]); err != nil {
		t.Errorf("restoring A: %v", err)
	}
	if r := e.record(a); r.NotesMD != "A の説明" || r.ProjectGID != p {
		t.Errorf("A restored as %+v", r)
	}
	if _, err := e.desk().RestoreActivity(e.ctx, actB[0]); err != nil {
		t.Errorf("restoring B: %v", err)
	}
	// And by gid, from the oldest line of the older file.
	if _, err := e.desk().Restore(e.ctx, old); err != nil {
		t.Errorf("restoring the old one: %v", err)
	}
	e.noOutbox()
}
