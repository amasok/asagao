package tui

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Fixes after the TUI's review of the local-only desk (Issue #99).

// A local project is grouped by its sections only: | offers セクション alone, a grouping
// stored for it (from before) is read as sections, and m moves to a section (not the
// assignee, which a local task cannot have).
func TestDeskGroupsBySectionsOnly(t *testing.T) {
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	ctx := context.Background()
	h := deskHarness(t, st, 160, 40)
	if err := h.m.deps.App.ViewState().SetGroupBy(ctx, memo, app.Grouping{Kind: app.GroupByAssignee}.Stored()); err != nil {
		t.Fatal(err)
	}
	h.openDeskProject("作業メモ")
	if g := h.m.list.grouping; g.Kind != groupSection {
		t.Errorf("a local project is grouped by %+v", g)
	}
	h.key("|")
	if p := h.m.picker; p == nil || p.kind != pickGroupBy || len(p.items) != 1 || p.items[0].label != "セクション" {
		t.Fatalf("| on a local project: %+v (%q)", p, h.m.status)
	}
	h.key("esc")
	h.selectTaskNamed("来週の発表")
	h.key("m")
	if p := h.m.picker; p == nil || p.kind != pickSection {
		t.Errorf("m on a local project: %+v (%q)", p, h.m.status)
	}
}
