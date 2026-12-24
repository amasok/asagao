package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func boardFits(t *testing.T, h *harness, where string) {
	t.Helper()
	for i, line := range strings.Split(h.screen(), "\n") {
		if w := ansi.StringWidth(line); w > h.m.width {
			t.Fatalf("%s: line %d is %d wide, terminal %d: %q", where, i, w, h.m.width, line)
		}
	}
}

// The last column stays selected and on screen through every width, and no line is wider
// than the terminal (also at the narrowest step with many columns, and on a narrow terminal).
func TestBoardColumnWidthRightEdgeStaysOnScreen(t *testing.T) {
	for _, width := range []int{120, 60, 40, 30} {
		h, _ := sixColumnHarness(t)
		h.send(tea.WindowSizeMsg{Width: width, Height: 30})
		h.key("$")
		last := len(h.m.boardColumns()) - 1
		if h.m.board.col != last {
			t.Fatalf("w%d: $ selected %d, want %d", width, h.m.board.col, last)
		}
		steps := []string{"{", "{", "{", "{", "}", "}", "}", "}", "}", "}", "}", "{", "{", "{", "{", "{", "{", "{"}
		for i, k := range steps {
			h.key(k)
			where := k
			if h.m.board.col != last {
				t.Fatalf("w%d step %d %s: selected column %d, want %d", width, i, where, h.m.board.col, last)
			}
			if !columnShown(h, last) {
				t.Fatalf("w%d step %d %s (colW %d): selected column not on screen:\n%s", width, i, where, boardColW(h), h.screen())
			}
			boardFits(t, h, where)
			if n := shownColumns(h); n < 1 || n > 6 {
				t.Fatalf("w%d: %d columns shown", width, n)
			}
		}
	}
}

// Shown columns = board width / step, within 1..number of columns, for every step.
func TestBoardColumnWidthCountPerStep(t *testing.T) {
	h, _ := sixColumnHarness(t)
	for i := 0; i < 3; i++ {
		h.key("{")
	}
	want := map[int]int{16: 6, 20: 6, 26: 4, 34: 3, 44: 2, 60: 2}
	for _, w := range boardColumnWidths {
		for boardColW(h) < w {
			h.key("}")
		}
		if got := shownColumns(h); got != want[w] {
			t.Errorf("step %d: %d columns, want %d", w, got, want[w])
		}
	}
}

// A key bound in [keys] to { wins over the board's width step (design 5).
func TestBoardColumnWidthKeyBindingWins(t *testing.T) {
	h, st := sixColumnHarness(t)
	h.m.deps.KeyBindings = map[string][]string{"add_task": {"{"}}
	h.key("{")
	if !h.m.boardColumnAuto() {
		t.Fatalf("{ bound to add_task still changed the width: %d", boardColW(h))
	}
	if _, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("width saved: %v", savedLayout(t, st))
	}
	h.key("esc") // add_task opened its input
	// } is not bound: still steps
	h.key("}")
	if boardColW(h) != 34 {
		t.Fatalf("} did not step: %d", boardColW(h))
	}
}

// { / } in the list and the timeline leave the board's width and the layout alone; the
// timeline keeps its own day width.
func TestBoardColumnWidthNotInListOrTimeline(t *testing.T) {
	tst := timelineStore(t)
	h := projectHarness(t, tst, nil)
	h.key("{", "}", "{")
	if h.m.board.colW != 0 {
		t.Fatalf("list { changed the board width: %d", h.m.board.colW)
	}
	h.key("v", "v", "v", "v")
	if !h.m.timelineActive() {
		t.Fatal("timeline not active")
	}
	h.key("{", "{")
	if h.m.tl.dayW != tlMaxDayW-1 {
		t.Fatalf("timeline { { : day width %d", h.m.tl.dayW)
	}
	h.key("}")
	if h.m.tl.dayW != tlMaxDayW {
		t.Fatalf("timeline } : day width %d", h.m.tl.dayW)
	}
	if h.m.board.colW != 0 {
		t.Fatalf("timeline changed the board width: %d", h.m.board.colW)
	}
	if v := savedLayout(t, tst); v != nil {
		if _, ok := v["board_column"]; ok {
			t.Fatalf("timeline wrote board_column: %v", v)
		}
	}
}

// The other layout items survive { / } and the other way around.
func TestBoardColumnWidthKeepsOtherLayout(t *testing.T) {
	h, st := sixColumnHarness(t)
	h.m.desk.seen = 12345
	h.m.detailRatio = 60
	h.m.hideSidebar = true
	h.key("}")
	v := savedLayout(t, st)
	if v["board_column"] != float64(34) || v["detail_ratio"] != float64(60) || v["hide_sidebar"] != true || v["desk_seen"] != float64(12345) {
		t.Fatalf("saved layout %v", v)
	}
	// the other direction: layout keys keep the width
	h.key("v", "1", "{") // (the list's: the detail's width)
	v = savedLayout(t, st)
	if v["board_column"] != float64(34) {
		t.Fatalf("< lost board_column: %v", v)
	}
	if v["hide_sidebar"] != true || v["detail_ratio"] != float64(50) {
		t.Fatalf("< lost layout items: %v", v)
	}
	// restoring all together
	h2 := projectHarness(t, st, nil)
	if boardColW(h2) != 34 || h2.m.detailRatio != 50 || h2.m.desk.seen != 12345 {
		t.Fatalf("restored: width %d ratio %d seen %d", boardColW(h2), h2.m.detailRatio, h2.m.desk.seen)
	}
}

// An unknown saved value is ignored on load and not kept on the next save.
func TestBoardColumnWidthBadSavedValue(t *testing.T) {
	st := fixtureStore(t)
	if err := st.SetLayoutState(t.Context(), `{"board_column":25,"detail_ratio":50}`); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	if !h.m.boardColumnAuto() || h.m.board.colW != 0 {
		t.Fatalf("width %d (colW %d)", boardColW(h), h.m.board.colW)
	}
	h.key("}")
	if _, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("bad value kept: %v", savedLayout(t, st))
	}
}

// The GitHub Project's board (the same drawing) steps too, and saves the same width.
func TestBoardColumnWidthGitHubProject(t *testing.T) {
	h, st, _ := newGitHubHarness(t, 180, 40)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("GitHub board not active")
	}
	// the board is 180 wide: automatic 45, nearest step 44, so } is 60
	h.key("}")
	if boardColW(h) != 60 {
		t.Fatalf("} on a GitHub board: %d", boardColW(h))
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(60) {
		t.Fatalf("saved %v", v)
	}
	h.key("{", "{")
	if boardColW(h) != 34 {
		t.Fatalf("{ {: %d", boardColW(h))
	}
	boardFits(t, h, "github")
	if !slices.ContainsFunc(h.m.navHelp(), func(r [2]string) bool { return r[0] == "{ / }" }) {
		t.Fatalf("no { / } in ? of the GitHub board: %v", h.m.navHelp())
	}
}
