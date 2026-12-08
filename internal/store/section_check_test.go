package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
)

// CheckDeleteSection answers what DeleteSectionLocal would (Issue #216): a section not
// there, one with a task (a task whose delete is queued does not count), the last one,
// and one that can go, and writes nothing.
func TestCheckDeleteSection(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.ReplaceSections(ctx, "p2", []asana.Section{{GID: "s9", Name: "ひとつ"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckDeleteSection(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: err = %v", err)
	}
	_, err := s.CheckDeleteSection(ctx, "s1")
	if !errors.Is(err, ErrSectionNotEmpty) || !strings.Contains(i18n.Message(i18n.En, err), `section "家具" (1 task)`) {
		t.Errorf("s1 with t1: err = %v", err)
	}
	if _, err := s.CheckDeleteSection(ctx, "s9"); !errors.Is(err, ErrLastSection) {
		t.Errorf("last: err = %v", err)
	}
	// t1's delete is queued: s1 counts as empty, as the delete counts it.
	if _, err := s.DeleteTaskLocal(ctx, "t1", testNow); err != nil {
		t.Fatal(err)
	}
	ops, err := s.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := s.CheckDeleteSection(ctx, "s1")
	if err != nil || sec.GID != "s1" || sec.Name != "家具" || sec.ProjectGID != "p1" || sec.Project != "[家族]新居プロジェクト" {
		t.Fatalf("s1 = %+v, %v", sec, err)
	}
	if after, _ := s.ListOps(ctx); len(after) != len(ops) {
		t.Errorf("the check queued %d changes", len(after)-len(ops))
	}
	if name, err := s.SectionName(ctx, "s1"); err != nil || name != "家具" {
		t.Errorf("s1 after the check: %q, %v", name, err)
	}
	// The delete agrees.
	if err := s.DeleteSectionLocal(ctx, "s9", testNow); !errors.Is(err, ErrLastSection) {
		t.Errorf("delete last: err = %v", err)
	}
	if err := s.DeleteSectionLocal(ctx, "s1", testNow); err != nil {
		t.Errorf("delete s1: %v", err)
	}
}
