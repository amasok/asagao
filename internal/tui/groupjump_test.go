package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #244 段階 2: ( / ) between the list's groups, 0 / $ on the board, and the help.

func taskRow(name string) row {
	return row{task: &readmodel.TaskSummary{GID: "g-" + name, Name: name}}
}

// listWith puts rows in the timeline's list with the cursor on cursor (in the list, [ and ]
// stop on the headings instead: headings.go).
func listWith(t *testing.T, rows []row, cursor int) *harness {
	t.Helper()
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("v", "3")
	if !h.m.timelineActive() {
		t.Fatal("the timeline should be active")
	}
	h.m.list.rows, h.m.list.all = rows, rows
	h.m.list.collapsed = nil
	h.m.list.cursor, h.m.list.offset = cursor, 0
	h.m.focus = paneList
	if c := h.m.keyContext(); c != ctxList {
		t.Fatalf("context %v, want the list", c)
	}
	return h
}

func (h *harness) wantCursor(key string, want int) {
	h.t.Helper()
	h.send(keyMsg(key))
	if h.m.list.cursor != want {
		h.t.Fatalf("%s: cursor %d, want %d", key, h.m.list.cursor, want)
	}
}

// design 4.3: ) to the next group (a collapsed one stops on its header), ( back to the
// start of the current group, then to the previous one; it stops at the ends.
func TestJumpGroupExample(t *testing.T) {
	rows := []row{
		{header: "未着手", key: "a"},                  // 0
		taskRow("見積もりを出す"),                         // 1
		taskRow("打ち合わせの準備"),                        // 2
		taskRow("資料を集める"),                          // 3
		{header: "進行中", key: "b", collapsed: true}, // 4
		{header: "完了", key: "c"},                   // 5
		taskRow("契約を結ぶ"),                           // 6
	}
	h := listWith(t, rows, 3)
	h.wantCursor("(", 1) // the start of the current group
	h.wantCursor("(", 1) // the first group: no previous one
	h.wantCursor(")", 4) // the collapsed group's header
	h.wantCursor(")", 6)
	h.wantCursor(")", 6) // no next group
	h.wantCursor("(", 4)
	h.wantCursor("(", 1)
}

// An empty section's header is the start of its group.
func TestJumpGroupEmptySection(t *testing.T) {
	rows := []row{
		{header: "A", key: "a"}, taskRow("a1"), taskRow("a2"),
		{header: "空", key: "e", empty: true},
		{header: "B", key: "b"}, taskRow("b1"),
	}
	h := listWith(t, rows, 1)
	h.wantCursor(")", 3)
	h.wantCursor(")", 5)
	h.wantCursor("(", 3)
}

// Two axes (#241): a parent header with its child header right below. The parent header
// is selectable, so it is a start; ( / ) go through every group without sticking.
func TestJumpGroupNested(t *testing.T) {
	rows := []row{
		{header: "P1", key: "p1", parent: true}, // 0
		{header: "C1", key: "p1/c1", level: 1},  // 1
		taskRow("x1"),                           // 2
		taskRow("x2"),                           // 3
		{header: "C2", key: "p1/c2", level: 1},  // 4
		taskRow("x3"),                           // 5
		{header: "P2", key: "p2", parent: true}, // 6
		{header: "C1", key: "p2/c1", level: 1},  // 7
		taskRow("y1"),                           // 8
	}
	h := listWith(t, rows, 0)
	for _, want := range []int{2, 5, 6, 8, 8} {
		h.wantCursor(")", want)
	}
	for _, want := range []int{6, 5, 2, 0, 0} {
		h.wantCursor("(", want)
	}
}

// Headers in a row that are not selectable (an empty parent of one axis, then a child)
// share one start: ( / ) do not stop twice on it.
func TestJumpGroupHeadersInARow(t *testing.T) {
	rows := []row{
		{header: "A", key: "a"}, taskRow("a1"),
		{header: "B", key: "b"}, {header: "B1", key: "b/1", level: 1}, taskRow("b1"), taskRow("b2"),
		{header: "C", key: "c"}, taskRow("c1"),
	}
	h := listWith(t, rows, 1)
	h.wantCursor(")", 4)
	h.wantCursor(")", 7)
	h.wantCursor("(", 4)
	h.wantCursor("(", 1)
}

// A note (an explanation, not a group) is not a group; a list without headers does not move.
func TestJumpGroupNoGroups(t *testing.T) {
	h := listWith(t, []row{taskRow("a"), taskRow("b"), taskRow("c")}, 1)
	h.wantCursor(")", 1)
	h.wantCursor("(", 1)

	h = listWith(t, []row{{header: "説明", note: true}, taskRow("a"), taskRow("b")}, 2)
	h.wantCursor("(", 2)
	h.wantCursor(")", 2)
}

// In the timeline, ( / ) move as in the list.
func TestJumpGroupTimeline(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("v", "v")
	h.key("v", "v")
	if !h.m.timelineActive() {
		t.Fatal("the timeline should be active")
	}
	h.m.focus = paneList
	starts := h.m.groupStarts()
	if len(starts) < 2 {
		t.Fatalf("the fixture has %d groups, want 2 or more: %+v", len(starts), h.m.list.rows)
	}
	h.m.list.cursor = starts[0]
	h.wantCursor(")", starts[1])
	h.wantCursor("(", starts[0])
}

// On the board, 0 / $ go to the first / last column, keep the row in range, and move no card.
func TestBoardEndColumns(t *testing.T) {
	st := manyTasksStore(t, 5)
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.focus = paneList
	cols := h.m.boardColumns()
	if len(cols) < 2 {
		t.Fatalf("%d columns, want 2 or more", len(cols))
	}
	before := len(h.ops())
	h.key("$")
	if h.m.board.col != len(cols)-1 {
		t.Fatalf("$: col %d, want %d", h.m.board.col, len(cols)-1)
	}
	h.key("G")
	h.key("$") // already there: stays
	if h.m.board.col != len(cols)-1 {
		t.Fatalf("$: col %d, want %d", h.m.board.col, len(cols)-1)
	}
	if n := len(cols[h.m.board.col].tasks); h.m.board.row > max(n-1, 0) {
		t.Fatalf("$: row %d past the column's %d cards", h.m.board.row, n)
	}
	h.key("0")
	if h.m.board.col != 0 {
		t.Fatalf("0: col %d, want 0", h.m.board.col)
	}
	if n := len(cols[0].tasks); h.m.board.row > max(n-1, 0) {
		t.Fatalf("0: row %d past the column's %d cards", h.m.board.row, n)
	}
	h.key("0") // already there: stays, and does not go to the sidebar as h would
	if h.m.board.col != 0 || h.m.focus != paneList {
		t.Fatalf("0 again: col %d focus %v", h.m.board.col, h.m.focus)
	}
	if after := len(h.ops()); after != before {
		t.Fatalf("0 / $ queued %d changes", after-before)
	}
}

// The help's moving lines show the new keys, in Japanese and in English.
func TestNavHelpNewKeys(t *testing.T) {
	keysOf := func(lines [][2]string) []string {
		var out []string
		for _, l := range lines {
			out = append(out, l[0])
		}
		return out
	}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		t.Run(fmt.Sprint(lang), func(t *testing.T) {
			h := projectHarness(t, manyTasksStore(t, 3), nil)
			h.m.lang = lang
			h.m.focus = paneList
			list := h.m.navHelp()
			for _, k := range []string{"ctrl+f / ctrl+b", "ctrl+d / ctrl+u", "[ / ]"} {
				if !slices.Contains(keysOf(list), k) {
					t.Errorf("list: no %q in %v", k, keysOf(list))
				}
			}
			for _, l := range list {
				if l[1] == "" {
					t.Errorf("list: %q has no text", l[0])
				}
			}
			h.key("v", "v")
			board := h.m.navHelp()
			for _, k := range []string{"0 / $", "ctrl+f / ctrl+b", "ctrl+d / ctrl+u"} {
				if !slices.Contains(keysOf(board), k) {
					t.Errorf("board: no %q in %v", k, keysOf(board))
				}
			}
			want := tNavEndColumn.In(lang)
			if i := slices.Index(keysOf(board), "0 / $"); i >= 0 && board[i][1] != want {
				t.Errorf("board: 0 / $ says %q, want %q", board[i][1], want)
			}
			h.key("v", "v")
			tl := h.m.navHelp()
			for _, k := range []string{"ctrl+f / ctrl+b", "ctrl+d / ctrl+u", "( / )"} {
				if !slices.Contains(keysOf(tl), k) {
					t.Errorf("timeline: no %q in %v", k, keysOf(tl))
				}
			}
			for _, l := range tl {
				if strings.Contains(l[0], "ctrl+d / u") {
					t.Errorf("timeline: shortened %q", l[0])
				}
			}
		})
	}
}
