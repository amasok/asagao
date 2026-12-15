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

// { / } step the board's column width: 26 (3 columns in 92) by default, 16 after { { (5),
// 44 after } } (2); at either end they stay; the width is saved and restored.
func TestBoardColumnWidthKeys(t *testing.T) {
	h, st := sixColumnHarness(t)
	if got := shownColumns(h); got != 3 {
		t.Fatalf("default: %d columns, want 3:\n%s", got, h.screen())
	}
	col := h.m.board.col
	h.key("{", "{")
	if got := shownColumns(h); got != 5 || h.m.boardColumnWidth() != 16 {
		t.Fatalf("{ {: %d columns (width %d), want 5 (16):\n%s", got, h.m.boardColumnWidth(), h.screen())
	}
	if h.m.board.col != col {
		t.Fatalf("{ moved the selected column: %d -> %d", col, h.m.board.col)
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(16) {
		t.Fatalf("saved board_column %v, want 16", v)
	}
	h.key("{") // the narrowest: stays
	if h.m.boardColumnWidth() != 16 || shownColumns(h) != 5 {
		t.Fatalf("{ at the narrowest: width %d", h.m.boardColumnWidth())
	}
	h.key("}", "}", "}", "}")
	if got := shownColumns(h); got != 2 || h.m.boardColumnWidth() != 44 {
		t.Fatalf("back to 44: %d columns (width %d), want 2:\n%s", got, h.m.boardColumnWidth(), h.screen())
	}
	h.key("}", "}", "}") // 60, then stays
	if h.m.boardColumnWidth() != 60 || shownColumns(h) != 1 {
		t.Fatalf("} at the widest: width %d, %d columns", h.m.boardColumnWidth(), shownColumns(h))
	}
	if v := savedLayout(t, st)["board_column"]; v != float64(60) {
		t.Fatalf("saved board_column %v, want 60", v)
	}

	// back to the default: the JSON leaves it out
	h.key("{", "{", "{")
	if h.m.boardColumnWidth() != defaultBoardColumn {
		t.Fatalf("width %d, want the default", h.m.boardColumnWidth())
	}
	if _, ok := savedLayout(t, st)["board_column"]; ok {
		t.Fatalf("the default should not be written: %v", savedLayout(t, st))
	}
}

// The width is restored when the app starts again.
func TestBoardColumnWidthRemembered(t *testing.T) {
	h, st := sixColumnHarness(t)
	h.key("}")
	h2 := projectHarness(t, st, nil)
	if h2.m.boardColumnWidth() != 34 {
		t.Fatalf("restored width %d, want 34", h2.m.boardColumnWidth())
	}
}

// applyLayout takes a step's width; any other (0, 25, 999) leaves the default.
func TestApplyLayoutBoardColumn(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.m.applyLayout(layoutLoadedMsg{BoardColumn: 34})
	if h.m.boardColumnWidth() != 34 {
		t.Fatalf("board_column 34: width %d", h.m.boardColumnWidth())
	}
	for _, v := range []int{0, 25, 999, -16} {
		h.m.board.colW = 0
		h.m.applyLayout(layoutLoadedMsg{BoardColumn: v})
		if h.m.boardColumnWidth() != defaultBoardColumn {
			t.Errorf("board_column %d: width %d, want %d", v, h.m.boardColumnWidth(), defaultBoardColumn)
		}
	}
	// a width not among the steps (set some other way) still draws with the default
	h.m.board.colW = 25
	if h.m.boardColumnWidth() != defaultBoardColumn {
		t.Errorf("colW 25: width %d", h.m.boardColumnWidth())
	}
}

// ? on the board lists { / }.
func TestBoardNavHelpColumnWidth(t *testing.T) {
	h, _ := sixColumnHarness(t)
	if !slices.ContainsFunc(h.m.navHelp(), func(r [2]string) bool { return r[0] == "{ / }" && r[1] == tNavColumnWidth.In(h.m.lang) }) {
		t.Fatalf("navHelp on the board: %v", h.m.navHelp())
	}
}
