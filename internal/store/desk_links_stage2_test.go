package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #313 段 2: the references with the other features (design-tests.md 9・10・11・14).

// inProject is an Asana task of the cache in Asana project p.
func inProject(g, name, p string) model.Task {
	return model.Task{GID: g, Name: name, Workspace: &model.Ref{GID: "w1"},
		Memberships: []model.Membership{{Project: &model.Ref{GID: p, Name: "P" + p}}}}
}

// Deleting a local project takes its references with it, keeps them, and its restore puts
// them back; a section with a reference is not empty (design-tests 10).
func TestDeskLinksDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	s, p, first, week := linkStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{inProject("1303", "参照 3", "9001")}))
	_, err := s.DeskLink(ctx, []string{"1301"}, p, week, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskLink(ctx, []string{"1303"}, p, "", desk.ByTUI, testNow)
	must(t, err)

	if err := s.DeskDeleteSection(ctx, week, desk.ByTUI, testNow); !errors.Is(err, ErrSectionNotEmpty) {
		t.Fatalf("deleting a section with a reference: %v, want ErrSectionNotEmpty", err)
	}

	plan, err := s.DeskProjectDeletion(ctx, p)
	must(t, err)
	if len(plan.Links) != 2 {
		t.Fatalf("the delete's plan has %d references, want 2", len(plan.Links))
	}
	var kept readmodel.DeskRows
	rows, err := s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if len(rows.Links) != 2 || len(kept.Links) != 2 {
		t.Fatalf("kept %d / returned %d references, want 2", len(kept.Links), len(rows.Links))
	}
	if n := linkCount(t, s); n != 0 {
		t.Fatalf("%d references left after the delete", n)
	}
	var three readmodel.DeskLinkRow
	for _, l := range kept.Links {
		if l.TaskGID == "1303" {
			three = l
		}
	}
	if !slices.Equal(three.AsanaProjects, []string{"9001"}) || three.SectionGID != first {
		t.Errorf("kept reference = %+v", three)
	}

	// the task left the cache meanwhile: it is put back all the same
	_, err = s.db.Exec("DELETE FROM tasks WHERE gid = '1303'")
	must(t, err)
	res, err := s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if res.Links != 2 || res.LinksSkipped != 0 {
		t.Fatalf("restored %+v", res)
	}
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 2 {
		t.Fatalf("links after the restore = %+v", links)
	}
	for _, l := range links {
		switch l.TaskGID {
		case "1301":
			if l.SectionGID != week {
				t.Errorf("1301 is back in %s, want %s", l.SectionGID, week)
			}
		case "1303":
			if !l.Missing || l.Name != "参照 3" {
				t.Errorf("1303 = %+v, want missing with its last name", l)
			}
		}
	}
	var pj string
	must(t, s.db.QueryRow("SELECT asana_projects FROM desk_links WHERE task_gid = '1303'").Scan(&pj))
	if pj != `["9001"]` {
		t.Errorf("asana_projects of 1303 = %s", pj)
	}
}

// A restore skips the references over the limits and those that are not Asana tasks'
// (a backup is a file one may edit), and says how many (design.md 8 章).
func TestDeskLinksRestoreSkips(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	var kept readmodel.DeskRows
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	// 1301 is listed in desk.MaxTaskLinks other projects meanwhile
	for i := range desk.MaxTaskLinks {
		_, err := s.db.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid) VALUES('1301', ?, 'desk:s')", fmt.Sprintf("desk:%016x", i))
		must(t, err)
	}
	kept.Links = append(kept.Links, readmodel.DeskLinkRow{TaskGID: "desk:0123456789abcdef", ProjectGID: p},
		readmodel.DeskLinkRow{TaskGID: "local:1", ProjectGID: p}, readmodel.DeskLinkRow{TaskGID: "1302", ProjectGID: "desk:ffffffffffffffff"})
	res, err := s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if res.Links != 1 || res.LinksSkipped != 4 {
		t.Fatalf("restored %+v, want 1 back and 4 skipped", res)
	}
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 1 || links[0].TaskGID != "1302" {
		t.Fatalf("links = %+v", links)
	}
}

// local export writes each project's references (design-tests 14).
func TestDeskExportLinks(t *testing.T) {
	ctx := context.Background()
	s, p, _, week := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1302"}, p, week, desk.ByMCPClient("x"), testNow)
	must(t, err)
	rows, err := s.DeskExport(ctx)
	must(t, err)
	if len(rows.Links) != 1 || rows.Links[0].TaskGID != "1302" || rows.Links[0].SectionGID != week ||
		rows.Links[0].Name != "見積もり" || rows.Links[0].CreatedBy != desk.ByMCPClient("x") || rows.Links[0].ProjectGID != p {
		t.Fatalf("export links = %+v", rows.Links)
	}
}

// Sending a local project takes its references off in the write that makes it sent, by
// system; DeskProjectSentWith keeps them for the send to put them in Asana first
// (design-tests 11).
func TestDeskLinksProjectSent(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskProjectSentWith(ctx, p, "777", true, desk.ByTUI, testNow))
	if n := linkCount(t, s); n != 2 {
		t.Fatalf("kept: %d references, want 2", n)
	}
	off, err := s.DeskDropProjectLinks(ctx, p, []string{"1301"}, desk.ByTUI, testNow)
	must(t, err)
	if len(off) != 1 || off[0].TaskGID != "1301" || linkCount(t, s) != 1 {
		t.Fatalf("dropped %+v, %d left", off, linkCount(t, s))
	}

	s2, p2, _, _ := linkStore(t)
	_, err = s2.DeskLink(ctx, []string{"1301"}, p2, "", desk.ByTUI, testNow)
	must(t, err)
	if _, err := s2.DeskDropProjectLinks(ctx, p2, nil, desk.ByTUI, testNow); err == nil {
		t.Error("dropped the references of a project not sent")
	}
	_, err = s2.DeskClaimProjectSend(ctx, p2, desk.ByTUI, testNow)
	must(t, err)
	must(t, s2.DeskProjectSent(ctx, p2, "778", desk.ByTUI, testNow))
	if n := linkCount(t, s2); n != 0 {
		t.Fatalf("%d references left after the send", n)
	}
	acts, err := s2.DeskActivity(ctx, 0, 100)
	must(t, err)
	found := false
	for _, a := range acts {
		if a.Action == string(desk.ActionUnlinkTask) && a.TargetGID == "1301" {
			found = a.By == desk.BySystem
		}
	}
	if !found {
		t.Errorf("no unlink_task by system: %+v", acts)
	}
}

// The projects a sync fetches for the references: by count, at most max, the others
// counted; one synced for itself (opened) takes no room even with the most references;
// one added for them only is dropped again once nothing needs it, one opened since is not
// (design-tests 9).
func TestReferencedProjects(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{inProject("1401", "a", "9001"), inProject("1402", "b", "9001"),
		inProject("1403", "c", "9002"), inProject("1404", "d", "9003"), inProject("1405", "e", "9003"),
		inProject("1406", "f", "9003"), inProject("1407", "g", "9004")}))
	_, err := s.DeskLink(ctx, []string{"1401", "1402", "1403", "1404", "1405", "1406", "1407"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	must(t, s.SetProjectTaskState(ctx, "9003", readmodel.TasksAll)) // opened before
	got, over, err := s.ReferencedProjects(ctx, 2)
	must(t, err)
	if !slices.Equal(got, []string{"9001", "9002"}) || over != 1 {
		t.Fatalf("projects %v over %d, want [9001 9002] over 1 (9004)", got, over)
	}
	v, err := s.SyncState(ctx, keyLinkProjects)
	must(t, err)
	if v != "9001 9002" {
		t.Fatalf("recorded %q", v)
	}
	// both fetched by a sync; 9002 opened since
	must(t, s.SetProjectTaskState(ctx, "9001", readmodel.TasksAll))
	must(t, s.SetProjectTaskState(ctx, "9002", readmodel.TasksAll))
	must(t, s.SetProjectTasksSynced(ctx, "9001", testNow, "tok"))
	_, err = s.WantProject(ctx, "9002")
	must(t, err)
	// no reference needs them any more: 9004 gets the room
	_, _, err = s.DeskUnlink(ctx, []string{"1401", "1402", "1403"}, "", desk.ByTUI, testNow)
	must(t, err)
	got, over, err = s.ReferencedProjects(ctx, 2)
	must(t, err)
	if !slices.Equal(got, []string{"9004"}) || over != 0 {
		t.Fatalf("projects %v over %d, want [9004]", got, over)
	}
	for g, want := range map[string]string{"9001": "", "9002": readmodel.TasksAll, "9003": readmodel.TasksAll} {
		if st, err := s.ProjectTaskState(ctx, g); err != nil || st != want {
			t.Errorf("state of %s = %q, %v; want %q", g, st, err, want)
		}
	}
	if v, _ := s.SyncState(ctx, keyLinkProjects); v != "9004" {
		t.Errorf("recorded %q, want 9004", v)
	}
	if at, _, err := s.ProjectTasksSynced(ctx, "9001"); err != nil || !at.IsZero() {
		t.Errorf("9001 is not synced any more, but matched Asana's at %v (%v)", at, err)
	}
}

// A restore takes only an Asana gid of digits (at most 32) as a reference's task, and
// only such gids as its projects (design.md 8 章: the file may be edited by hand).
func TestDeskLinksRestoreOnlyAsanaGIDs(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	var kept readmodel.DeskRows
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	kept.Links[0].AsanaProjects = []string{"9001", "abc", "9001", "123456789012345678901234567890123"}
	kept.Links = append(kept.Links,
		readmodel.DeskLinkRow{TaskGID: "abcdef", ProjectGID: p},
		readmodel.DeskLinkRow{TaskGID: "123456789012345678901234567890123", ProjectGID: p})
	res, err := s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if res.Links != 1 || res.LinksSkipped != 2 {
		t.Fatalf("restored %+v, want 1 back and 2 skipped", res)
	}
	_, err = s.db.Exec("DELETE FROM tasks WHERE gid = '1301'")
	must(t, err)
	_, err = s.db.Exec("UPDATE desk_links SET asana_projects = '[]' WHERE task_gid = '1301'")
	must(t, err)
	// a row written before this check: a sync never sends it to Asana
	_, err = s.db.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid) VALUES(?, ?, 'desk:s')", strings.Repeat("a", 33), p)
	must(t, err)
	if got, err := s.MissingReferencedTasks(ctx, 20); err != nil || !slices.Equal(got, []string{"1301"}) {
		t.Errorf("missing = %v, %v", got, err)
	}
}

// The references whose task left the cache are looked for by gid, oldest first; what a
// sync saw of a referenced task is written back (design-tests 9).
func TestReferencedTasksMissingAndRefresh(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	_, err = s.db.Exec("DELETE FROM tasks WHERE gid IN ('1301', '1302')")
	must(t, err)
	must(t, s.ReferencedTasksChecked(ctx, []string{"1301"}, testNow))
	got, err := s.MissingReferencedTasks(ctx, 1)
	must(t, err)
	if !slices.Equal(got, []string{"1302"}) {
		t.Fatalf("missing = %v, want the one never looked for", got)
	}
	// 1302 comes back renamed, in a project
	must(t, s.UpsertTasks(ctx, []model.Task{inProject("1302", "見積もり (改)", "9100")}))
	must(t, s.RefreshReferencedTasks(ctx, map[string]bool{"1302": true}))
	var pj, name string
	must(t, s.db.QueryRow("SELECT asana_projects FROM desk_links WHERE task_gid = '1302'").Scan(&pj))
	must(t, s.db.QueryRow("SELECT name FROM desk_anchors WHERE gid = '1302'").Scan(&name))
	if pj != `["9100"]` || name != "見積もり (改)" {
		t.Errorf("asana_projects %s, name %q", pj, name)
	}
	if got, err := s.MissingReferencedTasks(ctx, 20); err != nil || !slices.Equal(got, []string{"1301"}) {
		t.Errorf("missing = %v, %v", got, err)
	}
}
