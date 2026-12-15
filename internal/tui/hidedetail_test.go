package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func offered(m *Model, id string) bool {
	for _, a := range m.available() {
		if a.id == id {
			return true
		}
	}
	return false
}

// selectLeafTask puts the cursor on a task without subtasks.
func selectLeafTask(t *testing.T, h *harness) {
	t.Helper()
	for i, r := range h.m.list.rows {
		if r.task != nil && r.task.NumSubtasks == 0 {
			h.m.list.cursor = i
			return
		}
	}
	t.Fatal("no task without subtasks in the list")
}

// \ hides the detail pane: the list takes its width, the header says [詳細なし], focus on
// the detail moves to the list, the setting is saved; \ again shows it.
func TestHideDetailToggles(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	if _, _, dw := h.m.paneWidths(); dw == 0 {
		t.Fatal("the detail pane should be shown at first")
	}
	h.m.focus = paneDetail
	h.key("\\")
	side, list, dw := h.m.paneWidths()
	if dw != 0 || list != h.m.width-side {
		t.Fatalf("hidden: widths %d %d %d, want the list %d and no detail", side, list, dw, h.m.width-side)
	}
	if h.m.focus != paneList {
		t.Errorf("focus %v after hiding the detail, want the list", h.m.focus)
	}
	if s := h.screen(); !strings.Contains(s, "[詳細なし]") {
		t.Errorf("no [詳細なし] in the header:\n%s", s)
	}
	if v := savedLayout(t, st)["hide_detail"]; v != true {
		t.Errorf("saved hide_detail = %v, want true", v)
	}
	h.key("\\")
	if _, _, dw := h.m.paneWidths(); dw == 0 {
		t.Error("\\ again should show the detail pane")
	}
	if s := h.screen(); strings.Contains(s, "[詳細なし]") {
		t.Errorf("[詳細なし] stays after showing the detail:\n%s", s)
	}
	if _, ok := savedLayout(t, st)["hide_detail"]; ok {
		t.Error("hide_detail should be left out of the JSON when shown")
	}
}

// ¥ (the JIS keyboard) works as \, directly and after space.
func TestHideDetailYenKey(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("¥")
	if !h.m.detailHidden() {
		t.Fatal("¥ should hide the detail pane")
	}
	h.key("space", "¥")
	if h.m.detailHidden() {
		t.Fatal("space ¥ should show the detail pane")
	}
}

// While hidden: tab skips the detail, l opens the full-screen detail, < / > show the pane
// without changing its width.
func TestHideDetailWhileHidden(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("\\")
	for range 6 {
		h.key("tab")
		if h.m.focus == paneDetail {
			t.Fatal("tab moved to the hidden detail")
		}
	}
	h.m.focus = paneList
	h.m.hideSidebar = true
	h.key("tab")
	if h.m.focus != paneList {
		t.Errorf("tab with the sidebar hidden too: focus %v, want the list", h.m.focus)
	}
	h.m.hideSidebar = false

	selectLeafTask(t, h)
	h.key("l")
	if !h.m.zoom {
		t.Fatal("l on a task without subtasks should open the full-screen detail")
	}
	h.key("esc")
	if h.m.zoom || h.m.focus != paneList {
		t.Fatalf("esc: zoom %v focus %v, want the list", h.m.zoom, h.m.focus)
	}

	ratio := h.m.detailRatio
	h.key(">")
	if h.m.detailHidden() || h.m.detailRatio != ratio {
		t.Fatalf("> while hidden: hidden %v ratio %d, want shown at %d", h.m.detailHidden(), h.m.detailRatio, ratio)
	}
	h.key("\\", "<")
	if h.m.detailHidden() || h.m.detailRatio != ratio {
		t.Fatalf("< while hidden: hidden %v ratio %d, want shown at %d", h.m.detailHidden(), h.m.detailRatio, ratio)
	}
}

// Moved to the detail on a narrow terminal and then widened, or before the layout arrived:
// the focus comes back to the list.
func TestHideDetailFixesFocus(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("\\")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	if h.m.detailHidden() {
		t.Fatal("a narrow terminal should not hide the detail")
	}
	if s := h.screen(); strings.Contains(s, "[詳細なし]") {
		t.Errorf("[詳細なし] on a narrow terminal:\n%s", s)
	}
	if offered(h.m, "hide_detail") {
		t.Error("\\ should not be offered on a narrow terminal")
	}
	selectLeafTask(t, h)
	h.key("l")
	if h.m.focus != paneDetail || h.m.zoom {
		t.Fatalf("narrow l: focus %v zoom %v, want the detail pane", h.m.focus, h.m.zoom)
	}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	if h.m.focus != paneList {
		t.Errorf("widened with the detail hidden: focus %v, want the list", h.m.focus)
	}

	h2 := projectHarness(t, fixtureStore(t), nil)
	h2.m.focus = paneDetail
	h2.send(layoutLoadedMsg{DetailRatio: 40, HideDetail: true})
	if !h2.m.detailHidden() || h2.m.focus != paneList {
		t.Errorf("layout with hide_detail: hidden %v focus %v, want hidden and the list", h2.m.detailHidden(), h2.m.focus)
	}
}

// \ is not offered on the board, the timeline, the calendar or the full-screen detail; >
// on the board keeps the detail hidden.
func TestHideDetailNotOnOtherViews(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("\\")
	h.key("v") // board
	if !h.m.boardActive() || offered(h.m, "hide_detail") {
		t.Fatalf("board: active %v, \\ offered %v", h.m.boardActive(), offered(h.m, "hide_detail"))
	}
	h.key(">")
	if !h.m.hideDetail {
		t.Error("> on the board showed the hidden detail")
	}
	h.key("v") // timeline
	if !h.m.timelineActive() || offered(h.m, "hide_detail") {
		t.Fatalf("timeline: active %v, \\ offered %v", h.m.timelineActive(), offered(h.m, "hide_detail"))
	}
	h.key("v") // calendar
	if !h.m.calendarActive() || offered(h.m, "hide_detail") {
		t.Fatalf("calendar: active %v, \\ offered %v", h.m.calendarActive(), offered(h.m, "hide_detail"))
	}
	h.key("v") // list again
	if !h.m.detailHidden() {
		t.Fatal("back on the list the detail should stay hidden")
	}
	selectLeafTask(t, h)
	h.key("z")
	if !h.m.zoom || offered(h.m, "hide_detail") {
		t.Errorf("full screen: zoom %v, \\ offered %v", h.m.zoom, offered(h.m, "hide_detail"))
	}
}
