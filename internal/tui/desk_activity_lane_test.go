package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #315 in the TUI (openspec/changes/activity-lane design.md 10 章の 1): the writes made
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
