package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #313: Asana tasks listed in local projects by reference (design-tests.md 1〜4・7・13).

// linkStore is a store with Asana tasks 1301 and 1302 in the cache and a local project with
// two sections; it returns the project and its sections.
func linkStore(t *testing.T) (*Store, string, string, string) {
	t.Helper()
	ctx := context.Background()
	s := openDeskStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{
		{GID: "1301", Name: "API 仕様の\nレビュー", Workspace: &model.Ref{GID: "w1"}},
		{GID: "1302", Name: "見積もり", Workspace: &model.Ref{GID: "w1"}},
	}))
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "窓口"}, desk.ByTUI, testNow)
	must(t, err)
	first, err := s.firstSectionOf(ctx, p)
	must(t, err)
	week, err := s.DeskCreateSection(ctx, p, "今週", model.Position{}, desk.ByTUI, testNow)
	must(t, err)
	return s, p, first, week
}

func (s *Store) firstSectionOf(ctx context.Context, p string) (string, error) {
	var g string
	err := s.db.QueryRowContext(ctx, "SELECT gid FROM desk_sections WHERE project_gid = ? ORDER BY position LIMIT 1", p).Scan(&g)
	return g, err
}

func linkCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM desk_links").Scan(&n))
	return n
}

func TestDeskLinkListsAnAsanaTask(t *testing.T) {
	ctx := context.Background()
	s, p, first, _ := linkStore(t)
	agent := desk.ByMCPClient("claude-code")
	res, err := s.DeskLink(ctx, []string{"1301"}, p, "", agent, testNow)
	must(t, err)
	if !slices.Equal(res.Linked, []string{"1301"}) || res.SectionGID != first || res.ProjectName != "窓口" {
		t.Fatalf("result = %+v", res)
	}
	if n := linkCount(t, s); n != 1 {
		t.Errorf("%d links, want 1", n)
	}
	ops, err := s.PendingOps(ctx)
	must(t, err)
	if len(ops) != 0 {
		t.Errorf("the outbox has %d ops, want none", len(ops))
	}
	var name string
	must(t, s.db.QueryRow("SELECT name FROM desk_anchors WHERE gid = '1301'").Scan(&name))
	if name != "API 仕様の レビュー" {
		t.Errorf("anchor name %q", name)
	}
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 1 || links[0].TaskGID != "1301" || links[0].SectionGID != first || links[0].CreatedBy != agent || links[0].Missing {
		t.Fatalf("links = %+v", links)
	}
	refs, err := s.DeskLinkedProjectsOf(ctx, "1301")
	must(t, err)
	if len(refs) != 1 || refs[0].GID != p || refs[0].Name != "窓口" || refs[0].SectionGID != first {
		t.Errorf("linked projects = %+v", refs)
	}
	// the activity (design-tests 13)
	acts, err := s.DeskActivity(ctx, 0, 100)
	must(t, err)
	var got *readmodel.DeskActivity
	for i := range acts {
		if acts[i].Action == string(desk.ActionLinkTask) {
			got = &acts[i]
		}
	}
	if got == nil || got.TargetGID != "1301" || got.ProjectGID != p || !slices.Equal(got.ProjectGIDs, []string{p}) || got.By != agent {
		t.Errorf("link activity = %+v", got)
	}
}

func TestDeskLinkRefuses(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1309", Name: "消す", Workspace: &model.Ref{GID: "w1"}}}))
	_, err := s.DeleteTaskLocal(ctx, "1309", testNow)
	must(t, err)
	for _, g := range []string{"desk:abc", "local:x", "gh:PVTI_1", "9999", "1309"} {
		if _, err := s.DeskLink(ctx, []string{"1301", g}, p, "", desk.ByTUI, testNow); err == nil {
			t.Errorf("%s was listed", g)
		}
	}
	if n := linkCount(t, s); n != 0 {
		t.Errorf("%d links written, want none (all or none)", n)
	}
	// a project sent (or being sent) to Asana takes none
	for _, state := range []string{"sending", "done"} {
		execT(t, s, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, created_at, updated_at)
			VALUES('sent', 'desk', ?, 'asana', '1400', ?, ?, ?, ?)`, p, state, deskTime(testNow), deskTime(testNow), deskTime(testNow))
		if _, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow); err == nil {
			t.Errorf("listed in a project %s to Asana", state)
		}
		execT(t, s, "DELETE FROM item_links WHERE src_id = ?", p)
	}
	if n := linkCount(t, s); n != 0 {
		t.Errorf("%d links written, want none", n)
	}
}

func TestDeskLinkTwice(t *testing.T) {
	ctx := context.Background()
	s, p, first, week := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	// again without a section: nothing moves
	res, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	if !slices.Equal(res.Unchanged, []string{"1301"}) || len(res.Linked)+len(res.Moved) != 0 {
		t.Errorf("again: %+v", res)
	}
	// with another section: it moves there (the end of it)
	res, err = s.DeskLink(ctx, []string{"1301"}, p, week, desk.ByTUI, testNow)
	must(t, err)
	if !slices.Equal(res.Moved, []string{"1301"}) {
		t.Errorf("moved: %+v", res)
	}
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 2 || links[0].TaskGID != "1302" || links[0].SectionGID != first || links[1].TaskGID != "1301" || links[1].SectionGID != week {
		t.Errorf("links = %+v", links)
	}
	// another project lists it too
	q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskLink(ctx, []string{"1301"}, q, "", desk.ByTUI, testNow)
	must(t, err)
	refs, err := s.DeskLinkedProjectsOf(ctx, "1301")
	must(t, err)
	if len(refs) != 2 {
		t.Errorf("linked projects = %+v", refs)
	}
	acts, err := s.DeskActivity(ctx, 0, 100)
	must(t, err)
	if !slices.ContainsFunc(acts, func(a readmodel.DeskActivity) bool {
		return a.Action == string(desk.ActionMoveLink) && a.TargetGID == "1301"
	}) {
		t.Error("no move_link activity")
	}
	// unlink from one project, then from all
	removed, none, err := s.DeskUnlink(ctx, []string{"1301", "1302", "1309"}, q, desk.ByTUI, testNow)
	must(t, err)
	if len(removed) != 1 || removed[0].ProjectGID != q || !slices.Equal(none, []string{"1302", "1309"}) {
		t.Errorf("unlink from q: removed %+v, not linked %v", removed, none)
	}
	removed, _, err = s.DeskUnlink(ctx, []string{"1301", "1302"}, "", desk.ByTUI, testNow)
	must(t, err)
	if len(removed) != 2 || linkCount(t, s) != 0 {
		t.Errorf("unlink from all: removed %+v, %d left", removed, linkCount(t, s))
	}
	acts, err = s.DeskActivity(ctx, 0, 100)
	must(t, err)
	n := 0
	for _, a := range acts {
		if a.Action == string(desk.ActionUnlinkTask) {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d unlink_task rows, want 3", n)
	}
}

func TestDeskLinkLimits(t *testing.T) {
	ctx := context.Background()
	s, p, first, _ := linkStore(t)
	// the task's limit: MaxTaskLinks local projects
	for i := range desk.MaxTaskLinks {
		q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: fmt.Sprintf("p%d", i)}, desk.ByTUI, testNow)
		must(t, err)
		_, err = s.DeskLink(ctx, []string{"1302"}, q, "", desk.ByTUI, testNow)
		must(t, err)
	}
	if _, err := s.DeskLink(ctx, []string{"1302"}, p, "", desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("the %dth project: %v, want ErrDeskFull", desk.MaxTaskLinks+1, err)
	}
	// the project's limit: MaxProjectLinks
	tx, err := s.db.Begin()
	must(t, err)
	for i := range desk.MaxProjectLinks {
		_, err := tx.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid, position) VALUES(?, ?, ?, ?)", fmt.Sprintf("9%04d", i), p, first, i+1)
		must(t, err)
	}
	must(t, tx.Commit())
	if _, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Errorf("the %dth reference: %v, want ErrDeskFull", desk.MaxProjectLinks+1, err)
	}
}

func TestDeskLinkMissing(t *testing.T) {
	ctx := context.Background()
	s, p, _, week := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	dropFromCache(t, s, "1301")
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 1 || !links[0].Missing || links[0].Name != "API 仕様の レビュー" {
		t.Fatalf("links = %+v", links)
	}
	// still moved and taken off
	if _, err := s.DeskLink(ctx, []string{"1301"}, p, week, desk.ByTUI, testNow); err != nil {
		t.Errorf("move a missing reference: %v", err)
	}
	removed, _, err := s.DeskUnlink(ctx, []string{"1301"}, p, desk.ByTUI, testNow)
	must(t, err)
	if len(removed) != 1 {
		t.Errorf("removed %+v", removed)
	}
}
