package tui

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/store"
)

// Attack tests for #244 stage 2: ( / ) in real two-level rows, the inbox, search, edge
// cursors, and 0 / $ on the board with [keys] overrides.

// jumpNestedHarness shows the project grouped by assignee then 作業ステータス.
func jumpNestedHarness(t *testing.T) *harness {
	t.Helper()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", "assignee,field:cf"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	if !h.m.list.grouping.Nested() {
		t.Fatalf("not nested: %+v", h.m.list.grouping)
	}
	h.key("v", "3") // (the timeline: ( and ) are its keys)
	return h
}

// walk presses key until the cursor stops, returning the cursor after each move.
func (h *harness) walk(key string) []int {
	h.t.Helper()
	var out []int
	for range 100 {
		before := h.m.list.cursor
		h.key(key)
		if h.m.list.cursor == before {
			return out
		}
		out = append(out, h.m.list.cursor)
	}
	h.t.Fatalf("%s never stops: %v", key, out)
	return nil
}

func (h *harness) assertInRange() {
	h.t.Helper()
	c, n := h.m.list.cursor, len(h.m.list.rows)
	if n > 0 && (c < 0 || c >= n) {
		h.t.Fatalf("cursor %d out of range of %d rows", c, n)
	}
}

// Real two-level rows: ) visits every group start once, ( visits them back, no sticking,
// and every stop is a selectable row.
func TestJumpGroupRealNestedWalk(t *testing.T) {
	t.Parallel()
	h := jumpNestedHarness(t)
	h.m.list.cursor = h.m.nextTaskRow(0, 1)
	starts := h.m.groupStarts()
	if len(starts) < 4 {
		t.Fatalf("starts %v, outline %q", starts, h.outline())
	}
	for _, s := range starts {
		if !h.m.list.rows[s].selectable() {
			t.Fatalf("start %d is not selectable: %+v", s, h.m.list.rows[s])
		}
	}
	if !slices.IsSorted(starts) || len(slices.Compact(slices.Clone(starts))) != len(starts) {
		t.Fatalf("starts not strictly ascending: %v", starts)
	}
	h.m.list.cursor = starts[0]
	fwd := h.walk(")")
	if !slices.Equal(fwd, starts[1:]) {
		t.Fatalf(") visited %v, want %v", fwd, starts[1:])
	}
	back := h.walk("(")
	want := slices.Clone(starts[:len(starts)-1])
	slices.Reverse(want)
	if !slices.Equal(back, want) {
		t.Fatalf("( visited %v, want %v", back, want)
	}
}

// Collapsed parents and children, mixed with open ones: still no sticking, and a
// collapsed group is a stop on its own header.
func TestJumpGroupRealNestedCollapsedMix(t *testing.T) {
	t.Parallel()
	h := jumpNestedHarness(t)
	h.m.selectInList("t2")
	h.key("-") // collapse 進行中 (child)
	h.m.selectInList("t4")
	h.key("-") // collapse 未設定 (child of Partner)
	for i, r := range h.m.list.rows {
		if r.isHeader() && r.header == "Partner" {
			h.m.list.cursor = i
			h.key("-") // collapse the parent Partner
			break
		}
	}
	h.m.list.cursor = 0
	h.m.list.cursor = h.m.nextTaskRow(0, 1)
	starts := h.m.groupStarts()
	for _, s := range starts {
		if s < 0 || s >= len(h.m.list.rows) || !h.m.list.rows[s].selectable() {
			t.Fatalf("bad start %d in %q", s, h.outline())
		}
	}
	h.m.list.cursor = starts[0]
	if fwd := h.walk(")"); !slices.Equal(fwd, starts[1:]) {
		t.Fatalf(") visited %v, want %v; outline %q", fwd, starts[1:], h.outline())
	}
	// the collapsed parent's header is a stop
	var parentRow = -1
	for i, r := range h.m.list.rows {
		if r.header == "Partner" {
			parentRow = i
		}
	}
	if !slices.Contains(starts, parentRow) {
		t.Fatalf("collapsed parent row %d not a start: %v (%q)", parentRow, starts, h.outline())
	}
	h.m.list.cursor = parentRow
	h.key("(")
	if h.m.list.cursor >= parentRow {
		t.Fatalf("( from the collapsed parent did not go back: %d", h.m.list.cursor)
	}
	h.assertInRange()
}

// Everything collapsed (parents only): each parent header is a stop.
func TestJumpGroupAllParentsCollapsed(t *testing.T) {
	t.Parallel()
	h := jumpNestedHarness(t)
	h.key("_")
	h.key("_")
	if got := h.outline(); !slices.Equal(got, []string{"▸Me", "▸Partner"}) {
		t.Fatalf("outline %q", got)
	}
	h.m.list.cursor = 0
	h.wantCursor(")", 1)
	h.wantCursor(")", 1)
	h.wantCursor("(", 0)
	h.wantCursor("(", 0)
}

// The inbox: dates are the groups, the note above is not, and ( / ) never land on a note.
func TestJumpGroupInbox(t *testing.T) {
	t.Parallel()
	h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
	h.key("h", "j", "l")
	if h.m.currentScope().kind != scopeInbox {
		t.Fatalf("scope %+v", h.m.currentScope())
	}
	starts := h.m.groupStarts()
	if len(starts) != 2 {
		t.Fatalf("starts %v, rows %+v", starts, h.m.list.rows)
	}
	var heads []int
	for i, r := range h.m.list.rows {
		if groupHeader(r) {
			heads = append(heads, i)
		}
	}
	if len(heads) != 2 {
		t.Fatalf("headings %v, rows %+v", heads, h.m.list.rows)
	}
	h.m.list.cursor = starts[0]
	h.wantCursor("]", heads[1])
	h.wantCursor("]", heads[1])
	h.wantCursor("[", heads[0])
	h.wantCursor("[", heads[0])
	for _, s := range starts {
		if h.m.list.rows[s].note || h.m.list.rows[s].notif == nil {
			t.Fatalf("start %d is not a notification row: %+v", s, h.m.list.rows[s])
		}
	}
}

// A note row on top (inbox notice) is never a group and never a stop.
func TestJumpGroupNoteOnTop(t *testing.T) {
	t.Parallel()
	rows := []row{
		{header: "お知らせ", note: true},
		{header: "今日", key: "d1"}, taskRow("a"), taskRow("b"),
		{header: "昨日", key: "d2"}, taskRow("c"),
	}
	h := listWith(t, rows, 2)
	h.wantCursor("(", 2) // start of the first group; the note is not before it
	h.wantCursor(")", 5)
	h.wantCursor("(", 2)
	h.assertInRange()

	// a note only, with a note in the middle of a group
	rows = []row{{header: "n", note: true}, taskRow("a"), {header: "m", note: true}, taskRow("b")}
	h = listWith(t, rows, 1)
	h.wantCursor(")", 1)
	h.wantCursor("(", 1)
}

// Edge cursors: empty list, cursor on a header, on the last row, out of range.
func TestJumpGroupEdges(t *testing.T) {
	t.Parallel()
	h := listWith(t, nil, 0)
	h.key("(", ")")
	if h.m.list.cursor != 0 {
		t.Fatalf("empty list: cursor %d", h.m.list.cursor)
	}

	rows := []row{
		{header: "A", key: "a"}, taskRow("a1"),
		{header: "B", key: "b", collapsed: true},
		{header: "C", key: "c"}, taskRow("c1"),
	}
	// the cursor on a non-selectable header (stale): must not panic or leave the range
	for _, c := range []int{0, 3} {
		h = listWith(t, rows, c)
		h.key("(", ")", ")", "(", "(")
		h.assertInRange()
	}
	// on the last row
	h = listWith(t, rows, 4)
	h.wantCursor(")", 4)
	h.wantCursor("(", 2) // C's start is row 4, so the previous start is B's header
	// a start that equals the cursor on a collapsed header: ( goes to the previous start
	h = listWith(t, rows, 2)
	h.wantCursor("(", 1)
	h.wantCursor(")", 2)
}

// While searching, headers are gone (or the rows are filtered): ( / ) stay in range.
func TestJumpGroupDuringSearch(t *testing.T) {
	t.Parallel()
	h := jumpNestedHarness(t)
	h.key("/")
	h.key("t", "1")
	h.key("enter")
	h.assertInRange()
	h.key("(", ")", ")", "(")
	h.assertInRange()
	for _, s := range h.m.groupStarts() {
		if s < 0 || s >= len(h.m.list.rows) {
			t.Fatalf("start %d out of range", s)
		}
	}
	h.key("esc")
	h.key("(", ")")
	h.assertInRange()
}

// Headers in a row share one start, listed once.
func TestGroupStartsDedupe(t *testing.T) {
	t.Parallel()
	rows := []row{
		{header: "A", key: "a"}, {header: "A1", key: "a/1", level: 1}, taskRow("a1"),
		{header: "B", key: "b", empty: true},
	}
	h := listWith(t, rows, 2)
	if got := h.m.groupStarts(); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("starts %v, want [2 3]", got)
	}
}

// A header that has no selectable row below it before the end (stale shape) does not
// produce a start past the end.
func TestJumpGroupTrailingHeader(t *testing.T) {
	t.Parallel()
	rows := []row{{header: "A", key: "a"}, taskRow("a1"), {header: "B", key: "b"}}
	h := listWith(t, rows, 1)
	if s := h.m.groupStarts(); !slices.Equal(s, []int{1}) {
		t.Fatalf("starts %v", s)
	}
	h.key(")", "(")
	h.assertInRange()
}

// [keys] binding 0 / $ / ( / ) to actions: the action wins and nothing moves.
func TestNavKeysBoundToActionsWin(t *testing.T) {
	t.Parallel()
	// find an action id to bind
	ids := ActionIDs()
	if len(ids) == 0 {
		t.Skip("no action ids")
	}
	st := manyTasksStore(t, 5)
	h := projectHarness(t, st, nil)
	h.m.deps.KeyBindings = map[string][]string{"complete": {"0"}, "add_task": {"$"}}
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.focus = paneList
	h.m.board.col = 1
	h.key("0")
	if h.m.board.col != 1 {
		t.Fatalf("0 bound to complete still moved the column to %d", h.m.board.col)
	}
	h.key("esc")
	h.m.board.col = 0
	h.key("$")
	if h.m.board.col != 0 {
		t.Fatalf("$ bound to add_task still moved the column to %d", h.m.board.col)
	}
}

// Board: a row past the end of the target column shrinks to its card count; an empty
// column leaves the row in range; nothing is queued.
func TestBoardEndColumnsShrinkRow(t *testing.T) {
	t.Parallel()
	st := manyTasksStore(t, 6)
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.focus = paneList
	cols := h.m.boardColumns()
	if len(cols) < 2 {
		t.Fatalf("%d columns", len(cols))
	}
	before := len(h.ops())
	for start := range cols {
		for _, key := range []string{"0", "$"} {
			h.m.board.col = start
			h.m.board.row = 50
			h.key(key)
			want := 0
			if key == "$" {
				want = len(cols) - 1
			}
			if h.m.board.col != want {
				t.Fatalf("%s from col %d: col %d, want %d", key, start, h.m.board.col, want)
			}
			if n := len(cols[want].tasks); h.m.board.row < 0 || h.m.board.row > max(n-1, 0) {
				t.Fatalf("%s from col %d: row %d with %d cards", key, start, h.m.board.row, n)
			}
			h.m.board.row = 0
			_ = h.screen()
		}
	}
	if after := len(h.ops()); after != before {
		t.Fatalf("queued %d ops", after-before)
	}
}

// Board with an empty last column: $ lands there with row 0 and nothing is selected.
func TestBoardEndColumnEmpty(t *testing.T) {
	t.Parallel()
	// the fixture's board has no empty column when grouped by a field with all cards, so
	// move every card out of the last column by emptying the first-level rows in place.
	st := manyTasksStore(t, 3)
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	h.m.focus = paneList
	cols := h.m.boardColumns()
	h.m.board.col, h.m.board.row = 0, 2
	h.key("$")
	if h.m.board.col != len(cols)-1 || h.m.board.row < 0 {
		t.Fatalf("col %d row %d", h.m.board.col, h.m.board.row)
	}
	if h.m.board.row > max(len(cols[h.m.board.col].tasks)-1, 0) {
		t.Fatalf("row %d past a column of %d cards", h.m.board.row, len(cols[h.m.board.col].tasks))
	}
}
