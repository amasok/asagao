package store

import (
	"context"
	"errors"
	"fmt"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #313 (design-tests.md 4・7): the limits hold when two stores of the same file add
// at once, and a reference whose task left the cache comes back when the cache has it again.

// twoStores opens the file of s a second time.
func twoStores(t *testing.T, s *Store) *Store {
	t.Helper()
	s2, err := Open(context.Background(), s.Path())
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	return s2
}

// race runs a and b together and returns their errors.
func race(a, b func() error) (error, error) {
	var wg stdsync.WaitGroup
	var ea, eb error
	start := make(chan struct{})
	wg.Add(2)
	go func() { defer wg.Done(); <-start; ea = a() }()
	go func() { defer wg.Done(); <-start; eb = b() }()
	close(start)
	wg.Wait()
	return ea, eb
}

func exactlyOneFull(t *testing.T, what string, ea, eb error) {
	t.Helper()
	full := 0
	for _, e := range []error{ea, eb} {
		switch {
		case e == nil:
		case errors.Is(e, ErrDeskFull):
			full++
		default:
			t.Errorf("%s: unexpected error %v", what, e)
		}
	}
	if full != 1 {
		t.Errorf("%s: %d refused for the limit (errors %v, %v), want exactly 1", what, full, ea, eb)
	}
}

func TestDeskLinkLimitHoldsAcrossStoresTask(t *testing.T) {
	ctx := context.Background()
	s, _, _, _ := linkStore(t)
	s2 := twoStores(t, s)
	for i := range desk.MaxTaskLinks - 1 {
		q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: fmt.Sprintf("p%d", i)}, desk.ByTUI, testNow)
		must(t, err)
		_, err = s.DeskLink(ctx, []string{"1302"}, q, "", desk.ByTUI, testNow)
		must(t, err)
	}
	a, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "b"}, desk.ByTUI, testNow)
	must(t, err)
	ea, eb := race(
		func() error { _, err := s.DeskLink(ctx, []string{"1302"}, a, "", desk.ByTUI, testNow); return err },
		func() error { _, err := s2.DeskLink(ctx, []string{"1302"}, b, "", desk.ByTUI, testNow); return err },
	)
	exactlyOneFull(t, "task limit", ea, eb)
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM desk_links WHERE task_gid = '1302'").Scan(&n))
	if n != desk.MaxTaskLinks {
		t.Errorf("task is listed in %d projects, want %d", n, desk.MaxTaskLinks)
	}
}

func TestDeskLinkLimitHoldsAcrossStoresProject(t *testing.T) {
	ctx := context.Background()
	s, p, first, _ := linkStore(t)
	s2 := twoStores(t, s)
	tx, err := s.db.Begin()
	must(t, err)
	for i := range desk.MaxProjectLinks - 1 {
		_, err := tx.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid, position) VALUES(?, ?, ?, ?)", fmt.Sprintf("9%04d", i), p, first, i+1)
		must(t, err)
	}
	must(t, tx.Commit())
	ea, eb := race(
		func() error { _, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow); return err },
		func() error { _, err := s2.DeskLink(ctx, []string{"1302"}, p, "", desk.ByTUI, testNow); return err },
	)
	exactlyOneFull(t, "project limit", ea, eb)
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM desk_links WHERE project_gid = ?", p).Scan(&n))
	if n != desk.MaxProjectLinks {
		t.Errorf("project holds %d references, want %d", n, desk.MaxProjectLinks)
	}
}

func TestDeskLinkLimitHoldsAcrossStoresTotal(t *testing.T) {
	ctx := context.Background()
	s, p, first, _ := linkStore(t)
	s2 := twoStores(t, s)
	tx, err := s.db.Begin()
	must(t, err)
	for i := range desk.MaxLinks - 1 {
		_, err := tx.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid, position) VALUES(?, ?, ?, ?)",
			fmt.Sprintf("8%05d", i), fmt.Sprintf("desk:other%d", i/500), first, i)
		must(t, err)
	}
	must(t, tx.Commit())
	ea, eb := race(
		func() error { _, err := s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow); return err },
		func() error { _, err := s2.DeskLink(ctx, []string{"1302"}, p, "", desk.ByTUI, testNow); return err },
	)
	exactlyOneFull(t, "total limit", ea, eb)
	if n := linkCount(t, s); n != desk.MaxLinks {
		t.Errorf("%d references in all, want %d", n, desk.MaxLinks)
	}
}

// One call with more tasks than the room left lists none of them past the limit and writes
// nothing (all or none).
func TestDeskLinkOverTheLimitInOneCall(t *testing.T) {
	ctx := context.Background()
	s, p, first, _ := linkStore(t)
	tx, err := s.db.Begin()
	must(t, err)
	for i := range desk.MaxProjectLinks - 1 {
		_, err := tx.Exec("INSERT INTO desk_links(task_gid, project_gid, section_gid, position) VALUES(?, ?, ?, ?)", fmt.Sprintf("9%04d", i), p, first, i+1)
		must(t, err)
	}
	must(t, tx.Commit())
	before := linkCount(t, s)
	if _, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow); !errors.Is(err, ErrDeskFull) {
		t.Fatalf("err = %v, want ErrDeskFull", err)
	}
	if n := linkCount(t, s); n != before {
		t.Errorf("%d links, want %d (none written)", n, before)
	}
}

// A reference whose task is gone from the cache is listed again as a task when a sync puts
// the task back, in the row it had.
func TestDeskLinkMissingComesBack(t *testing.T) {
	ctx := context.Background()
	s, p, _, week := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, week, desk.ByTUI, testNow)
	must(t, err)
	dropFromCache(t, s, "1301")
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 2 || !links[0].Missing || links[1].Missing {
		t.Fatalf("links = %+v", links)
	}
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1301", Name: "新しい名前", Workspace: &model.Ref{GID: "w1"}}}))
	links, err = s.DeskLinksOf(ctx, p)
	must(t, err)
	if len(links) != 2 || links[0].TaskGID != "1301" || links[0].Missing || links[0].SectionGID != week || links[0].Name != "新しい名前" {
		t.Errorf("after the task is back: %+v", links)
	}
	// a missing one cannot be listed anew: it is not in the cache
	dropFromCache(t, s, "1302")
	q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	if _, err := s.DeskLink(ctx, []string{"1302"}, q, "", desk.ByTUI, testNow); err == nil {
		t.Error("a task not in the cache was listed in another project")
	}
}

// A gid given twice is listed once; and an unknown section or project writes nothing.
func TestDeskLinkDuplicatesAndStrangers(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	res, err := s.DeskLink(ctx, []string{"1301", "1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	if len(res.Linked) != 1 || linkCount(t, s) != 1 {
		t.Errorf("result %+v, %d links", res, linkCount(t, s))
	}
	for _, c := range []struct{ project, section string }{{"desk:nope", ""}, {p, "desk:nope"}, {"1400", ""}, {"", ""}} {
		if _, err := s.DeskLink(ctx, []string{"1302"}, c.project, c.section, desk.ByTUI, testNow); err == nil {
			t.Errorf("listed in project %q section %q", c.project, c.section)
		}
	}
	if n := linkCount(t, s); n != 1 {
		t.Errorf("%d links, want 1", n)
	}
}
