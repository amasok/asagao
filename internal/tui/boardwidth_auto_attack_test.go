package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// autoStepAt sets up the six-column board at a terminal width (sidebar hidden or not),
// presses key and returns the step chosen (0: still automatic).
func autoStepAt(t *testing.T, termW int, hide bool, key string) int {
	t.Helper()
	h, _ := sixColumnHarness(t)
	h.m.hideSidebar = hide
	h.send(tea.WindowSizeMsg{Width: termW, Height: 30})
	h.key(key)
	return h.m.board.colW
}

// autoBoardColumn at every width: max(24, w/4), and the number of columns is
// clamp(w/min, 1, count) (design 6), including the edges of each count.
func TestAutoBoardColumnFormulaEdges(t *testing.T) {
	t.Parallel()
	for w := 0; w <= 400; w++ {
		want := w / 4
		if want < 24 {
			want = 24
		}
		if got := autoBoardColumn(w); got != want {
			t.Fatalf("autoBoardColumn(%d) = %d, want %d", w, got, want)
		}
		if got := autoBoardColumn(w); got <= 0 {
			t.Fatalf("autoBoardColumn(%d) = %d: not positive", w, got)
		}
	}
	// the count the drawing uses never exceeds 4 and never reaches 0 (a divide by zero or an
	// empty board), with six columns to show
	m := &Model{}
	for w := 1; w <= 400; w++ {
		if n := m.boardVisibleColumns(w, 6); n < 1 || n > 4 {
			t.Fatalf("w%d: %d columns, want 1..4", w, n)
		}
	}
}

// nearestBoardColumn at every column width: the closest step, the smaller on a tie.
func TestNearestBoardColumnTable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want int }{
		{0, 16}, {16, 16}, {18, 16}, {19, 20}, {23, 20}, {24, 26}, {26, 26},
		{30, 26}, {31, 34}, {34, 34}, {39, 34}, {40, 44}, {44, 44},
		{52, 44}, {53, 60}, {60, 60}, {100, 60}, {1000, 60},
	} {
		if got := nearestBoardColumn(c.in); got != c.want {
			t.Errorf("nearestBoardColumn(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

// The first { / } from automatic across the boardWidth boundaries (sidebar shown: the board
// is the terminal less 28; narrow terminals (< 100) give the whole width).
func TestAutoBoardColumnStepAcrossWidths(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		termW int
		hide  bool
		left  int
		right int
	}{
		{99, false, 20, 34},  // narrow: board 99, auto 24 -> nearest 26
		{100, false, 20, 34}, // not narrow: board 100, auto 25 -> 26
		{128, false, 26, 44}, // board 128, auto 32 -> 34
		{128, true, 26, 44},
		{160, true, 34, 60}, // auto 40 -> 44 (40-34=6 > 4)
		{176, true, 34, 60}, // auto 44 -> 44
		{212, true, 44, 0},  // auto 53 -> 60: { goes to 44, } stays
		{240, true, 44, 0},  // auto 60 -> 60: } stays
		{400, true, 44, 0},  // auto 100 -> 60: } stays
	} {
		if got := autoStepAt(t, c.termW, c.hide, "{"); got != c.left {
			t.Errorf("w%d hide %v {: colW %d, want %d", c.termW, c.hide, got, c.left)
		}
		if got := autoStepAt(t, c.termW, c.hide, "}"); got != c.right {
			t.Errorf("w%d hide %v }: colW %d, want %d", c.termW, c.hide, got, c.right)
		}
	}
}

// At the widest end an automatic board stays automatic on } and writes nothing.
func TestAutoBoardColumnWidestEndWritesNothing(t *testing.T) {
	t.Parallel()
	h, st := sixColumnHarness(t)
	h.m.hideSidebar = true
	h.send(tea.WindowSizeMsg{Width: 300, Height: 30})
	h.key("}", "}")
	if !h.m.boardColumnAuto() {
		t.Fatalf("} at the widest changed the width: colW %d", h.m.board.colW)
	}
	if v, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("board_column written for a no-op: %v", v)
	}
}

// Hiding or showing the sidebar changes the board's width, and the next { starts from the
// new automatic width. Once a step is chosen, resizing or toggling the sidebar leaves it.
func TestAutoBoardColumnFollowsSidebarToggle(t *testing.T) {
	t.Parallel()
	h, _ := sixColumnHarness(t)
	h.send(tea.WindowSizeMsg{Width: 128, Height: 30})
	h.m.focus = paneSidebar // (it is drawn beside the board while it has the keys)
	if bw := h.m.boardWidth(); bw != 100 {
		t.Fatalf("board width %d, want 100", bw)
	}
	h.m.focus = paneList
	if bw := h.m.boardWidth(); bw != 128 {
		t.Fatalf("board width %d, want 128", bw)
	}
	if got := shownColumns(h); got != 4 {
		t.Fatalf("128 wide: %d columns, want 4", got)
	}
	h.key("{") // auto 32 -> nearest 34 -> 26
	if h.m.board.colW != 26 {
		t.Fatalf("{ with the sidebar hidden: colW %d, want 26", h.m.board.colW)
	}
	// a chosen step stays through the toggle and a resize
	h.m.hideSidebar = false
	h.send(tea.WindowSizeMsg{Width: 90, Height: 30})
	if h.m.board.colW != 26 || h.m.boardColumnAuto() {
		t.Fatalf("a resize dropped the chosen step: colW %d", h.m.board.colW)
	}
}

// The automatic count follows the terminal as it is resized, sidebar shown.
func TestAutoBoardColumnResizeWithSidebar(t *testing.T) {
	t.Parallel()
	h, _ := sixColumnHarness(t)
	for _, c := range []struct{ termW, boardW, cols int }{
		{99, 99, 4}, {100, 100, 4}, {123, 123, 4}, {124, 124, 4}, {75, 75, 3}, {60, 60, 2}, {47, 47, 1}, {30, 30, 1},
	} {
		h.send(tea.WindowSizeMsg{Width: c.termW, Height: 30})
		if bw := h.m.boardWidth(); bw != c.boardW {
			t.Fatalf("term %d: board width %d, want %d", c.termW, bw, c.boardW)
		}
		if got := shownColumns(h); got != c.cols {
			t.Errorf("term %d: %d columns, want %d:\n%s", c.termW, got, c.cols, h.screen())
		}
		boardFits(t, h, "resize")
	}
}

// A narrow terminal gives the board the whole width; { / } still step from the automatic one
// and nothing overflows.
func TestAutoBoardColumnNarrowTerminal(t *testing.T) {
	t.Parallel()
	h, _ := sixColumnHarness(t)
	h.send(tea.WindowSizeMsg{Width: 60, Height: 30})
	if !h.m.narrow() || h.m.boardWidth() != 60 {
		t.Fatalf("narrow %v, board width %d", h.m.narrow(), h.m.boardWidth())
	}
	h.m.focus = paneList
	h.key("{") // auto 24 -> 26 -> 20
	if h.m.board.colW != 20 {
		t.Fatalf("{ on a narrow terminal: colW %d, want 20", h.m.board.colW)
	}
	boardFits(t, h, "narrow {")
	h.key("}", "}", "}", "}", "}")
	if h.m.board.colW != 60 {
		t.Fatalf("colW %d, want 60", h.m.board.colW)
	}
	boardFits(t, h, "narrow }")
	// the width is below the least column width everywhere: still one column, no panic
	h.send(tea.WindowSizeMsg{Width: 20, Height: 30})
	boardFits(t, h, "tiny")
}

// Zoomed (the detail takes the screen) the board is not drawn; { / } must not panic.
func TestAutoBoardColumnZoom(t *testing.T) {
	t.Parallel()
	h, _ := sixColumnHarness(t)
	h.m.zoom = true
	h.key("{")
	h.key("}")
	h.m.zoom = false
	if got := boardColW(h); got <= 0 {
		t.Fatalf("width %d after zoom", got)
	}
	boardFits(t, h, "after zoom")
}

// Choosing a step from automatic is remembered; automatic is not written, and the other
// layout items keep their values around both.
func TestAutoBoardColumnSaveAndRestore(t *testing.T) {
	t.Parallel()
	h, st := sixColumnHarness(t)
	h.key("v", "b", "b", "esc") // any key that saves the layout: automatic leaves board_column out
	if _, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("automatic wrote board_column: %v", savedLayout(t, st))
	}
	h.key("{") // 92: 20
	if v := savedLayout(t, st)["board_column"]; v != float64(20) {
		t.Fatalf("saved %v, want 20", v)
	}
	h2 := projectHarness(t, st, nil)
	h2.send(tea.WindowSizeMsg{Width: 200, Height: 30})
	if h2.m.boardColumnAuto() || h2.m.boardColumnWidth(h2.m.boardWidth()) != 20 {
		t.Fatalf("restored: colW %d", h2.m.board.colW)
	}
	// 26 is a step like any other: it is saved, not taken for automatic
	h.m.board.colW = 26
	h.key("v", "b", "esc")
	if v := savedLayout(t, st)["board_column"]; v != float64(26) {
		t.Fatalf("saved %v, want 26", v)
	}
}

// Saved values outside the steps (0, 25, 61, negative, huge, a string) all start automatic,
// and the next save leaves them out.
func TestAutoBoardColumnSavedGarbage(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"board_column":0}`, `{"board_column":25}`, `{"board_column":61}`, `{"board_column":-20}`,
		`{"board_column":99999999999}`, `{"board_column":"34"}`, `{"board_column":null}`, `{"board_column":34.5}`,
	} {
		st := fixtureStore(t)
		if err := st.SetLayoutState(t.Context(), raw); err != nil {
			t.Fatal(err)
		}
		h := projectHarness(t, st, nil)
		if !h.m.boardColumnAuto() {
			t.Errorf("%s: colW %d, want automatic", raw, h.m.board.colW)
			continue
		}
		h.key(">")
		if v, ok := savedLayout(t, st)["board_column"]; ok {
			t.Errorf("%s: board_column %v kept", raw, v)
		}
	}
}

// The GitHub Project board uses the same automatic width: 152 beside the sidebar is 4
// columns; hiding the sidebar changes the start of the step.
func TestAutoBoardColumnGitHubHideSidebar(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarness(t, 180, 40)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("GitHub board not active")
	}
	if !h.m.boardColumnAuto() {
		t.Fatalf("colW %d at the start", h.m.board.colW)
	}
	h.m.hideSidebar = true // board 180, auto 45 -> nearest 44
	h.key("{")
	if h.m.board.colW != 34 {
		t.Fatalf("{ on a 180 board: colW %d, want 34", h.m.board.colW)
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(34) {
		t.Fatalf("saved %v", v)
	}
	boardFits(t, h, "github")
}
