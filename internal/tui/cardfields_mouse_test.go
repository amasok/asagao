package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// cellOf is the screen cell where text is drawn (it is drawn once), from the screen as
// it is drawn now.
func (h *harness) cellOf(text string) (x, y int) {
	h.t.Helper()
	found := -1
	for i, line := range strings.Split(h.screen(), "\n") {
		if j := strings.Index(line, text); j >= 0 {
			if found >= 0 {
				h.t.Fatalf("%q is drawn twice", text)
			}
			found, x = i, ansi.StringWidth(line[:j])
		}
	}
	if found < 0 {
		h.t.Fatalf("%q is not drawn:\n%s", text, h.screen())
	}
	return x, found
}

func (h *harness) press(x, y int) {
	h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.screen()
}

func (h *harness) moveTo(x, y int) tea.Cmd {
	cmd := h.sendCmd(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.screen()
	return cmd
}

func (h *harness) release(x, y int) {
	h.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.screen()
}

// writesOn sends msg and runs what it returns, counting the choices written.
func (h *harness) writesOn(msg tea.Msg) int {
	h.t.Helper()
	n := 0
	var run func(cmd tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				run(c)
			}
		case nil:
		case cardFieldsSavedMsg:
			n++
			h.send(msg)
		default:
			h.send(msg)
		}
	}
	run(h.sendCmd(msg))
	return n
}

// The mouse is on only while the chooser of what is shown is open.
func TestCardFieldsMouseMode(t *testing.T) {
	h, _ := cardFieldHarness(t)
	if got := h.m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("board: %v", got)
	}
	h.key(`"`)
	if got := h.m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Fatalf(`": %v`, got)
	}
	h.key("esc")
	if got := h.m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("closed: %v", got)
	}
	h.m.picker = &picker{kind: pickTags, items: []pickerItem{{label: "a", value: "a"}}}
	if got := h.m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("another chooser: %v", got)
	}
}

// Pressing a shown item and letting it go two rows below moves it two places down and
// writes once, when it is let go; the moves on the way are not written.
func TestCardFieldsMouseDrag(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`)
	h.screen()
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"assignee", "due", "tags", "field:101"}) {
		t.Fatalf("checked %v", got)
	}
	x, y := h.cellOf("担当者")
	h.press(x, y)
	if p := h.m.picker; p.drag == nil || p.items[p.cursor].value != "assignee" {
		t.Fatal("the press did not start a drag on the item")
	}
	if s := h.screen(); !strings.Contains(s, "離すとここに置きます") || strings.Contains(s, "/ 絞る") {
		t.Fatalf("note while dragging:\n%s", s)
	}
	if cmd := h.moveTo(x, y+1); cmd != nil {
		t.Fatal("a move returned a write")
	}
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"due", "assignee", "tags", "field:101"}) {
		t.Fatalf("after a move: %v", got)
	}
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written while dragging: %s", got)
	}
	if n := h.writesOn(tea.MouseReleaseMsg{X: x + 3, Y: y + 2, Button: tea.MouseLeft}); n != 1 {
		t.Fatalf("written %d times", n)
	}
	h.screen()
	want := []string{"due", "tags", "assignee", "field:101"}
	if got := storedCardFields(t, st, "p1"); got != storedChoice(want...) {
		t.Fatalf("stored %s", got)
	}
	if got := h.m.shownItems(); !slices.Equal(got, want) {
		t.Fatalf("shown %v", got)
	}
	p := h.m.picker
	if p == nil || p.drag != nil || p.items[p.cursor].value != "assignee" {
		t.Fatal("the drag did not end with the cursor on the item")
	}
	if !strings.Contains(h.screen(), "ドラッグでも並べ替え") {
		t.Fatalf("note after the drag:\n%s", h.screen())
	}
}

// Dragged past the shown items, the item stops at the last (or the first) of them.
func TestCardFieldsMouseDragStopsAtTheEnds(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`)
	h.screen()
	x, y := h.cellOf("担当者")
	_, below := h.cellOf("メモ") // a row not shown
	h.press(x, y)
	h.moveTo(x, below)
	h.moveTo(x, below+50) // below the pane
	h.release(x, below+50)
	if got := storedCardFields(t, st, "p1"); got != storedChoice("due", "tags", "field:101", "assignee") {
		t.Fatalf("down: %s", got)
	}
	x, y = h.cellOf("担当者")
	h.press(x, y)
	h.release(x, 0) // above the pane
	if got := storedCardFields(t, st, "p1"); got != storedChoice("assignee", "due", "tags", "field:101") {
		t.Fatalf("up: %s", got)
	}
}

// A press on a row not shown only puts the cursor there; letting go where it was pressed
// writes nothing; a press outside the items, another button and the wheel do nothing.
func TestCardFieldsMouseNoDrag(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`)
	h.screen()
	x, y := h.cellOf("メモ")
	h.press(x, y)
	if p := h.m.picker; p.drag != nil || p.items[p.cursor].value != "field:103" {
		t.Fatal("a press on a row not shown")
	}
	h.release(x, y-3)
	x, y = h.cellOf("期日")
	h.press(x, y)
	h.release(x, y)
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written without a move: %s", got)
	}
	cursor := h.m.picker.cursor
	_, title := h.cellOf("表示する項目")
	_, note := h.cellOf("ドラッグでも並べ替え")
	for _, c := range [][2]int{{x, title}, {x, note}, {0, y}, {h.m.width - 1, y}} {
		h.press(c[0], c[1])
		if p := h.m.picker; p == nil || p.drag != nil || p.cursor != cursor {
			t.Fatalf("a press at %v acted", c)
		}
	}
	h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	h.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	if p := h.m.picker; p == nil || p.drag != nil {
		t.Fatal("another button or the wheel acted")
	}
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written: %s", got)
	}
}

// esc while dragging puts the order back and keeps the chooser open.
func TestCardFieldsMouseEsc(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`)
	h.screen()
	x, y := h.cellOf("担当者")
	h.press(x, y)
	h.moveTo(x, y+2)
	h.key("J") // keys wait while dragging
	h.key("esc")
	p := h.m.picker
	if p == nil || p.drag != nil {
		t.Fatal("esc closed the chooser or kept the drag")
	}
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"assignee", "due", "tags", "field:101"}) {
		t.Fatalf("not put back: %v", got)
	}
	h.release(x, y+2)
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written: %s", got)
	}
	if !strings.Contains(h.screen(), "ドラッグでも並べ替え") {
		t.Fatal("the note did not come back")
	}
}

// Under the words typed, a press does not drag (it says why).
func TestCardFieldsMouseSearched(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`, "/", "期", "enter")
	h.screen()
	x, y := h.cellOf("期日")
	h.press(x, y)
	if h.m.picker.drag != nil || !strings.Contains(h.m.status, "絞り込みを消して") {
		t.Fatalf("dragged under the words (status %q)", h.m.status)
	}
	h.release(x, y+2)
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written: %s", got)
	}
}

// When the project changed while dragging, letting go writes nothing.
func TestCardFieldsMouseProjectChanged(t *testing.T) {
	h, st := cardFieldHarness(t)
	h.key(`"`)
	h.screen()
	x, y := h.cellOf("担当者")
	h.press(x, y)
	h.moveTo(x, y+2)
	h.m.picker.project = "p-other" // (the chooser was opened for another project)
	h.release(x, y+2)
	if h.m.picker != nil {
		t.Fatal("the chooser of another project stayed")
	}
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("written: %s", got)
	}
	if got := storedCardFields(t, st, "p-other"); got != "" {
		t.Fatalf("written to the other project: %s", got)
	}
}

// On a low screen the chooser scrolls to keep the cursor seen: a press finds the item
// drawn under it, not the one that would be there unscrolled.
func TestCardFieldsMouseScrolled(t *testing.T) {
	h, _ := cardFieldHarness(t)
	h.key(`"`)
	h.cursorToCardField("field:103")
	for height := 20; height > 5; height-- {
		h.send(tea.WindowSizeMsg{Width: 100, Height: height})
		if !strings.Contains(h.screen(), "担当者") {
			break
		}
	}
	if strings.Contains(h.screen(), "担当者") {
		t.Fatalf("the chooser did not scroll:\n%s", h.screen())
	}
	x, y := h.cellOf("タグ")
	h.press(x, y)
	if d := h.m.picker.drag; d == nil || d.item != "tags" {
		t.Fatalf("pressed tags, dragging %+v", d)
	}
}

// With the views' tabs above the panes, the rows are found below them.
func TestCardFieldsMouseUnderTabs(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "全部", Status: "all"})
	h := viewsHarness(t, st, f)
	if !h.m.viewTabsShown() {
		t.Fatal("no tabs")
	}
	h.key(`"`)
	h.screen()
	shown := slices.Clone(h.m.shownItems())
	x, y := h.cellOf("担当者")
	_, to := h.cellOf("期日")
	h.press(x, y)
	h.release(x, to)
	if got := h.m.shownItems(); slices.Index(got, "assignee") != slices.Index(shown, "due") {
		t.Fatalf("shown %v (before %v)", got, shown)
	}
}
