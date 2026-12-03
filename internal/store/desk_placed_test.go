package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 2: local-only tasks placed in an Asana project and section.

const (
	placedProject = "1301"
	placedWeek    = "1311" // 今週
	placedStudy   = "1312" // 調査
	otherSection  = "1321" // a section of another project
)

func placedStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s := openDeskStore(t)
	must(t, s.UpsertWorkspaces(ctx, []model.Workspace{{GID: "w1", Name: "WS"}}))
	must(t, s.UpsertProjects(ctx, "w1", []model.Project{{GID: placedProject, Name: "Webサイト\n改修"}, {GID: "1302", Name: "API 移行"}}, "me"))
	must(t, s.ReplaceSections(ctx, placedProject, []model.Section{{GID: placedWeek, Name: "今週"}, {GID: placedStudy, Name: "調査"}}))
	must(t, s.ReplaceSections(ctx, "1302", []model.Section{{GID: otherSection, Name: "ほか"}}))
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1401", Name: "#123 ログインが落ちる", Workspace: &model.Ref{GID: "w1"},
		Memberships: []model.Membership{{Project: &model.Ref{GID: placedProject}, Section: &model.Ref{GID: placedWeek}}}}}))
	return s
}

func TestDeskPlacedInAsanaProject(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	const ai = "mcp:claude-code"
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "計測の手順を決める", ProjectGID: placedProject}, ai, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "候補を 3 つに絞る", SectionGID: placedStudy}, ai, testNow)
	must(t, err)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手順の下書き", ParentGID: a}, ai, testNow)
	must(t, err)

	ra, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	rb, err := s.DeskTaskRecord(ctx, b)
	must(t, err)
	rs, err := s.DeskTaskRecord(ctx, sub)
	must(t, err)
	if ra.ProjectGID != placedProject || ra.SectionGID != placedWeek || rb.ProjectGID != placedProject || rb.SectionGID != placedStudy ||
		rs.ProjectGID != placedProject || rs.SectionGID != "" || rs.ParentGID != a {
		t.Fatalf("placed: %+v / %+v / %+v", ra, rb, rs)
	}
	// Listed by the Asana project and section, with the names from the cache (on one line).
	got, err := s.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: placedProject, SectionGID: placedStudy})
	must(t, err)
	if len(got) != 1 || got[0].GID != b || len(got[0].Memberships) != 1 ||
		got[0].Memberships[0].ProjectName != "Webサイト 改修" || got[0].Memberships[0].SectionName != "調査" {
		t.Fatalf("listed: %+v", got)
	}
	if got, _ := s.DeskTasks(ctx, readmodel.TaskFilter{GIDs: []string{sub}}); len(got) != 1 || got[0].ProjectName != "Webサイト 改修" {
		t.Errorf("the subtask's project name: %+v", got)
	}
	anchors, err := s.DeskAnchors(ctx, placedProject, placedWeek, placedStudy)
	must(t, err)
	if len(anchors) != 3 || anchors[0].Kind != anchorKindProject || anchors[1].Kind != anchorKindSection || anchors[1].ProjectGID != placedProject {
		t.Errorf("desk_anchors: %+v", anchors)
	}
	// Exported (local export) under the project, by its name.
	exp, err := s.DeskExport(ctx)
	must(t, err)
	if len(exp.Tasks) != 3 || len(exp.Anchors) != 1 || exp.Anchors[0].GID != placedProject || exp.Anchors[0].Kind != anchorKindProject ||
		exp.Anchors[0].Name != "Webサイト 改修" || exp.Tasks[2].GID != sub {
		t.Errorf("export: tasks %+v anchors %+v", exp.Tasks, exp.Anchors)
	}
	// None of it is in the outbox, nor in 進み具合 (that is for Asana tasks).
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Errorf("the outbox: %+v", ops)
	}
	if sums, _ := s.DeskAnchorSummaries(ctx); len(sums) != 0 {
		t.Errorf("進み具合: %+v", sums)
	}

	// Moved between the sections, to a local project and back, with its subtask.
	must(t, s.DeskMoveTask(ctx, a, "", placedStudy, Position{}, desk.ByTUI, testNow))
	if r, _ := s.DeskTaskRecord(ctx, a); r.SectionGID != placedStudy {
		t.Errorf("moved to 調査: %+v", r)
	}
	local, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskMoveTask(ctx, a, local, "", Position{}, desk.ByTUI, testNow))
	if r, _ := s.DeskTaskRecord(ctx, sub); r.ProjectGID != local {
		t.Errorf("the subtask went with it: %+v", r)
	}
	must(t, s.DeskMoveTask(ctx, a, placedProject, placedWeek, Position{}, desk.ByTUI, testNow))
	if r, _ := s.DeskTaskRecord(ctx, sub); r.ProjectGID != placedProject {
		t.Errorf("the subtask came back: %+v", r)
	}
	// A subtask made top-level goes to the project's first section.
	must(t, s.DeskSetParent(ctx, sub, "", Position{}, desk.ByTUI, testNow))
	if r, _ := s.DeskTaskRecord(ctx, sub); r.ProjectGID != placedProject || r.SectionGID != placedWeek || r.ParentGID != "" {
		t.Errorf("top-level: %+v", r)
	}

	// Sending it (段 4): the dry run reads it with its subtasks.
	if _, err := s.DeskSendRows(ctx, a, false); err != nil {
		t.Errorf("the dry run of a send of a placed task: %v", err)
	}

	// Deleted, then put back in place even when the project left the cache.
	rows, err := s.DeskDeleteTask(ctx, b, desk.ByTUI, testNow, nil)
	must(t, err)
	if len(rows.Anchors) != 2 {
		t.Errorf("the delete keeps the project's and the section's names: %+v", rows.Anchors)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM projects WHERE gid = ?", placedProject); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM desk_anchors WHERE gid = ?", placedProject); err != nil {
		t.Fatal(err)
	}
	res, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	if r, _ := s.DeskTaskRecord(ctx, b); len(res.Moved) != 0 || r.ProjectGID != placedProject || r.SectionGID != placedStudy {
		t.Errorf("restored: %+v %+v", res, r)
	}
	if got, _ := s.DeskTasks(ctx, readmodel.TaskFilter{GIDs: []string{b}}); len(got) != 1 || got[0].Memberships[0].ProjectName != "Webサイト 改修" {
		t.Errorf("the name as last known: %+v", got)
	}
	// Not in the cache now: nothing new goes there.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject}, ai, testNow); !errors.Is(err, ErrNotPlace) {
		t.Errorf("a project gone from the cache: %v", err)
	}
}

func TestDeskPlacedRefusals(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	for name, nt := range map[string]desk.NewTask{
		"a section of another project": {Name: "x", ProjectGID: placedProject, SectionGID: otherSection},
		"a section not in the cache":   {Name: "x", ProjectGID: placedProject, SectionGID: "1399"},
		"a project not in the cache":   {Name: "x", ProjectGID: "1399"},
		"a project being created":      {Name: "x", ProjectGID: "local:9"},
	} {
		if _, err := s.DeskCreateTask(ctx, nt, desk.ByTUI, testNow); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A section made offline (local:…, first in the project) is not one yet: not taken by
	// gid, and passed over as the first section.
	offline, err := s.CreateSectionLocal(ctx, placedProject, "まだ送っていない", placedWeek, "", testNow)
	must(t, err)
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject, SectionGID: offline}, desk.ByTUI, testNow); !errors.Is(err, ErrNotPlace) {
		t.Errorf("a section made offline: %v", err)
	}
	if g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject}, desk.ByTUI, testNow); err != nil {
		t.Errorf("with a section made offline first: %v", err)
	} else if r, _ := s.DeskTaskRecord(ctx, g); r.SectionGID != placedWeek {
		t.Errorf("placed in %q, want the first Asana section", r.SectionGID)
	}
	// A section, or an Asana task, whose delete waits in the outbox takes nothing new.
	must(t, s.DeleteSectionLocal(ctx, placedStudy, testNow))
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", SectionGID: placedStudy}, desk.ByTUI, testNow); err == nil {
		t.Error("a section being deleted: no error")
	}
	if g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject}, desk.ByTUI, testNow); err != nil {
		t.Errorf("the first section left: %v", err)
	} else if r, _ := s.DeskTaskRecord(ctx, g); r.SectionGID != placedWeek {
		t.Errorf("placed in %q", r.SectionGID)
	}
	_, err = s.DeleteTaskLocal(ctx, "1401", testNow)
	must(t, err)
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ParentGID: "1401"}, desk.ByTUI, testNow); err == nil {
		t.Error("a subtask on a task being deleted: no error")
	}
	if _, err := s.DeskAddComment(ctx, "1401", "x", desk.ByTUI, testNow); err == nil {
		t.Error("a comment on a task being deleted: no error")
	}
}

// At most desk.MaxProjectTasks local-only tasks (all levels) in one Asana project: a
// create, a subtask and a move with its subtasks are counted.
func TestDeskPlacedLimit(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	first, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "最初", ProjectGID: placedProject}, desk.ByTUI, testNow)
	must(t, err)
	for i := 1; i < desk.MaxProjectTasks-1; i++ {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, position)
			VALUES(?, ?, ?, '', ?, ?)`, fmt.Sprintf("desk:%016x", i), placedProject, placedWeek, fmt.Sprint(i), i); err != nil {
			t.Fatal(err)
		}
	}
	// 999 there: one more, then no more.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "千", ParentGID: first}, desk.ByTUI, testNow); err != nil {
		t.Fatalf("the 1,000th: %v", err)
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ProjectGID: placedProject}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("the 1,001st: %v", err)
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", ParentGID: first}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("the 1,001st as a subtask: %v", err)
	}
	local, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "動かす", ProjectGID: local}, desk.ByTUI, testNow)
	must(t, err)
	if err := s.DeskMoveTask(ctx, g, placedProject, "", Position{}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("a move into the full project: %v", err)
	}
	// Moves within the project are not counted.
	if err := s.DeskMoveTask(ctx, first, "", placedStudy, Position{}, desk.ByTUI, testNow); err != nil {
		t.Errorf("a move within the full project: %v", err)
	}
}
