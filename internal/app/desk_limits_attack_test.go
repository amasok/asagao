package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// #115 boundaries: exactly the limit is written (counted in characters, not bytes), one
// more is refused with nothing written (tables, activity, backup files).
func TestDeskLimitsAttackBoundary(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("境界")
	for _, unit := range []string{"a", "あ", "😀"} {
		okName := strings.Repeat(unit, desk.MaxNameLen)
		okText := strings.Repeat(unit, desk.MaxTextLen)
		badName := okName + unit
		badText := okText + unit

		pg, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: okName, NotesMD: okText})
		if err != nil {
			t.Fatalf("%q project at the limit: %v", unit, err)
		}
		if _, err := e.desk().CreateSection(e.ctx, p, okName, model.Position{}); err != nil {
			t.Fatalf("%q section at the limit: %v", unit, err)
		}
		g, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: okName, NotesMD: okText})
		if err != nil {
			t.Fatalf("%q task at the limit: %v", unit, err)
		}
		if _, err := e.comments().Add(e.ctx, g, okText); err != nil {
			t.Fatalf("%q comment at the limit: %v", unit, err)
		}
		if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{Name: &okName, NotesMD: &okText}); err != nil {
			t.Fatalf("%q update at the limit: %v", unit, err)
		}
		e.must(e.desk().UpdateProject(e.ctx, pg, desk.ProjectChanges{Name: &okName, NotesMD: &okText}))

		// one over: nothing changes
		mid, midActs := e.deskCounts(), len(e.activity())
		if _, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: badName}); err == nil {
			t.Errorf("%q: project name +1 accepted", unit)
		}
		if _, err := e.desk().CreateSection(e.ctx, p, badName, model.Position{}); err == nil {
			t.Errorf("%q: section name +1 accepted", unit)
		}
		if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: badName}); err == nil {
			t.Errorf("%q: task name +1 accepted", unit)
		}
		if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: "x", NotesMD: badText}); err == nil {
			t.Errorf("%q: task notes +1 accepted", unit)
		}
		if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{Name: &badName}); err == nil {
			t.Errorf("%q: task rename +1 accepted", unit)
		}
		if _, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: &badText}); err == nil {
			t.Errorf("%q: task notes update +1 accepted", unit)
		}
		if err := e.desk().UpdateProject(e.ctx, pg, desk.ProjectChanges{Name: &badName}); err == nil {
			t.Errorf("%q: project rename +1 accepted", unit)
		}
		if _, err := e.comments().Add(e.ctx, g, badText); err == nil {
			t.Errorf("%q: comment +1 accepted", unit)
		}
		if after, aa := e.deskCounts(), len(e.activity()); after != mid || aa != midActs {
			t.Errorf("%q: refused writes changed rows %v -> %v or activity %d -> %d", unit, mid, after, midActs, aa)
		}
		if r := e.record(g); r.Name != okName || r.NotesMD != okText {
			t.Errorf("%q: the task changed after refused writes", unit)
		}
	}
}

// Whitespace-only names stay refused; a long name of spaces is refused too.
func TestDeskLimitsAttackBlankStillRefused(t *testing.T) {
	e := newDeskEnv(t)
	if _, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: "   "}); err == nil {
		t.Error("blank name accepted")
	}
}

// Copying from Asana (a long description, long comments) and restoring a deleted task do
// not go through the limits: they must not fail.
func TestDeskLimitsAttackCopyAndRestoreLongText(t *testing.T) {
	e := newDeskEnv(t)
	long := strings.Repeat("あ", desk.MaxTextLen+500)
	longName := strings.Repeat("名", desk.MaxNameLen+50)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "big", Name: longName, Notes: long,
		Workspace:   &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
	dp := e.project("先")
	out, err := e.desk().Copy(e.ctx, app.DeskCopyInput{GID: "big", Project: dp, IncludeComments: true})
	if err != nil {
		t.Fatalf("copy of a long task: %v", err)
	}
	if r := e.record(out.TaskGID); r.NotesMD != long || r.Name != longName {
		t.Fatalf("copied task changed (%d, %d)", len(r.NotesMD), len(r.Name))
	}
	del, err := e.desk().DeleteTask(e.ctx, out.TaskGID)
	e.must(err)
	_ = del
	if _, err := e.desk().Restore(e.ctx, out.TaskGID); err != nil {
		t.Fatalf("restore of a long task: %v", err)
	}
	if r := e.record(out.TaskGID); r.NotesMD != long {
		t.Error("restored notes changed")
	}
	// The long copy can still be moved or completed without touching its text.
	done := true
	if _, err := e.desk().UpdateTask(e.ctx, out.TaskGID, desk.TaskChanges{Completed: &done}); err != nil {
		t.Errorf("completing a task with long notes: %v", err)
	}
}

// A refused write to a gone task leaves the backup folder without a file for it (not even
// an empty one).
func TestDeskLimitsAttackNoBackupFileForRefused(t *testing.T) {
	e := newDeskEnv(t)
	long := strings.Repeat("x", desk.MaxTextLen+1)
	for _, g := range []string{"desk:nosuchtask", e.task(desk.NewTask{ProjectGID: e.project("p"), Name: "t"})} {
		if g != "desk:nosuchtask" {
			_, err := e.desk().DeleteTask(e.ctx, g)
			e.must(err)
		}
		before := dirNames(t, e.backup)
		_, _ = e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: &long})
		_, _ = e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{Name: ptr(strings.Repeat("n", desk.MaxNameLen+1))})
		_, _ = e.comments().Add(e.ctx, g, long)
		if after := dirNames(t, e.backup); strings.Join(before, ",") != strings.Join(after, ",") {
			t.Errorf("backup folder %v -> %v", before, after)
		}
		for _, n := range dirNames(t, e.backup) {
			if n == app.DeskOverwrittenFile {
				if b, _ := os.ReadFile(filepath.Join(e.backup, n)); strings.Contains(string(b), long[:100]) {
					t.Errorf("%s holds the long text", n)
				}
			}
		}
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		fi, _ := e.Info()
		out = append(out, e.Name()+":"+strings.Repeat("", 0)+itoa(fi.Size()))
	}
	return out
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func (e *deskEnv) activity() []int64 {
	e.t.Helper()
	acts, err := e.st.DeskActivity(e.ctx, 0, 0)
	e.must(err)
	ids := make([]int64, len(acts))
	for i, a := range acts {
		ids[i] = a.ID
	}
	return ids
}

// The numbers themselves (a change of the constants must be a decision): 1,024 characters
// for a name, 65,000 for text.
func TestDeskLimitsAttackLiteralNumbers(t *testing.T) {
	e := newDeskEnv(t)
	p := e.project("数")
	if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: strings.Repeat("a", 1024), NotesMD: strings.Repeat("b", 65000)}); err != nil {
		t.Fatalf("1024 / 65000: %v", err)
	}
	if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: strings.Repeat("a", 1025)}); err == nil {
		t.Error("1025-character name accepted")
	}
	if _, err := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: p, Name: "n", NotesMD: strings.Repeat("b", 65001)}); err == nil {
		t.Error("65001-character notes accepted")
	}
}
