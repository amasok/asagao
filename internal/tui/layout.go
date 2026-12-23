package tui

import (
	"encoding/json"
	"slices"

	tea "charm.land/bubbletea/v2"
)

// The detail pane width (< / >) and the sidebar visibility (b) are remembered in the store.

const defaultDetailRatio = 40

var detailRatios = []int{30, 40, 50, 60, 70, 80}

type layoutState struct {
	DetailRatio int  `json:"detail_ratio"`
	HideSidebar bool `json:"hide_sidebar"`
	// DeskSeen is the newest activity of the local-only data seen in 手元の動き (desk.go).
	DeskSeen int64 `json:"desk_seen,omitempty"`
	// BoardColumn is the board's least column width ({ / }, board.go); 0 is the default.
	BoardColumn int `json:"board_column,omitempty"`
	// HideDetail hides the detail pane next to the list (\, detailHidden).
	HideDetail bool `json:"hide_detail,omitempty"`
	// BoardLines draws the board's cards as one line (', boardcard.go); false or left out
	// draws framed cards, the default.
	BoardLines bool `json:"board_lines,omitempty"`
	// ListLines draws the list one line per task (', listLines in view.go); false or left
	// out draws two lines per task, the default. Apart from BoardLines.
	ListLines bool `json:"list_lines,omitempty"`
	// KeysNotice: the window that tells the keys changed was closed, or is not for this user
	// (keysnotice.go).
	KeysNotice bool `json:"keys_notice,omitempty"`
}

type layoutLoadedMsg layoutState

func (m *Model) loadLayout() tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		var l layoutState
		if v, err := st.ViewState().LayoutState(m.ctx); err == nil && v != "" {
			_ = json.Unmarshal([]byte(v), &l)
		}
		return layoutLoadedMsg(l)
	}
}

func (m *Model) applyLayout(l layoutLoadedMsg) {
	if slices.Contains(detailRatios, l.DetailRatio) {
		m.detailRatio = l.DetailRatio
	}
	m.hideSidebar = l.HideSidebar
	m.desk.seen = max(m.desk.seen, l.DeskSeen)
	if slices.Contains(boardColumnWidths, l.BoardColumn) {
		m.board.colW = l.BoardColumn
	}
	m.hideDetail = l.HideDetail
	m.board.lines = l.BoardLines
	m.list.lines = l.ListLines
	m.keysTold = m.keysTold || l.KeysNotice
	m.ensureListVisible() // (the rows' heights changed)
	m.fixDetailFocus()    // moved to the detail before the layout arrived
}

// detailPaneToggleable reports whether the screen has a detail pane next to the list that
// \ can hide: not on the board, the timeline, the calendar, the full-screen detail or a
// narrow terminal.
func (m *Model) detailPaneToggleable() bool {
	return !m.zoom && !m.narrow() && !m.boardActive() && !m.timelineActive() && !m.calendarActive()
}

// detailWidthKeys reports whether the keys of the detail's width are its own here: in verbs
// { and } are the columns' on the board and the days' on the timeline.
func (m *Model) detailWidthKeys() bool {
	return !m.verbs() || m.zoom || !m.boardActive() && !m.timelineActive()
}

// detailHidden reports whether the detail pane next to the list is hidden now. Everything
// that changes with \ (paneWidths, the header, tab, l, < / >) asks this.
func (m *Model) detailHidden() bool {
	return (m.hideDetail || m.listZoomed()) && m.detailPaneToggleable()
}

// listZoomed reports whether the list is shown alone on the whole screen now (Z, not
// remembered). A narrow terminal shows one pane at a time anyway.
func (m *Model) listZoomed() bool { return m.listZoom && !m.narrow() }

// toggleListZoom shows the list alone on the whole screen, or goes back to the panes as
// they were (Z, list_zoom; openspec list-zoom design.md 4.1, 7 章). Nothing remembered
// changes: hideSidebar, hideDetail and detailRatio stay, and the layout is not saved.
func (m *Model) toggleListZoom() tea.Cmd {
	switch {
	case m.listZoom:
		m.listZoom = false
	case m.narrow():
		m.status = tListZoomNarrow.In(m.lang)
	default:
		m.listZoom = true
		m.focus = paneList
	}
	return nil
}

// fixListZoomFocus keeps the focus on the list while it is shown alone (the other panes
// are not drawn).
func (m *Model) fixListZoomFocus() {
	if m.listZoomed() && !m.zoom && m.focus != paneList {
		m.focus = paneList
	}
}

// listZoomBackKey is the key the header tells to leave the list's full screen: list_zoom's
// first direct key, or esc when it has none ([keys] took Z elsewhere or bound it to none).
func (m *Model) listZoomBackKey() string {
	for _, a := range m.withBindings(m.actions()) {
		if a.id != "list_zoom" {
			continue
		}
		for _, k := range a.shortcut { // the first that is not empty (["", "x"]: x; #308)
			if k != "" {
				return k
			}
		}
	}
	return "esc"
}

// fixDetailFocus leaves no focus on a detail pane that is not shown.
func (m *Model) fixDetailFocus() {
	if m.detailHidden() && m.focus == paneDetail {
		m.focus = paneList
	}
}

// toggleListLines switches the list between two lines and one line per task (', list_lines,
// openspec tui-charm design-2.md 4 章) and remembers it.
func (m *Model) toggleListLines() tea.Cmd {
	m.list.lines = !m.list.lines
	m.status = tListShownTwo.In(m.lang)
	if m.list.lines {
		m.status = tListShownOne.In(m.lang)
	}
	m.ensureListVisible()
	return m.saveLayout()
}

func (m *Model) saveLayout() tea.Cmd {
	b, _ := json.Marshal(layoutState{DetailRatio: m.detailRatio, HideSidebar: m.hideSidebar, DeskSeen: m.desk.seen, BoardColumn: m.savedBoardColumn(), HideDetail: m.hideDetail, BoardLines: m.board.lines, ListLines: m.list.lines, KeysNotice: m.keysTold})
	st := m.deps.App
	return func() tea.Msg {
		_ = st.ViewState().SetLayoutState(m.ctx, string(b))
		return nil
	}
}

// savedBoardColumn is the column width to remember: 0 (left out of the JSON) for the
// automatic width, when no step is chosen.
func (m *Model) savedBoardColumn() int {
	if m.boardColumnAuto() {
		return 0
	}
	return m.board.colW
}

func (m *Model) layoutKey(key string) tea.Cmd {
	// b, \, < and > leave the list's full screen and change nothing remembered (design.md
	// 4.3); in the full-screen detail opened from it they work as ever
	if m.listZoomed() && !m.zoom {
		m.listZoom = false
		m.status = tListZoomEnded.In(m.lang)
		return nil
	}
	i := slices.Index(detailRatios, m.detailRatio)
	if (key == "<" || key == ">") && m.detailHidden() {
		m.hideDetail = false // show the hidden detail as it was, not wider or narrower
		key = ""
	}
	switch key {
	case "\\":
		m.hideDetail = !m.hideDetail
		m.fixDetailFocus()
	case ">":
		if i < len(detailRatios)-1 {
			m.detailRatio = detailRatios[i+1]
		}
	case "<":
		if i > 0 {
			m.detailRatio = detailRatios[i-1]
		}
	case "b":
		m.hideSidebar = !m.hideSidebar
		if m.hideSidebar && m.focus == paneSidebar {
			m.focus = paneList
		}
	}
	m.status = ""
	return m.saveLayout()
}

// syncDetailWidth resizes the detail viewport when the layout changed (and re-wraps it).
func (m *Model) syncDetailWidth() {
	if m.width == 0 || ((m.boardActive() || m.timelineActive()) && !m.zoom) {
		return
	}
	_, _, dw := m.paneWidths()
	if dw == 0 {
		return
	}
	if m.sizeDetail(dw, m.listHeight()) {
		m.refreshDetailView()
	} else {
		m.fitDetail()
	}
}
