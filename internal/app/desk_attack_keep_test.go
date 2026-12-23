package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/storefile"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on what the desk keeps (desk-deleted.jsonl) and restores (Issue #99, 5 章).

// Text that is hard on a JSON Lines file comes back exactly as it was, and each delete is one line.
func TestAttackDeskRestoreKeepsAwkwardText(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	notes := "行1\r\n行2\n\n\t tab  line sep   para sep \"quote\" \\ back\\slash 'x' <b>&amp;</b> 🙂 日本語\x00nul"
	g := e.task(desk.NewTask{ProjectGID: p, Name: "名前", NotesMD: notes, DueOn: "2026-12-31"})
	storefile.SetName(t, e.st.Path(), "desk_tasks", g, "名前\n改行 \"引用\"") // (from before it was refused)
	c, err := e.desk().AddComment(e.ctx, g, "コメント\r\n二行目 ")
	e.must(err)
	want := e.record(g)
	before, err := e.st.DeskTask(e.ctx, g)
	e.must(err)
	del, err := e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	data, err := os.ReadFile(del.BackupPath)
	e.must(err)
	if n := strings.Count(strings.TrimRight(string(data), "\n"), "\n"); n != 0 {
		t.Fatalf("a delete wrote %d line breaks inside its line", n)
	}
	if _, err := e.desk().Restore(e.ctx, g); err != nil {
		t.Fatal(err)
	}
	got := e.record(g)
	got.ChangedAt, got.ChangedBy, want.ChangedAt, want.ChangedBy = "", "", "", "" // a restore is a write
	if got != want {
		t.Fatalf("restored\n%+v\nwas\n%+v", got, want)
	}
	d, err := e.st.DeskTask(e.ctx, g)
	e.must(err)
	if len(d.Stories) != 1 || d.Stories[0].GID != c || d.Stories[0].Text != before.Stories[0].Text {
		t.Fatalf("comment %+v", d.Stories)
	}
}

// A torn or hand-edited line (the process was killed in the middle of a write) does not
// stop the others from being listed and restored.
func TestAttackDeskRestoreSurvivesTornLines(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("手元")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "a"})
	b := e.task(desk.NewTask{ProjectGID: p, Name: "b"})
	del, err := e.desk().DeleteTask(e.ctx, a)
	e.must(err)
	f, err := os.OpenFile(del.BackupPath, os.O_APPEND|os.O_WRONLY, 0o600)
	e.must(err)
	_, err = f.WriteString("{\"at\":\"2026-12-01T00:00:00Z\",\"kind\":\"task\",\"gid\":\"desk:dead\",\"rows\":{\"tasks\":[{\"gid\":\n\n   \nnot json\n{\"kind\":\"task\"}\n")
	e.must(err)
	f.Close()
	_, err = e.desk().DeleteTask(e.ctx, b) // appended after the torn line
	e.must(err)
	recs, err := e.desk().Deleted(e.ctx)
	e.must(err)
	if len(recs) != 2 {
		t.Fatalf("%d records listed: %+v", len(recs), recs)
	}
	for _, g := range []string{a, b} {
		if _, err := e.desk().Restore(e.ctx, g); err != nil {
			t.Errorf("restore %s: %v", g, err)
		}
	}
	// a record whose rows name something that exists already is refused, not merged
	if _, err := e.desk().Restore(e.ctx, a); err == nil {
		t.Error("restored over a task that exists")
	}
}

// Two processes delete together: every delete leaves its own whole line and every one can be restored.
func TestAttackDeskConcurrentDeletesKeepEveryLine(t *testing.T) {
	e := newDeskEnv(t)
	st2, err := store.Open(e.ctx, e.path)
	e.must(err)
	t.Cleanup(func() { st2.Close() })
	d2 := wire.UseCases(st2).WithDesk("mcp:other", e.backup).Desk(time.Now)
	d1 := e.uc.Desk(time.Now)
	p := e.project("手元")
	var gs []string
	for i := 0; i < 30; i++ {
		gs = append(gs, e.task(desk.NewTask{ProjectGID: p, Name: fmt.Sprint("t", i), NotesMD: strings.Repeat("あ", 5000)}))
	}
	var wg gosync.WaitGroup
	for i, g := range gs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := d1
			if i%2 == 1 {
				d = d2
			}
			if _, err := d.DeleteTask(e.ctx, g); err != nil {
				t.Errorf("delete %s: %v", g, err)
			}
		}()
	}
	wg.Wait()
	recs, err := e.desk().Deleted(e.ctx)
	e.must(err)
	if len(recs) != len(gs) {
		t.Fatalf("%d records for %d deletes", len(recs), len(gs))
	}
	data, _ := os.ReadFile(filepath.Join(e.backup, app.DeskDeletedFile))
	if n := strings.Count(string(data), "\n"); n != len(gs) {
		t.Fatalf("%d lines", n)
	}
	for _, g := range gs {
		if _, err := e.desk().Restore(e.ctx, g); err != nil {
			t.Errorf("restore %s: %v", g, err)
		}
	}
}

// Deleting what is being sent, or a project that holds it, is refused before anything is
// written to the backup; a project being sent (its sending_since is set) is not deleted either.
func TestAttackDeskDeleteWhileSending(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("手元")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "送る"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "子"})
	_, err := e.desk().AddComment(e.ctx, a, "c")
	e.must(err)
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	for name, f := range map[string]func() error{
		"task":    func() error { _, err := e.desk().DeleteTask(e.ctx, a); return err },
		"child":   func() error { _, err := e.desk().DeleteTask(e.ctx, c); return err },
		"project": func() error { _, err := e.desk().DeleteProject(e.ctx, p); return err },
		"via ops": func() error { _, _, err := e.taskOps().Delete(e.ctx, a); return err },
	} {
		if err := f(); err == nil {
			t.Errorf("deleted the %s while it is being sent", name)
		}
	}
	if _, err := os.Stat(filepath.Join(e.backup, app.DeskDeletedFile)); err == nil {
		t.Error("a refused delete wrote to the backup")
	}
	// after the push the sent tasks are marks: deleting the desk's mark of a sent task is refused too
	e.push(true)
	if _, err := e.desk().DeleteTask(e.ctx, a); err == nil {
		t.Error("deleted a mark of a task that was sent")
	}
	// the project, now holding only marks, may go: what it removes is kept
	if _, err := e.desk().DeleteProject(e.ctx, p); err != nil {
		t.Logf("deleting a project that holds only marks: %v", err)
	}
	if len(e.fake.named("送る")) != 1 {
		t.Fatalf("Asana has %d", len(e.fake.named("送る")))
	}
}

// After a reset the marks of what was sent stay marks (the task is in Asana), and the
// old gid still points to Asana's task.
func TestAttackDeskResetAfterSend(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "済み"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	e.push(true)
	real := e.record(a).SentTo
	if real == "" {
		t.Fatal("not sent")
	}
	_, err := e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
	e.must(err)
	if r := e.record(a); r.SentTo != real || r.ReturnedAt != "" {
		t.Fatalf("after a reset %+v", r)
	}
	if e.listed("済み") != 0 {
		t.Fatal("a sent task is listed again after a reset")
	}
	out, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居"}, nil)
	if err != nil || !out.Already || out.TaskGID != real {
		t.Fatalf("send again: %+v %v", out, err)
	}
	_ = readmodel.ErrNotFound
}
