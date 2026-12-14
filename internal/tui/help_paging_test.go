package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The help too high for the screen is in pages turned like the menu's: at 80x24 every
// group and every action shown in it can be reached, and only esc, q and ? close it
// (Issue #232).
func TestHelpPagesReachEverything(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 35}} {
		h := newHarness(t, size[0], size[1])
		h.m.selectInList("t1")
		h.key("?")
		if !h.m.showing(overlayHelp) {
			t.Fatalf("%v: ? did not open the help", size)
		}
		_, _, n := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight())
		if n < 2 {
			t.Fatalf("%v: the help is one page, the test sees no paging", size)
		}
		var seen strings.Builder
		for i := range n {
			s := h.screen()
			if want := tHelpTitlePaged.F(h.m.lang, i+1, n); !strings.Contains(s, want) {
				t.Errorf("%v: page %d does not say %q:\n%s", size, i+1, want, s)
			}
			if !strings.Contains(s, "esc / q / ?") {
				t.Errorf("%v: page %d does not say how to close it:\n%s", size, i+1, s)
			}
			if lines := strings.Split(s, "\n"); len(lines) != size[1] {
				t.Errorf("%v: page %d is %d lines high", size, i+1, len(lines))
			}
			seen.WriteString(s)
			h.key("j")
			if !h.m.showing(overlayHelp) {
				t.Fatalf("%v: j closed the help", size)
			}
		}
		all := seen.String()
		for _, g := range []string{groupTask, groupView, groupProject, groupOther} {
			if title := groupTitle(h.m.lang, g); !strings.Contains(all, title) {
				t.Errorf("%v: the group %q is on no page", size, title)
			}
		}
		for _, a := range h.m.available() {
			// (a label wider than the screen is cut at its end, as any line of a pane)
			if label := []rune(a.label); !strings.Contains(all, string(label[:min(len(label), 12)])) {
				t.Errorf("%v: %q (%s) is on no page", size, a.label, a.id)
			}
		}
		// Round, as the menu: j after the last page is the first; k on the first, the last.
		if _, p, _ := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); p != 0 {
			t.Errorf("%v: after %d pages, page %d", size, n, p+1)
		}
		h.key("k")
		if _, p, _ := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); p != n-1 {
			t.Errorf("%v: k on the first page went to page %d", size, p+1)
		}
		// The other keys of the menu's pages turn the help's too.
		for _, c := range []struct {
			key  string
			code rune
			mod  tea.KeyMod
			want int
		}{
			{"tab", tea.KeyTab, 0, 0}, {"shift+tab", tea.KeyTab, tea.ModShift, n - 1},
			{"pgdown", tea.KeyPgDown, 0, 0}, {"pgup", tea.KeyPgUp, 0, n - 1},
		} {
			h.send(tea.KeyPressMsg{Code: c.code, Mod: c.mod})
			if _, p, _ := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); p != c.want || !h.m.showing(overlayHelp) {
				t.Errorf("%v: %s went to page %d, not %d", size, c.key, p+1, c.want+1)
			}
		}
		// Opened again, from its first page.
		h.key("esc")
		h.key("?")
		if _, p, _ := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); p != 0 {
			t.Errorf("%v: opened again on page %d", size, p+1)
		}
	}
}

// Only esc, q and ? close the help; other keys (an action's key among them) do nothing
// there.
func TestHelpClosesOnlyOnItsKeys(t *testing.T) {
	for _, k := range []string{"esc", "q", "?"} {
		h := newHarness(t, 80, 24)
		h.key("?")
		for _, other := range []string{"x", "a", "u", "~", "enter", "l", "/", "r"} {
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

// One page when everything fits: no page number in the title, j and k stay on it.
func TestHelpOnePageOnALargeScreen(t *testing.T) {
	h := newHarness(t, 300, 120)
	h.key("?")
	if _, _, n := h.m.currentHelpPage(h.m.width, h.m.helpBodyHeight()); n != 1 {
		t.Fatalf("pages = %d", n)
	}
	h.key("j")
	if s := h.screen(); !strings.Contains(s, tHelpTitle.In(h.m.lang)) || strings.Contains(s, "1/1") || !h.m.showing(overlayHelp) {
		t.Errorf("one page:\n%s", s)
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
