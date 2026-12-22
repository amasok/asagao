package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Issue #244: the paging keys and how far they move.
func TestPageDelta(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key        string
		half, page int
		want       int
		ok         bool
	}{
		{"ctrl+f", 5, 11, 11, true},
		{"ctrl+b", 5, 11, -11, true},
		{"ctrl+d", 5, 11, 5, true},
		{"pgdown", 5, 11, 5, true},
		{"ctrl+u", 5, 11, -5, true},
		{"pgup", 5, 11, -5, true},
		{"ctrl+f", 0, 0, 1, true}, // at least 1
		{"ctrl+b", 0, 0, -1, true},
		{"ctrl+d", 0, 0, 1, true},
		{"ctrl+u", -3, 0, -1, true},
		{"j", 5, 11, 0, false},
		{"f", 5, 11, 0, false},
		{"space", 5, 11, 0, false},
	} {
		got, ok := pageDelta(tc.key, tc.half, tc.page)
		if got != tc.want || ok != tc.ok {
			t.Errorf("pageDelta(%q, %d, %d) = %d, %v; want %d, %v", tc.key, tc.half, tc.page, got, ok, tc.want, tc.ok)
		}
	}
}

// manyTasksStore is the fixture with n more tasks in p1's section s2 (手続き).
func manyTasksStore(t *testing.T, n int) *store.Store {
	t.Helper()
	st := fixtureStore(t)
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	var tasks []asana.Task
	for i := range n {
		tasks = append(tasks, asana.Task{GID: fmt.Sprintf("m%02d", i), Name: fmt.Sprintf("たくさん %02d", i), Assignee: ref("me"),
			Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s2")}}})
	}
	if err := st.UpsertTasks(context.Background(), tasks); err != nil {
		t.Fatal(err)
	}
	return st
}

// In the list, ctrl+f / ctrl+b move the cursor a page (listHeight), ctrl+d half of it as
// before, and they stop at the ends.
func TestListPageKeys(t *testing.T) {
	t.Parallel()
	for _, height := range []int{20, 21} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, 100, height)
			rows := make([]row, 60)
			for i := range rows {
				rows[i] = row{task: &readmodel.TaskSummary{GID: fmt.Sprintf("x%02d", i), Name: fmt.Sprint(i)}}
			}
			h.m.list.rows, h.m.list.all = rows, rows
			h.m.list.cursor, h.m.list.offset = 0, 0
			h.m.focus = paneList
			if c := h.m.keyContext(); c != ctxList {
				t.Fatalf("context %v, want the list", c)
			}
			page := h.m.listRowsFit() // (the tasks shown: two lines each, Issue #290)
			h.send(keyMsg("ctrl+f"))
			if h.m.list.cursor != page {
				t.Fatalf("ctrl+f: cursor %d, want %d", h.m.list.cursor, page)
			}
			h.send(keyMsg("ctrl+b"))
			if h.m.list.cursor != 0 {
				t.Fatalf("ctrl+b: cursor %d, want 0", h.m.list.cursor)
			}
			h.send(keyMsg("ctrl+d"))
			if h.m.list.cursor != page/2 {
				t.Fatalf("ctrl+d: cursor %d, want %d", h.m.list.cursor, page/2)
			}
			h.send(keyMsg("ctrl+b"))
			if h.m.list.cursor != 0 {
				t.Fatalf("ctrl+b past the top: cursor %d", h.m.list.cursor)
			}
			for range 20 {
				h.send(keyMsg("ctrl+f"))
			}
			if h.m.list.cursor != len(rows)-1 {
				t.Fatalf("ctrl+f past the end: cursor %d, want %d", h.m.list.cursor, len(rows)-1)
			}
		})
	}
}

// In the detail, ctrl+f scrolls the viewport by its height, ctrl+b back.
func TestDetailPageKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 20)
	h.m.selectInList("t1")
	h.m.focus = paneDetail
	if c := h.m.keyContext(); c != ctxDetail {
		t.Fatalf("context %v, want the detail", c)
	}
	h.m.detail.view.SetContent(strings.Repeat("行\n", 200))
	h.m.detail.view.GotoTop()
	vh := h.m.detail.view.Height()
	h.send(keyMsg("ctrl+f"))
	if got := h.m.detail.view.YOffset(); got != vh {
		t.Fatalf("ctrl+f: YOffset %d, want %d", got, vh)
	}
	h.send(keyMsg("ctrl+b"))
	if got := h.m.detail.view.YOffset(); got != 0 {
		t.Fatalf("ctrl+b: YOffset %d, want 0", got)
	}
}

// On the board, ctrl+f / ctrl+d move the card in the column by boardRows / half of it and
// stop at the end; the rows match what the column draws.
func TestBoardPageKeys(t *testing.T) {
	t.Parallel()
	st := manyTasksStore(t, 30)
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 16})
	h.key("v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.focus = paneList
	h.key("l") // 手続き
	n := len(h.m.boardColumns()[h.m.board.col].tasks)
	if n < 30 {
		t.Fatalf("column has %d cards", n)
	}
	page := h.m.boardRows()
	h.key("g")
	h.send(keyMsg("ctrl+f"))
	if h.m.board.row != page {
		t.Fatalf("ctrl+f: row %d, want %d", h.m.board.row, page)
	}
	h.send(keyMsg("ctrl+d"))
	if h.m.board.row != page+page/2 {
		t.Fatalf("ctrl+d: row %d, want %d", h.m.board.row, page+page/2)
	}
	h.send(keyMsg("ctrl+b"))
	if h.m.board.row != page/2 {
		t.Fatalf("ctrl+b: row %d, want %d", h.m.board.row, page/2)
	}
	for range 20 {
		h.send(keyMsg("ctrl+f"))
	}
	if h.m.board.row != n-1 {
		t.Fatalf("ctrl+f past the end: row %d, want %d", h.m.board.row, n-1)
	}
	// the selected card is drawn: the column shows boardRows cards
	if sel := h.m.boardSelected(); sel == nil || !strings.Contains(h.screen(), sel.Name) {
		t.Fatalf("the selected card is not drawn:\n%s", h.screen())
	}
	// boardRows is what the column draws: on row page-1 its first card is still shown, on
	// row page the column has scrolled past it.
	first := h.m.boardColumns()[h.m.board.col].tasks[0].Name
	h.key("g")
	for range page - 1 {
		h.key("j")
	}
	if s := h.screen(); !strings.Contains(s, first) {
		t.Errorf("row %d of %d rows: the first card %q is gone:\n%s", page-1, page, first, s)
	}
	h.key("j")
	if s := h.screen(); strings.Contains(s, first) {
		t.Errorf("row %d of %d rows: the first card %q is still drawn:\n%s", page, page, first, s)
	}
}

// In the sidebar, ctrl+d moves the scope cursor half a page and stops at the end.
func TestSidebarPageKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 10)
	h.m.focus = paneSidebar
	if c := h.m.keyContext(); c != ctxSidebar {
		t.Fatalf("context %v, want the sidebar", c)
	}
	h.m.scopeCursor = 0
	half := max(1, h.m.sidebarRows()/2)
	h.send(keyMsg("ctrl+d"))
	if want := min(half, len(h.m.scopes)-1); h.m.scopeCursor != want {
		t.Fatalf("ctrl+d: scope %d, want %d", h.m.scopeCursor, want)
	}
	for range 20 {
		h.send(keyMsg("ctrl+f"))
	}
	if h.m.scopeCursor != len(h.m.scopes)-1 {
		t.Fatalf("ctrl+f past the end: scope %d, want %d", h.m.scopeCursor, len(h.m.scopes)-1)
	}
	h.send(keyMsg("ctrl+b"))
	if h.m.scopeCursor >= len(h.m.scopes)-1 {
		t.Fatalf("ctrl+b did not move up: scope %d", h.m.scopeCursor)
	}
}

// In a chooser with headings, ctrl+f stops on a choosable item, which is drawn.
func TestPickerPageKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 80, 14)
	var items []pickerItem
	for i := range 40 {
		if i%5 == 0 {
			items = append(items, pickerItem{label: fmt.Sprintf("見出し %02d", i), header: true})
			continue
		}
		items = append(items, pickerItem{label: fmt.Sprintf("項目 %02d", i), value: fmt.Sprint(i)})
	}
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDelete}, title: "選ぶ",
		body: []string{strings.Repeat("長い説明 ", 30)}, items: items, cursor: 1}
	for range 3 {
		h.send(keyMsg("ctrl+f"))
		p := h.m.picker
		if !p.items[p.cursor].choosable() {
			t.Fatalf("ctrl+f stopped on %q", p.items[p.cursor].label)
		}
		if s := h.screen(); !strings.Contains(s, p.items[p.cursor].label) {
			t.Fatalf("the selected %q is not drawn:\n%s", p.items[p.cursor].label, s)
		}
	}
	at := h.m.picker.cursor
	h.send(keyMsg("ctrl+b"))
	if h.m.picker.cursor >= at || !h.m.picker.items[h.m.picker.cursor].choosable() {
		t.Fatalf("ctrl+b: cursor %d (was %d)", h.m.picker.cursor, at)
	}
	for range 20 {
		h.send(keyMsg("ctrl+f"))
	}
	if h.m.picker.cursor != len(items)-1 {
		t.Fatalf("ctrl+f past the end: cursor %d", h.m.picker.cursor)
	}
}

// The help turns its pages with ctrl+f / ctrl+b and stays open.
func TestHelpPageKeysCtrlF(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 80, 24)
	h.key("?")
	if _, _, n := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); n < 2 {
		t.Fatalf("the help is one page")
	}
	h.send(keyMsg("ctrl+f"))
	if !h.m.showing(overlayHelp) || h.m.helpPage != 1 {
		t.Fatalf("ctrl+f: open %v, page %d", h.m.showing(overlayHelp), h.m.helpPage)
	}
	h.send(keyMsg("ctrl+b"))
	if !h.m.showing(overlayHelp) || h.m.helpPage != 0 {
		t.Fatalf("ctrl+b: open %v, page %d", h.m.showing(overlayHelp), h.m.helpPage)
	}
}

// The overlays that scroll by an offset: ctrl+d moves as before, ctrl+f the lines seen,
// and after ctrl+f past the end (and a redraw) one ctrl+b comes back before the end.
func TestOverlayPageKeys(t *testing.T) {
	t.Parallel()
	long := make([]string, 200)
	for i := range long {
		long[i] = fmt.Sprintf("行 %03d", i)
	}
	type overlay struct {
		name   string
		open   func(h *harness)
		offset func(h *harness) *int
		half   int
	}
	for _, o := range []overlay{
		{"pulls", func(h *harness) {
			h.m.pullView.title, h.m.pullView.lines = "PR", long
			h.m.openOverlay(overlayPullReviews)
		}, func(h *harness) *int { return &h.m.pullView.offset }, 10},
	} {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, 100, 24)
			o.open(h)
			h.screen()
			off := o.offset(h)
			*off = 0
			h.send(keyMsg("ctrl+d"))
			if *off != o.half {
				t.Fatalf("ctrl+d: offset %d, want %d", *off, o.half)
			}
			*off = 0
			h.send(keyMsg("pgdown"))
			if *off != o.half {
				t.Fatalf("pgdown: offset %d, want %d", *off, o.half)
			}
			*off = 0
			h.send(keyMsg("ctrl+f"))
			if want := h.m.overlayHeight(); *off != want {
				t.Fatalf("ctrl+f: offset %d, want %d", *off, want)
			}
			for range 30 {
				h.send(keyMsg("ctrl+f"))
			}
			h.screen()
			end := *off
			h.send(keyMsg("ctrl+b"))
			if *off >= end {
				t.Fatalf("ctrl+b after the end: offset %d (end %d)", *off, end)
			}
		})
	}
}
