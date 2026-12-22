package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The list shown alone with Z (Issue #306, openspec list-zoom).

type widths struct{ side, list, detail int }

func paneW(h *harness) widths {
	s, l, d := h.m.paneWidths()
	return widths{s, l, d}
}

func rawLayout(t *testing.T, st *store.Store) string {
	t.Helper()
	raw, err := st.LayoutState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// remembered is what the layout keys remember (none of it changes with Z).
type remembered struct {
	hideSidebar, hideDetail bool
	ratio                   int
}

func rememberedOf(m *Model) remembered {
	return remembered{m.hideSidebar, m.hideDetail, m.detailRatio}
}

func backspace(h *harness) { h.send(tea.KeyPressMsg{Code: tea.KeyBackspace}) }

// quits reports whether key, sent now, quits (the command returns tea.QuitMsg).
func quits(h *harness, k tea.KeyPressMsg) bool {
	_, cmd := h.m.Update(k)
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// Z shows the list alone, Z again goes back to the panes as they were (the widths changed
// with < / > too); esc, backspace and q go back as well, and q does not quit.
func TestListZoomTogglesAndBack(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key(">") // a ratio not the default
	before := paneW(h)
	if before.side == 0 || before.detail == 0 {
		t.Fatalf("three panes at first: %+v", before)
	}
	h.key("Z")
	if got := paneW(h); got != (widths{0, h.m.width, 0}) {
		t.Fatalf("Z: widths %+v, want the list alone %d", got, h.m.width)
	}
	s := h.screen()
	if !strings.Contains(s, "[一覧だけ · Z で戻る]") {
		t.Errorf("no [一覧だけ · Z で戻る] in the header:\n%s", s)
	}
	if strings.Contains(s, "[詳細なし]") {
		t.Errorf("[詳細なし] shown with the list alone:\n%s", s)
	}
	h.key("Z")
	if got := paneW(h); got != before {
		t.Fatalf("Z again: widths %+v, want %+v", got, before)
	}
	if strings.Contains(h.screen(), "[一覧だけ") {
		t.Error("the mark stays after going back")
	}

	h.key("Z", "esc")
	if h.m.listZoom || paneW(h) != before {
		t.Errorf("esc: listZoom %v widths %+v, want %+v", h.m.listZoom, paneW(h), before)
	}
	h.key("Z")
	backspace(h)
	if h.m.listZoom || paneW(h) != before {
		t.Errorf("backspace: listZoom %v widths %+v", h.m.listZoom, paneW(h))
	}
	h.key("Z")
	if quits(h, tea.KeyPressMsg{Code: 'q', Text: "q"}) {
		t.Fatal("q with the list alone quit")
	}
	if h.m.listZoom || paneW(h) != before {
		t.Errorf("q: listZoom %v widths %+v", h.m.listZoom, paneW(h))
	}
}

// Nothing remembered changes: \ and b hidden before Z stay hidden (layoutKey ends the full
// screen first), and the stored layout is not written by Z, nor by b \ < > while alone.
func TestListZoomRemembersNothing(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.key("\\")
	h.key("Z", ">")
	if h.m.listZoom {
		t.Fatal("> with the list alone should end it")
	}
	if !h.m.hideDetail || !h.m.detailHidden() {
		t.Errorf("> with the list alone showed the hidden detail: hideDetail %v", h.m.hideDetail)
	}
	h.key("\\") // show the detail again
	h.key("b")
	stored := rawLayout(t, st)
	h.key("Z", "h")
	if !h.m.hideSidebar || h.m.focus != paneList {
		t.Errorf("h with the list alone: hideSidebar %v focus %v", h.m.hideSidebar, h.m.focus)
	}
	if got := rawLayout(t, st); got != stored {
		t.Errorf("h with the list alone wrote the layout: %q, was %q", got, stored)
	}
	h.key("Z")
	if h.m.listZoom {
		t.Fatal("Z did not end")
	}
	if !h.m.hideSidebar {
		t.Error("the sidebar hidden with b came back")
	}
	h.key("b") // show the sidebar again

	stored = rawLayout(t, st)
	was := rememberedOf(h.m)
	for _, k := range []string{"b", "\\", "<", ">"} {
		h.key("Z")
		if !h.m.listZoom {
			t.Fatalf("Z before %s did not zoom", k)
		}
		h.key(k)
		if h.m.listZoom {
			t.Errorf("%s did not end the list alone", k)
		}
		if got := rememberedOf(h.m); got != was {
			t.Errorf("%s changed what is remembered: %+v, was %+v", k, got, was)
		}
		if !strings.Contains(h.m.status, "一覧の全画面を終えました") {
			t.Errorf("%s: status %q", k, h.m.status)
		}
	}
	h.key("Z", "Z")
	if got := rememberedOf(h.m); got != was {
		t.Errorf("Z Z changed what is remembered: %+v, was %+v", got, was)
	}
	if got := rawLayout(t, st); got != stored {
		t.Errorf("the stored layout changed: %q, was %q", got, stored)
	}
}

// esc takes the marks off first and the search next; backspace the search; q skips the
// search, ends the list alone and does not quit.
func TestListZoomEscOrder(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("V", "Z")
	if len(h.m.markedTasks()) == 0 || !h.m.listZoom {
		t.Fatalf("marks %d listZoom %v", len(h.m.markedTasks()), h.m.listZoom)
	}
	h.key("esc")
	if len(h.m.markedTasks()) != 0 || !h.m.listZoom {
		t.Fatalf("esc with marks: marks %d listZoom %v, want the marks off only", len(h.m.markedTasks()), h.m.listZoom)
	}
	h.key("esc")
	if h.m.listZoom {
		t.Fatal("esc again should end the list alone")
	}

	search := func() {
		h.key("/")
		typeText(h, "契約")
		h.key("enter")
		if h.m.search.query == "" {
			t.Fatal("no search")
		}
	}
	search()
	h.key("Z", "esc")
	if h.m.search.query != "" || !h.m.listZoom {
		t.Fatalf("esc with a search: query %q listZoom %v", h.m.search.query, h.m.listZoom)
	}
	h.key("esc")
	if h.m.listZoom {
		t.Fatal("esc after the search should end the list alone")
	}
	search()
	h.key("Z")
	backspace(h)
	if h.m.search.query != "" || !h.m.listZoom {
		t.Fatalf("backspace with a search: query %q listZoom %v", h.m.search.query, h.m.listZoom)
	}
	backspace(h)
	if h.m.listZoom {
		t.Fatal("backspace after the search should end the list alone")
	}
	search()
	h.key("Z")
	if quits(h, tea.KeyPressMsg{Code: 'q', Text: "q"}) {
		t.Fatal("q with a search and the list alone quit")
	}
	if h.m.listZoom || h.m.search.query == "" {
		t.Errorf("q: listZoom %v query %q, want ended with the search kept", h.m.listZoom, h.m.search.query)
	}
}

// The full-screen detail opened from the list alone closes back to the list alone; b in
// it changes the sidebar as ever and the list stays alone.
func TestListZoomDetailFullScreen(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("Z")
	for _, k := range []string{"enter", "l", "z"} {
		selectLeafTask(t, h)
		h.key(k)
		if !h.m.zoom {
			t.Fatalf("%s did not open the full-screen detail", k)
		}
		if got := paneW(h); got != (widths{0, 0, h.m.width}) {
			t.Errorf("%s: widths %+v", k, got)
		}
		if strings.Contains(h.screen(), "[一覧だけ") {
			t.Errorf("%s: the list mark over the full-screen detail", k)
		}
		if offered(h.m, "list_zoom") {
			t.Errorf("%s: Z offered in the full-screen detail", k)
		}
		h.key("esc")
		if h.m.zoom || !h.m.listZoom || paneW(h) != (widths{0, h.m.width, 0}) || h.m.focus != paneList {
			t.Fatalf("%s esc: zoom %v listZoom %v widths %+v focus %v", k, h.m.zoom, h.m.listZoom, paneW(h), h.m.focus)
		}
	}

	selectLeafTask(t, h)
	h.key("z")
	side := h.m.hideSidebar
	h.key("b")
	if h.m.hideSidebar == side || !h.m.listZoom {
		t.Errorf("b in the full-screen detail: hideSidebar %v (was %v) listZoom %v", h.m.hideSidebar, side, h.m.listZoom)
	}
	h.key("b", "esc")

	h.key("v") // board
	if !h.m.boardActive() {
		t.Fatal("no board")
	}
	h.key("enter")
	if !h.m.zoom {
		t.Fatal("enter on the board did not open the full-screen detail")
	}
	h.key("esc")
	if h.m.zoom || !h.m.listZoom || paneW(h) != (widths{0, h.m.width, 0}) {
		t.Errorf("board esc: zoom %v listZoom %v widths %+v", h.m.zoom, h.m.listZoom, paneW(h))
	}
}

// A narrow terminal: Z only tells why; narrowed while alone it ends the full screen and
// shows one pane (no mark), and widened again the panes come back, not the list alone
// (#308); Z while narrow only tells why again.
func TestListZoomNarrow(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	h.key("Z")
	if h.m.listZoom {
		t.Fatal("Z on a narrow terminal set listZoom")
	}
	if !strings.Contains(h.m.status, "100 桁以上") {
		t.Errorf("status %q, want the narrow note", h.m.status)
	}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.key("Z")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	if h.m.listZoom || h.m.listZoomed() {
		t.Fatalf("narrowed: listZoom %v zoomed %v, want ended", h.m.listZoom, h.m.listZoomed())
	}
	if got := paneW(h); got != (widths{0, 80, 0}) {
		t.Errorf("narrow widths %+v, want one pane", got)
	}
	if strings.Contains(h.screen(), "[一覧だけ") {
		t.Error("the mark on a narrow terminal")
	}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	if h.m.listZoom {
		t.Error("widened: the list is alone again")
	}
	if got := paneW(h); got.side == 0 || got.list == 120 {
		t.Errorf("widened: widths %+v, want the panes back", got)
	}
	if strings.Contains(h.screen(), "[一覧だけ") {
		t.Error("widened: the mark is back")
	}
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	h.key("Z")
	if h.m.listZoom || !strings.Contains(h.m.status, "100 桁以上") {
		t.Errorf("Z while narrow: listZoom %v status %q", h.m.listZoom, h.m.status)
	}
}

// The board, the timeline and the calendar take the whole width; v keeps the list alone.
func TestListZoomOtherViews(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("v") // board
	h.key("Z")
	for i, name := range []string{"board", "timeline", "calendar", "list"} {
		if i > 0 {
			h.key("v")
		}
		if !h.m.listZoom {
			t.Fatalf("%s: v ended the list alone", name)
		}
		if got := paneW(h); got.side != 0 || got.list != h.m.width {
			t.Errorf("%s: widths %+v, want the whole width", name, got)
		}
		if !strings.Contains(h.screen(), "[一覧だけ") {
			t.Errorf("%s: no mark", name)
		}
	}
}

// The focus goes to the list with Z and stays there: tab, h on a top-level task, h on the
// board's first column, and an open request moving it elsewhere.
func TestListZoomFocus(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.m.focus = paneSidebar
	h.key("Z")
	if h.m.focus != paneList || !h.m.listZoom {
		t.Fatalf("Z from the sidebar: focus %v listZoom %v", h.m.focus, h.m.listZoom)
	}
	h.key("Z")
	h.m.focus = paneDetail
	h.key("Z")
	if h.m.focus != paneList {
		t.Fatalf("Z from the detail: focus %v", h.m.focus)
	}
	for range 3 {
		h.key("tab")
		if h.m.focus != paneList {
			t.Fatalf("tab moved to %v", h.m.focus)
		}
		h.send(keyMsg("shift+tab"))
		if h.m.focus != paneList {
			t.Fatalf("shift+tab moved to %v", h.m.focus)
		}
	}
	sidebar := h.m.hideSidebar
	h.key("g", "h")
	if h.m.focus != paneList || h.m.hideSidebar != sidebar {
		t.Errorf("h: focus %v hideSidebar %v", h.m.focus, h.m.hideSidebar)
	}
	h.key("v") // board
	h.m.board.col = 0
	h.key("h")
	if h.m.focus != paneList || h.m.hideSidebar != sidebar || !h.m.listZoom {
		t.Errorf("board h: focus %v hideSidebar %v listZoom %v", h.m.focus, h.m.hideSidebar, h.m.listZoom)
	}
	// a message moving the focus away (as an open request may) is put back by Update
	h.m.focus = paneSidebar
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	if h.m.focus != paneList {
		t.Errorf("after Update: focus %v, want the list", h.m.focus)
	}
}

// The local lists (手元の動き) offer Z too.
func TestListZoomDeskList(t *testing.T) {
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	ai.task(desk.NewTask{ProjectGID: ai.project("作業メモ"), Name: "直す"})
	h := deskHarness(t, st, 140, 30)
	openScope(t, h, scopeDeskActivity)
	if !offered(h.m, "list_zoom") {
		t.Fatal("Z not offered on 手元の動き")
	}
	h.key("Z")
	if got := paneW(h); got != (widths{0, 140, 0}) {
		t.Errorf("widths %+v, want the list alone", got)
	}
}

// [keys]: one who bound Z elsewhere keeps it there with no conflict, and the header tells
// esc; list_zoom rebound is told in the header.
func TestListZoomKeys(t *testing.T) {
	b := map[string][]string{"delete_task": {"Z"}}
	if c := KeyConflicts(i18n.Ja, settings.KeymapClassic, b); len(c) != 0 {
		t.Errorf("delete_task = Z conflicts: %v", c)
	}
	h := projectHarness(t, fixtureStore(t), nil)
	h.m.deps.KeyBindings = b
	if offered(h.m, "list_zoom") {
		for _, a := range h.m.available() {
			if a.id == "list_zoom" && len(a.shortcut) > 0 {
				t.Errorf("list_zoom keeps %v with Z bound to delete_task", a.shortcut)
			}
		}
	}
	selectLeafTask(t, h)
	h.key("Z")
	if h.m.listZoom {
		t.Fatal("Z bound to delete_task zoomed the list")
	}
	if h.m.picker == nil || h.m.picker.kind != pickDeleteTask {
		t.Errorf("Z did not ask to delete:\n%s", h.screen())
	}
	h.key("esc")
	h.m.listZoom = true // (another way in)
	if s := h.screen(); !strings.Contains(s, "[一覧だけ · esc で戻る]") {
		t.Errorf("header without a key:\n%s", s)
	}
	h.m.listZoom = false

	h.m.deps.KeyBindings = map[string][]string{"list_zoom": {"ctrl+w"}}
	h.key("Z")
	if h.m.listZoom {
		t.Fatal("Z still zooms after rebinding")
	}
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if !h.m.listZoom {
		t.Fatal("ctrl+w did not zoom")
	}
	if s := h.screen(); !strings.Contains(s, "[一覧だけ · ctrl+w で戻る]") {
		t.Errorf("header with ctrl+w:\n%s", s)
	}
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if h.m.listZoom {
		t.Error("ctrl+w again did not go back")
	}

	// An empty key first: the header tells the first key that is not empty (#308).
	h.m.deps.KeyBindings = map[string][]string{"list_zoom": {"", "ctrl+w"}}
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if !h.m.listZoom {
		t.Fatal("ctrl+w did not zoom")
	}
	if s := h.screen(); !strings.Contains(s, "[一覧だけ · ctrl+w で戻る]") {
		t.Errorf("header with [\"\", \"ctrl+w\"]:\n%s", s)
	}
	h.send(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	h.m.deps.KeyBindings = map[string][]string{"list_zoom": {""}}
	h.m.listZoom = true
	if s := h.screen(); !strings.Contains(s, "[一覧だけ · esc で戻る]") {
		t.Errorf("header with only an empty key:\n%s", s)
	}
}

// The layout saved while the list is alone starts with three panes again.
func TestListZoomNotRestored(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.key("Z", "'") // ' saves the layout
	if !h.m.listZoom {
		t.Fatal("' ended the list alone")
	}
	if strings.Contains(rawLayout(t, st), "zoom") {
		t.Errorf("saved layout %q has the full screen", rawLayout(t, st))
	}
	h2 := projectHarness(t, st, nil)
	if h2.m.listZoom {
		t.Fatal("restarted with the list alone")
	}
	if got := paneW(h2); got.side == 0 || got.detail == 0 {
		t.Errorf("restart widths %+v, want three panes", got)
	}
}

// The direct keys offered at once never share a key, in each place: the list, the board,
// the calendar, the sidebar and the detail pane; Z is among them.
func TestListZoomDirectKeysUnique(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	check := func(where string) {
		t.Helper()
		seen := map[string]string{}
		for _, a := range h.m.available() {
			for _, s := range a.shortcut {
				if o, dup := seen[s]; dup {
					t.Errorf("%s: %q is both %s and %s", where, s, o, a.id)
				}
				seen[s] = a.id
			}
		}
		if seen["Z"] != "list_zoom" {
			t.Errorf("%s: Z is %q, want list_zoom", where, seen["Z"])
		}
	}
	check("list")
	h.m.focus = paneSidebar
	check("sidebar")
	h.m.focus = paneDetail
	check("detail")
	h.m.focus = paneList
	h.key("v")
	check("board")
	h.key("v", "v")
	if !h.m.calendarActive() {
		t.Fatal("no calendar")
	}
	check("calendar")
}
