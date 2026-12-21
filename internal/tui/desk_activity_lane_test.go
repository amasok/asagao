package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
)

// 10 章の 1: a local task deleted with the keys (the real path through m.ctx) is a row of
// the TUI's lane; a TUI without a lane writes none.
func TestTUIKeyWriteCarriesItsLane(t *testing.T) {
	for _, lane := range []string{"prj-a", ""} {
		st := fixtureStore(t)
		deskNotes(t, st)
		d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lane: lane})
		d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
		testStores.Store(d.App, st)
		h := &harness{t: t, m: New(context.Background(), d)}
		h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
		h.run(h.m.Init())
		h.openDeskProject("作業メモ")
		h.selectTaskNamed("来週の発表")
		h.key(" ", "Z")
		h.choose("消す")
		acts, err := st.DeskActivity(context.Background(), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, a := range acts {
			if a.Action == string(desk.ActionDeleteTask) {
				found = true
				if a.By != desk.ByTUI || a.Lane != lane {
					t.Errorf("lane %q: row = %+v", lane, a)
				}
			}
		}
		if !found {
			t.Fatalf("lane %q: no delete row (status %q): %+v", lane, h.m.status, acts)
		}
	}
}

// Issue #315 in the TUI (openspec/changes/archive/2026-12-22-activity-lane design.md 10 章の 1): the writes made
// under the TUI's context carry its lane (--lane, "" when not well formed).
func TestTUIContextCarriesItsLane(t *testing.T) {
	for _, c := range []struct{ lane, want string }{{"prj-a", "prj-a"}, {"", ""}, {"../x", ""}} {
		st := fixtureStore(t)
		h := laneHarness(t, st, c.lane)
		if got := desk.LaneFrom(h.m.ctx); got != c.want {
			t.Fatalf("lane %q: ctx has %q", c.lane, got)
		}
		if _, err := st.DeskAddComment(h.m.ctx, "t1", "メモ", desk.ByTUI, testNow); err != nil {
			t.Fatal(err)
		}
		acts, err := st.DeskActivity(h.m.ctx, 0, 1)
		if err != nil || len(acts) != 1 || acts[0].Lane != c.want || acts[0].By != desk.ByTUI {
			t.Fatalf("lane %q: rows %+v, %v", c.lane, acts, err)
		}
	}
}
