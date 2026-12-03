package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 2a: attacks on local-only tasks placed in an Asana project.

// Gids that are not an Asana project or section in the cache are refused, in create and move.
func TestAttackPlacedRefusesForeignGIDs(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	for _, g := range []string{"local:1", "gh:PVT_1", "desk:abc", "9999", "1311 ", "'; DROP TABLE desk_tasks;--"} {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: g}, desk.ByTUI, testNow); err == nil {
			t.Errorf("create in project %q: no error", g)
		}
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", SectionGID: g}, desk.ByTUI, testNow); err == nil {
			t.Errorf("create in section %q: no error", g)
		}
	}
	// An Asana task's gid is not a project.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: "1401"}, desk.ByTUI, testNow); err == nil {
		t.Error("an Asana task as the project: no error")
	}
	// A section as the project, a project as the section.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedWeek}, desk.ByTUI, testNow); err == nil {
		t.Error("a section as the project: no error")
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject, SectionGID: placedProject}, desk.ByTUI, testNow); err == nil {
		t.Error("a project as the section: no error")
	}
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "動かす", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	for _, c := range []struct{ p, sec string }{
		{placedProject, otherSection}, {placedProject, "9999"}, {"9999", ""}, {"", "9999"},
		{"gh:1", ""}, {"", "gh:1"}, {"local:1", ""}, {"1302", placedWeek},
	} {
		if err := s.DeskMoveTask(ctx, g, c.p, c.sec, Position{}, desk.ByTUI, testNow); err == nil {
			t.Errorf("move to %+v: no error", c)
		}
	}
	if r, _ := s.DeskTaskRecord(ctx, g); r.ProjectGID != placedProject || r.SectionGID != placedWeek {
		t.Errorf("a refused move changed the task: %+v", r)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_anchors WHERE gid IN ('9999','1399','gh:1','local:1')"); n != 0 {
		t.Errorf("anchors for refused gids: %d", n)
	}
}

// A section whose delete waits in the outbox takes nothing by a move either.
func TestAttackPlacedMoveToDeletedSection(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject, SectionGID: placedWeek}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeleteSectionLocal(ctx, placedStudy, testNow))
	if err := s.DeskMoveTask(ctx, g, "", placedStudy, Position{}, desk.ByTUI, testNow); err == nil {
		t.Error("move into a section being deleted: no error")
	}
	if err := s.DeskMoveTask(ctx, g, placedProject, placedStudy, Position{}, desk.ByTUI, testNow); err == nil {
		t.Error("move (with project) into a section being deleted: no error")
	}
	if r, _ := s.DeskTaskRecord(ctx, g); r.SectionGID != placedWeek {
		t.Errorf("section %q", r.SectionGID)
	}
}

// Two processes adding at once never pass 1,000 in a project; the count is over all
// the levels, and subtasks count too.
func TestAttackPlacedLimitTwoProcesses(t *testing.T) {
	ctx := context.Background()
	s1 := placedStore(t)
	s2 := openSecond(t, s1)
	top, err := s1.DeskCreateTask(ctx, desk.NewTask{Name: "top", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	for i := 1; i < desk.MaxProjectTasks-8; i++ {
		if _, err := s1.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, position)
			VALUES(?, ?, ?, '', ?, ?)`, fmt.Sprintf("desk:%016x", i), placedProject, placedWeek, fmt.Sprint(i), i); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for k, s := range []*Store{s1, s2, s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 6; i++ {
				nt := desk.NewTask{Name: fmt.Sprintf("%d-%d", k, i), ProjectGID: placedProject}
				if i%2 == 1 {
					nt = desk.NewTask{Name: nt.Name, ParentGID: top}
				}
				if _, err := s.DeskCreateTask(ctx, nt, desk.ByCLI, testNow); err != nil && !errors.Is(err, ErrDeskFull) {
					t.Errorf("unexpected: %v", err)
				}
			}
		}()
	}
	wg.Wait()
	if n := attackCount(t, s1, "SELECT count(*) FROM desk_tasks WHERE project_gid = ?", placedProject); n > desk.MaxProjectTasks {
		t.Fatalf("%d tasks in one project", n)
	}
}

// Moving a tree counts its subtasks; moving a subtask into a full project is refused;
// SetParent into a task of a full project too.
func TestAttackPlacedLimitMoveTreeAndParent(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	for i := 0; i < desk.MaxProjectTasks-2; i++ {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, position)
			VALUES(?, ?, ?, '', ?, ?)`, fmt.Sprintf("desk:%016x", i+1), placedProject, placedWeek, fmt.Sprint(i), i+1); err != nil {
			t.Fatal(err)
		}
	}
	local, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	root, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "root", ProjectGID: local}, desk.ByTUI, testNow)
	must(t, err)
	var subs []string
	for i := 0; i < 3; i++ {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "sub", ParentGID: root}, desk.ByTUI, testNow)
		must(t, err)
		subs = append(subs, g)
	}
	// 998 there; the tree is 4: refused.
	if err := s.DeskMoveTask(ctx, root, placedProject, "", Position{}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("a tree of 4 into 998/1000: %v", err)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_tasks WHERE project_gid = ?", placedProject); n != desk.MaxProjectTasks-2 {
		t.Errorf("a refused move changed the count: %d", n)
	}
	// A subtask moved alone fits (999), a second fits (1000), the third does not.
	for i, g := range subs {
		err := s.DeskMoveTask(ctx, g, placedProject, "", Position{}, desk.ByTUI, testNow)
		if i < 2 && err != nil {
			t.Errorf("sub %d: %v", i, err)
		}
		if i == 2 && !errors.Is(err, ErrDeskFull) {
			t.Errorf("the 1,001st by a move: %v", err)
		}
	}
	// SetParent of a local task under a task of the full project.
	lone, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "lone", ProjectGID: local}, desk.ByTUI, testNow)
	must(t, err)
	if err := s.DeskSetParent(ctx, lone, subs[0], Position{}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("a parent in the full project: %v", err)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_tasks WHERE project_gid = ?", placedProject); n > desk.MaxProjectTasks {
		t.Errorf("%d tasks", n)
	}
}

// A restore counts too: deleting, then filling the project, then restoring is refused whole.
func TestAttackPlacedLimitRestore(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	root, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "root", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	for i := 0; i < 2; i++ {
		_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "sub", ParentGID: root}, desk.ByTUI, testNow)
		must(t, err)
	}
	rows, err := s.DeskDeleteTask(ctx, root, desk.ByTUI, testNow, nil)
	must(t, err)
	for i := 0; i < desk.MaxProjectTasks-1; i++ {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, position)
			VALUES(?, ?, ?, '', ?, ?)`, fmt.Sprintf("desk:%016x", i+1), placedProject, placedWeek, fmt.Sprint(i), i+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Fatalf("restore of 3 into 999/1000: %v", err)
	}
	if n := attackCount(t, s, "SELECT count(*) FROM desk_tasks WHERE gid = ?", root); n != 0 {
		t.Error("a refused restore left a row (not atomic)")
	}
}

// A subtask whose parent is gone is restored to the project's first section, even when
// the project left the cache (it is "back in place, cached or not").
func TestAttackPlacedRestoreSubtaskParentGoneProjectGone(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	root, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "root", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "sub", ParentGID: root}, desk.ByTUI, testNow)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, root, desk.ByTUI, testNow, nil)
	must(t, err)
	var only readmodel.DeskRows
	only.Anchors = rows.Anchors
	for _, tk := range rows.Tasks {
		if tk.GID == sub {
			only.Tasks = append(only.Tasks, tk)
		}
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sections WHERE project_gid = ?", placedProject); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM projects WHERE gid = ?", placedProject); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeskRestore(ctx, only, desk.ByTUI, testNow); err != nil {
		t.Fatalf("restore of a subtask (parent gone, project not in the cache): %v", err)
	}
	if r, err := s.DeskTaskRecord(ctx, sub); err != nil || r.ProjectGID != placedProject {
		t.Errorf("restored: %+v %v", r, err)
	}
}

// Names with control characters and newlines never reach the readers raw: the list, the
// place names, the export and the anchors, after the project is renamed in the cache and
// after it left it.
func TestAttackPlacedNamesTermsafe(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject, SectionGID: placedWeek}, desk.ByTUI, testNow)
	must(t, err)
	evil := "A\x1b]0;pwn\x07B\nC\r│D\x1b[31mE"
	if _, err := s.db.ExecContext(ctx, "UPDATE projects SET name = ? WHERE gid = ?", evil, placedProject); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sections SET name = ? WHERE gid = ?", evil, placedWeek); err != nil {
		t.Fatal(err)
	}
	// Anything that touches the places stores the cache's names.
	must(t, s.DeskMoveTask(ctx, g, "", placedStudy, Position{}, desk.ByTUI, testNow))
	must(t, s.DeskMoveTask(ctx, g, "", placedWeek, Position{}, desk.ByTUI, testNow))
	check := func(what, v string) {
		t.Helper()
		if strings.ContainsAny(v, "\x1b\x07\r\n│") {
			t.Errorf("%s has a control character or newline: %q", what, v)
		}
	}
	look := func(stage string) {
		got, err := s.DeskTasks(ctx, readmodel.TaskFilter{GIDs: []string{g}})
		must(t, err)
		for _, tk := range got {
			check(stage+" project", tk.ProjectName)
			for _, m := range tk.Memberships {
				check(stage+" membership project", m.ProjectName)
				check(stage+" membership section", m.SectionName)
			}
		}
		p, sec, err := s.DeskPlaceNames(ctx, placedProject, placedWeek)
		must(t, err)
		check(stage+" place project", p)
		check(stage+" place section", sec)
		exp, err := s.DeskExport(ctx)
		must(t, err)
		for _, a := range exp.Anchors {
			check(stage+" export anchor", a.Name)
		}
		as, err := s.DeskAnchors(ctx, placedProject, placedWeek)
		must(t, err)
		for _, a := range as {
			check(stage+" anchor", a.Name)
		}
	}
	look("in the cache")
	rows, err := s.DeskDeleteTask(ctx, g, desk.ByTUI, testNow, nil)
	must(t, err)
	for _, a := range rows.Anchors {
		check("delete's anchor", a.Name)
	}
	for _, q := range []string{"DELETE FROM sections WHERE project_gid = '" + placedProject + "'", "DELETE FROM projects WHERE gid = '" + placedProject + "'"} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	look("left the cache")
}

// Local projects keep working beside the placed ones: the default project, moves
// between a local and an Asana project, and a local project's delete.
func TestAttackPlacedKeepsLocalProjectsWorking(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	memo, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "メモ"}, desk.ByTUI, testNow)
	must(t, err)
	if r, _ := s.DeskTaskRecord(ctx, memo); desk.IsAnchor(r.ProjectGID) || r.ProjectGID == "" {
		t.Errorf("the default project: %+v", r)
	}
	local, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t", ProjectGID: local}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskMoveTask(ctx, g, placedProject, "", Position{}, desk.ByTUI, testNow))
	must(t, s.DeskMoveTask(ctx, g, local, "", Position{}, desk.ByTUI, testNow))
	got, err := s.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: placedProject})
	must(t, err)
	if len(got) != 0 {
		t.Errorf("still listed in the Asana project: %+v", got)
	}
	if got, _ := s.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: local}); len(got) != 1 {
		t.Errorf("not in the local project: %+v", got)
	}
	p, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "placed", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	if _, err := s.DeskDeleteProject(ctx, local, desk.ByTUI, testNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeskTaskRecord(ctx, p); err != nil {
		t.Errorf("the placed task went with a local project's delete: %v", err)
	}
}
