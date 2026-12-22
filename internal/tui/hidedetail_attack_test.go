package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// 1. \ works on 手元の動き (the desk's activity list) too, and hides the detail there.
func TestHideDetailAttackDeskActivity(t *testing.T) {
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	ai.task(desk.NewTask{ProjectGID: ai.project("作業メモ"), Name: "直す"})
	h := deskHarness(t, st, 140, 30)
	openScope(t, h, scopeDeskActivity)
	if !h.m.currentScope().kind.deskList() {
		t.Fatalf("not on a desk list: %+v", h.m.currentScope())
	}
	if !offered(h.m, "hide_detail") {
		t.Fatal("\\ should be offered on 手元の動き")
	}
	if !deskActivityAction(action{group: groupView, id: "hide_detail"}) {
		t.Error("deskActivityAction should keep hide_detail")
	}
	h.key("\\")
	if !h.m.detailHidden() {
		t.Fatal("\\ on 手元の動き should hide the detail")
	}
	if _, _, dw := h.m.paneWidths(); dw != 0 {
		t.Errorf("detail width %d, want 0", dw)
	}
	h.key("¥")
	if h.m.detailHidden() {
		t.Error("¥ on 手元の動き should show the detail again")
	}
}

// 2. [keys] hide_detail = "H" moves the key; ActionIDs (asagao keys) lists it; conflicts
// with another action's key are told, the defaults have none.
func TestHideDetailAttackRebind(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.m.deps.KeyBindings = map[string][]string{"hide_detail": {"H"}}
	h.key("\\")
	if h.m.detailHidden() {
		t.Fatal("\\ still hides after rebinding to H")
	}
	h.key("H")
	if !h.m.detailHidden() {
		t.Fatal("H should hide the detail")
	}
	h.key("H")
	if h.m.detailHidden() {
		t.Fatal("H again should show the detail")
	}

	if !slices.Contains(ActionIDs(), "hide_detail") {
		t.Error("ActionIDs lacks hide_detail")
	}
	if c := KeyConflicts(i18n.En, settings.KeymapClassic, nil); len(c) != 0 {
		t.Errorf("default keys conflict: %v", c)
	}
	c := KeyConflicts(i18n.En, settings.KeymapClassic, map[string][]string{"hide_detail": {"b"}})
	if len(c) == 0 || !strings.Contains(strings.Join(c, "\n"), "hide_detail") {
		t.Errorf("hide_detail bound to b (sidebar) should conflict: %v", c)
	}
	c = KeyConflicts(i18n.En, settings.KeymapClassic, map[string][]string{"sidebar": {"\\"}})
	if len(c) == 0 {
		t.Errorf("sidebar bound to \\ should conflict with hide_detail: %v", c)
	}
}

// 3. A narrow terminal with hide_detail remembered stays one pane; tab and l reach the
// detail, and the saved setting is not lost by the narrow screen.
func TestHideDetailAttackNarrowRemembered(t *testing.T) {
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.key("\\")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	if h.m.detailHidden() {
		t.Fatal("hidden on a narrow terminal")
	}
	h.m.focus = paneList
	if _, lw, dw := h.m.paneWidths(); lw != h.m.width || dw != 0 {
		t.Errorf("narrow widths list %d detail %d, want one pane %d", lw, dw, h.m.width)
	}
	selectLeafTask(t, h)
	h.key("tab")
	if h.m.focus != paneDetail {
		t.Errorf("narrow tab: focus %v, want the detail", h.m.focus)
	}
	h.key("tab")
	h.m.focus = paneList
	h.key("l")
	if h.m.focus != paneDetail {
		t.Errorf("narrow l: focus %v, want the detail", h.m.focus)
	}
	if !h.m.hideDetail {
		t.Error("the remembered hide_detail was lost on a narrow terminal")
	}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	if !h.m.detailHidden() {
		t.Error("widened again: the detail should be hidden as remembered")
	}
}

// 4. While hidden the cursor still loads the detail; opened full screen it has its
// content; a resize while hidden leaves the detail's width alone.
func TestHideDetailAttackLoadsWhileHidden(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("\\")
	wBefore := h.m.detail.view.Width()
	h.send(tea.WindowSizeMsg{Width: 150, Height: 32})
	h.send(tea.WindowSizeMsg{Width: 110, Height: 28})
	if got := h.m.detail.view.Width(); got != wBefore {
		t.Errorf("detail width changed while hidden: %d -> %d", wBefore, got)
	}
	if got := h.m.detail.view.Width(); got <= 1 {
		t.Errorf("detail wrapped at one column: %d", got)
	}
	for i, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == "t1" {
			h.m.list.cursor = i
		}
	}
	h.run(h.m.loadDetail("t1"))
	if h.m.detail.task == nil || h.m.detail.task.GID != "t1" {
		t.Fatalf("detail not loaded while hidden: %+v", h.m.detail.task)
	}
	h.key("z")
	if !h.m.zoom {
		t.Fatal("z should open the full-screen detail")
	}
	if s := h.screen(); !strings.Contains(s, "リビング用") {
		t.Errorf("full-screen detail lacks the notes:\n%s", s)
	}
	h.key("esc")
	h.key("\\")
	if h.m.detailHidden() {
		t.Fatal("\\ should show the detail")
	}
	if s := h.screen(); !strings.Contains(s, "リビング用") {
		t.Errorf("the shown detail pane lacks the notes after being hidden:\n%s", s)
	}
}

// 5. Sidebar and detail both hidden: the list is the whole width, tab stays on the list,
// no line is wider than the terminal.
func TestHideDetailAttackBothHidden(t *testing.T) {
	h := projectHarness(t, fixtureStore(t), nil)
	h.key("b", "\\")
	if !h.m.hideSidebar || !h.m.detailHidden() {
		t.Fatalf("sidebar hidden %v, detail hidden %v", h.m.hideSidebar, h.m.detailHidden())
	}
	side, list, dw := h.m.paneWidths()
	if side != 0 || list != h.m.width || dw != 0 {
		t.Errorf("widths %d %d %d, want 0 %d 0", side, list, dw, h.m.width)
	}
	h.m.focus = paneList
	for range 4 {
		h.key("tab")
		if h.m.focus != paneList {
			t.Fatalf("tab moved focus to %v", h.m.focus)
		}
	}
	h.key("shift+tab")
	if h.m.focus != paneList {
		t.Errorf("shift+tab moved focus to %v", h.m.focus)
	}
	for i, l := range strings.Split(ansi.Strip(h.m.render()), "\n") {
		if w := ansi.StringWidth(l); w > h.m.width {
			t.Errorf("line %d is %d wide, terminal %d", i, w, h.m.width)
		}
	}
}

// 6. The saved JSON: hide_detail is kept with the other fields; a JSON without the item
// (an old one) shows the detail; a hidden one is restored on the next start.
func TestHideDetailAttackSavedLayout(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.SetLayoutState(ctx, `{"detail_ratio":40}`); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	if h.m.hideDetail || h.m.detailRatio != 40 {
		t.Fatalf("old JSON: hideDetail %v ratio %d", h.m.hideDetail, h.m.detailRatio)
	}
	h.key("\\")
	saved := savedLayout(t, st)
	if saved["hide_detail"] != true || saved["detail_ratio"] != float64(40) {
		t.Errorf("saved %v, want hide_detail with the ratio kept", saved)
	}
	h2 := projectHarness(t, st, nil)
	if !h2.m.hideDetail || !h2.m.detailHidden() {
		t.Errorf("restart: hideDetail %v hidden %v, want hidden", h2.m.hideDetail, h2.m.detailHidden())
	}
	if err := st.SetLayoutState(ctx, `{"hide_detail":"yes"}`); err != nil {
		t.Fatal(err)
	}
	h3 := projectHarness(t, st, nil) // a wrong type must not crash or hide
	if h3.m.hideDetail {
		t.Error("a non-bool hide_detail hid the detail")
	}
}
