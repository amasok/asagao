package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// DeskMoveLink moves a reference between the sections and never lists a task (Issue #313).
func TestDeskMoveLink(t *testing.T) {
	ctx := context.Background()
	s, p, first, week := linkStore(t)
	moves := func() int {
		acts, err := s.DeskActivity(ctx, 0, 100)
		must(t, err)
		return len(slices.DeleteFunc(acts, func(a readmodel.DeskActivity) bool { return a.Action != string(desk.ActionMoveLink) }))
	}
	if moved, err := s.DeskMoveLink(ctx, "1301", p, week, desk.ByTUI, testNow); moved || !errors.Is(err, readmodel.ErrNotLinked) {
		t.Fatalf("not listed: %v, %v", moved, err)
	}
	if n := linkCount(t, s); n != 0 {
		t.Fatalf("a move listed the task (%d links)", n)
	}
	_, err := s.DeskLink(ctx, []string{"1301"}, p, first, desk.ByTUI, testNow)
	must(t, err)
	moved, err := s.DeskMoveLink(ctx, "1301", p, week, desk.ByTUI, testNow)
	must(t, err)
	links, err := s.DeskLinksOf(ctx, p)
	must(t, err)
	if !moved || len(links) != 1 || links[0].SectionGID != week || moves() != 1 {
		t.Fatalf("moved %v, links %+v, %d activity rows", moved, links, moves())
	}
	if moved, err = s.DeskMoveLink(ctx, "1301", p, week, desk.ByTUI, testNow); moved || err != nil || moves() != 1 {
		t.Errorf("already there: %v, %v, %d activity rows", moved, err, moves())
	}
	// a section of another project
	q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	other, err := s.firstSectionOf(ctx, q)
	must(t, err)
	if moved, err = s.DeskMoveLink(ctx, "1301", p, other, desk.ByTUI, testNow); moved || !errors.Is(err, ErrNotFound) {
		t.Errorf("another project's section: %v, %v", moved, err)
	}
	// one gone from the cache still moves
	dropFromCache(t, s, "1301")
	if moved, err = s.DeskMoveLink(ctx, "1301", p, first, desk.ByTUI, testNow); !moved || err != nil {
		t.Errorf("a missing reference: %v, %v", moved, err)
	}
}
