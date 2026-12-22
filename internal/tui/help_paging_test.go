package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The help too high for the screen scrolls: at 80x24 every group and every action shown in
// it can be reached with j, and only esc, q and ? close it (Issue #232).
func TestHelpPagesReachEverything(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 35}} {
		h := newHarness(t, size[0], size[1])
		h.m.selectInList("t1")
		h.key("?")
		if !h.m.showing(overlayHelp) {
			t.Fatalf("%v: ? did not open the help", size)
		}
		if !strings.Contains(h.screen(), "↓ あと ") {
			t.Fatalf("%v: the help fits, the test sees no scrolling", size)
		}
		var seen strings.Builder
		for i := range 300 {
			s := h.screen()
			if !strings.Contains(h.footer(), "esc 閉じる") {
				t.Errorf("%v: line %d does not say how to close it:\n%s", size, i+1, s)
			}
			if lines := strings.Split(s, "\n"); len(lines) != size[1] {
				t.Errorf("%v: line %d: %d lines high", size, i+1, len(lines))
			}
			seen.WriteString(s)
			if !strings.Contains(s, "↓ あと ") {
				break
			}
			h.key("j")
			if !h.m.showing(overlayHelp) {
				t.Fatalf("%v: j closed the help", size)
			}
		}
		all := seen.String()
		for _, g := range []string{groupTask, groupView, groupProject, groupOther} {
			if title := groupTitle(h.m.lang, g); !strings.Contains(all, title) {
				t.Errorf("%v: the group %q is nowhere", size, title)
			}
		}
		for _, a := range h.m.available() {
			if a.key == "" && len(a.shortcut) == 0 { // (in the space window of verbs only)
				continue
			}
			// (a label wider than the screen is cut at its end, as any line of a pane)
			if label := []rune(a.label); !strings.Contains(all, string(label[:min(len(label), 12)])) {
				t.Errorf("%v: %q (%s) is nowhere", size, a.label, a.id)
			}
		}
		// j at the end and k at the start stay; the paging keys scroll by the page.
		end := h.m.help.top
		h.key("j")
		if h.m.help.top != end {
			t.Errorf("%v: j at the end went from %d to %d", size, end, h.m.help.top)
		}
		h.send(tea.KeyPressMsg{Code: tea.KeyPgUp})
		if h.m.help.top >= end {
			t.Errorf("%v: pgup stayed on %d", size, h.m.help.top)
		}
		h.key("g", "k")
		if h.m.help.top != 0 {
			t.Errorf("%v: g went to %d", size, h.m.help.top)
		}
		h.send(tea.KeyPressMsg{Code: tea.KeyPgDown})
		if h.m.help.top == 0 {
			t.Errorf("%v: pgdown stayed", size)
		}
		// Opened again, from its start.
		h.key("esc")
		h.key("?")
		if h.m.help.top != 0 || h.m.help.tab != helpHere {
			t.Errorf("%v: opened again on %+v", size, h.m.help)
		}
	}
}

// Only esc, q and ? close the help; other keys (an action's key among them) do nothing
// there.
func TestHelpClosesOnlyOnItsKeys(t *testing.T) {
	for _, k := range []string{"esc", "q", "?"} {
		h := newHarness(t, 80, 24)
		h.key("?")
		for _, other := range []string{"x", "a", "u", "~", "enter", "l", "r"} {
			h.key(other)
			if !h.m.showing(overlayHelp) || h.m.picker != nil || h.m.search.active || h.m.prompt.mode != promptNone {
				t.Fatalf("%q on the help: overlay %d picker %v", other, h.m.overlay, h.m.picker != nil)
			}
		}
		h.key(k)
		if h.m.overlay != overlayNone {
			t.Errorf("%s did not close the help: overlay %d", k, h.m.overlay)
		}
	}
}

// Everything fits: nothing says there is more, and j stays.
func TestHelpFitsALargeScreen(t *testing.T) {
	h := newHarness(t, 300, 120)
	h.key("?", "j")
	if s := h.screen(); !strings.Contains(s, "[この画面]") || strings.Contains(s, "↓ あと") || h.m.help.top != 0 {
		t.Errorf("top %d:\n%s", h.m.help.top, s)
	}
}

// u alone does nothing to a local task or an Asana task: send and copy are ~ (space ^),
// and space u is the assignee, "x / space x" being the same (Issue #232).
func TestUIsNotSendOrCopy(t *testing.T) {
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.m.selectInList("t1")
	before := len(h.ops())
	h.key("u")
	if h.m.picker != nil || len(h.ops()) != before {
		t.Errorf("u on an Asana task: picker %+v", h.m.picker)
	}
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("u")
	if h.m.picker != nil || len(h.ops()) != before {
		t.Errorf("u on a local task: picker %+v", h.m.picker)
	}
	h.key("~")
	if s := h.pickerText(); !strings.Contains(s, "マイタスク") {
		t.Errorf("~ on a local task does not ask where to: %q (%s)", s, h.m.status)
	}
}
