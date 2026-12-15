package tui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// sixColumnHarness opens 新居プロジェクト as a board of six sections at width 120 (the board
// is 92 wide beside the sidebar).
func sixColumnHarness(t *testing.T) (*harness, *store.Store) {
	t.Helper()
	st := fixtureStore(t)
	secs := []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"},
		{GID: "s5", Name: "列C"}, {GID: "s6", Name: "列D"}, {GID: "s7", Name: "列E"}, {GID: "s8", Name: "列F"}}
	if err := st.ReplaceSections(context.Background(), "p1", secs); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.key("v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.focus = paneList
	if n := len(h.m.boardColumns()); n != 6 {
		t.Fatalf("board has %d columns, want 6", n)
	}
	return h, st
}

// shownColumns counts the columns the board draws (by their titles on the screen).
func shownColumns(h *harness) int {
	n := 0
	s := h.screen()
	for _, c := range h.m.boardColumns() {
		if strings.Contains(s, c.Name+" (") {
			n++
		}
	}
	return n
}

func savedLayout(t *testing.T, st *store.Store) map[string]any {
	t.Helper()
	raw, err := st.LayoutState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatalf("layout %q: %v", raw, err)
		}
	}
	return v
}

// boardColW is the least column width the board draws with now.
func boardColW(h *harness) int { return h.m.boardColumnWidth(h.m.boardWidth()) }

// { / } step the board's column width: automatic (24, 3 columns in 92) at first, 16 after
// { { (5: { moves from 26, the step nearest 24), 44 after } } (2); at either end they stay;
// the width is saved and restored.
func TestBoardColumnWidthKeys(t *testing.T) {
	h, st := sixColumnHarness(t)
	if got := shownColumns(h); got != 3 {
		t.Fatalf("default: %d columns, want 3:\n%s", got, h.screen())
	}
	col := h.m.board.col
	h.key("{", "{")
	if got := shownColumns(h); got != 5 || boardColW(h) != 16 {
		t.Fatalf("{ {: %d columns (width %d), want 5 (16):\n%s", got, boardColW(h), h.screen())
	}
	if h.m.board.col != col {
		t.Fatalf("{ moved the selected column: %d -> %d", col, h.m.board.col)
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(16) {
		t.Fatalf("saved board_column %v, want 16", v)
	}
	h.key("{") // the narrowest: stays
	if boardColW(h) != 16 || shownColumns(h) != 5 {
		t.Fatalf("{ at the narrowest: width %d", boardColW(h))
	}
	h.key("}", "}", "}", "}")
	if got := shownColumns(h); got != 2 || boardColW(h) != 44 {
		t.Fatalf("back to 44: %d columns (width %d), want 2:\n%s", got, boardColW(h), h.screen())
	}
	h.key("}", "}", "}") // 60, then stays
	if boardColW(h) != 60 || shownColumns(h) != 1 {
		t.Fatalf("} at the widest: width %d, %d columns", boardColW(h), shownColumns(h))
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(60) {
		t.Fatalf("saved board_column %v, want 60", v)
	}

	// 26 is a step like the others once chosen: it is remembered
	h.key("{", "{", "{")
	if boardColW(h) != 26 || h.m.boardColumnAuto() {
		t.Fatalf("width %d (auto %v), want the step 26", boardColW(h), h.m.boardColumnAuto())
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(26) {
		t.Fatalf("saved board_column %v, want 26", v)
	}
	// back to automatic (colW 0): the JSON leaves it out
	h.m.board.colW = 0
	h.key(">")
	if _, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("the automatic width should not be written: %v", savedLayout(t, st))
	}
}

// The width is restored when the app starts again.
func TestBoardColumnWidthRemembered(t *testing.T) {
	h, st := sixColumnHarness(t)
	h.key("}")
	h2 := projectHarness(t, st, nil)
	if boardColW(h2) != 34 {
		t.Fatalf("restored width %d, want 34", boardColW(h2))
	}
}

// applyLayout takes a step's width; any other (0, 25, 999) leaves it automatic.
func TestApplyLayoutBoardColumn(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.m.applyLayout(layoutLoadedMsg{BoardColumn: 34})
	if boardColW(h) != 34 {
		t.Fatalf("board_column 34: width %d", boardColW(h))
	}
	for _, v := range []int{0, 25, 999, -16} {
		h.m.board.colW = 0
		h.m.applyLayout(layoutLoadedMsg{BoardColumn: v})
		if !h.m.boardColumnAuto() || h.m.boardColumnWidth(92) != 24 || h.m.boardColumnWidth(200) != 50 {
			t.Errorf("board_column %d: width %d / %d, want automatic 24 / 50", v, h.m.boardColumnWidth(92), h.m.boardColumnWidth(200))
		}
	}
	// a width not among the steps (set some other way) still draws automatically
	h.m.board.colW = 25
	if h.m.boardColumnWidth(120) != 30 {
		t.Errorf("colW 25: width %d, want automatic 30", h.m.boardColumnWidth(120))
	}
	// a chosen step wins over the automatic width at any board width
	h.m.board.colW = 44
	for _, w := range []int{47, 92, 200} {
		if got := h.m.boardColumnWidth(w); got != 44 {
			t.Errorf("colW 44 at %d: width %d", w, got)
		}
	}
}

// autoBoardColumn: at most 4 columns, none narrower than 24 (design 6).
func TestAutoBoardColumnColumns(t *testing.T) {
	h, _ := sixColumnHarness(t)
	h.m.hideSidebar = true // the board takes the whole terminal
	for _, c := range []struct{ w, cols int }{
		{47, 1}, {48, 2}, {71, 2}, {72, 3}, {95, 3}, {96, 4}, {120, 4}, {200, 4},
	} {
		h.send(tea.WindowSizeMsg{Width: c.w, Height: 30})
		if bw := h.m.boardWidth(); bw != c.w {
			t.Fatalf("w%d: board width %d", c.w, bw)
		}
		if got := shownColumns(h); got != c.cols {
			t.Errorf("w%d: %d columns, want %d:\n%s", c.w, got, c.cols, h.screen())
		}
	}
	// 92 beside the sidebar (terminal 120): 3 columns
	h.m.hideSidebar = false
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	if bw := h.m.boardWidth(); bw != 92 {
		t.Fatalf("board width beside the sidebar %d, want 92", bw)
	}
	if got := shownColumns(h); got != 3 {
		t.Errorf("92: %d columns, want 3", got)
	}
}

// { / } from the automatic width move a step from the one nearest to it (the smaller on a
// tie): 92 (auto 24, nearest 26) -> { 20 / } 34; 120 (auto 30, nearest 26) -> } 34.
func TestAutoBoardColumnStep(t *testing.T) {
	for _, c := range []struct {
		termW int
		hide  bool
		key   string
		want  int
	}{
		{120, false, "{", 20}, // board 92
		{120, false, "}", 34},
		{120, true, "}", 34}, // board 120
		{120, true, "{", 20},
		{200, true, "}", 60}, // auto 50, nearest 44 -> 60
		{200, true, "{", 34},
		{40, true, "{", 20}, // auto 24, nearest 26
	} {
		h, _ := sixColumnHarness(t)
		h.m.hideSidebar = c.hide
		h.send(tea.WindowSizeMsg{Width: c.termW, Height: 30})
		h.key(c.key)
		if h.m.board.colW != c.want {
			t.Errorf("w%d hide %v %s: step %d, want %d", c.termW, c.hide, c.key, h.m.board.colW, c.want)
		}
	}
	// a tie takes the smaller step: 30 is as near 26 as 34
	if got := nearestBoardColumn(30); got != 26 {
		t.Errorf("nearest to 30: %d, want 26", got)
	}
	if got := nearestBoardColumn(39); got != 34 {
		t.Errorf("nearest to 39: %d, want 34", got)
	}
}

// ? on the board lists { / }.
func TestBoardNavHelpColumnWidth(t *testing.T) {
	h, _ := sixColumnHarness(t)
	if !slices.ContainsFunc(h.m.navHelp(), func(r [2]string) bool { return r[0] == "{ / }" && r[1] == tNavColumnWidth.In(h.m.lang) }) {
		t.Fatalf("navHelp on the board: %v", h.m.navHelp())
	}
}
