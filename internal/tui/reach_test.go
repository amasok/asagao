package tui

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// do reaches the action id as a user does: by its key, by the keys of the window it is in, or
// by its name in the space window (DefaultKeys, what asagao keys and the help say).
func (h *harness) do(id string) {
	h.t.Helper()
	a, ok := h.m.actionByID(id)
	if !ok {
		h.t.Fatalf("no action %q", id)
	}
	path := a.menuPath()
	if len(a.shortcut) > 0 {
		path = a.shortcut[0]
	}
	if path == "space /" {
		h.byName(id)
		return
	}
	for _, k := range strings.Fields(path) {
		if k == "space" {
			h.space()
			continue
		}
		h.key(k)
	}
}

// byName does the action id from the search by name of the space window, where every action
// is: on what is under the cursor, wherever its own keys are.
func (h *harness) byName(id string) {
	h.t.Helper()
	a, ok := h.m.actionByID(id)
	if !ok {
		h.t.Fatalf("no action %q", id)
	}
	h.space()
	h.key("/")
	h.typeText(id)
	i := slices.IndexFunc(h.m.moreRows(), func(r windowRow) bool {
		return r.label == a.label || strings.HasSuffix(r.label, " › "+moreLabel(h.m.lang, a))
	})
	if i < 0 {
		h.t.Fatalf("%s is not found by name", id)
	}
	for h.m.win.cursor < i {
		h.key("down")
	}
	h.key("enter")
}

// offers says whether the space window, opened now, can do the action id: what it has is read
// again each time it opens (the plan, the templates).
func (h *harness) offers(id string) bool {
	h.t.Helper()
	a, ok := h.m.actionByID(id)
	if !ok {
		h.t.Fatalf("no action %q", id)
	}
	h.space()
	h.key("/")
	h.typeText(id)
	i := slices.IndexFunc(h.m.moreRows(), func(r windowRow) bool {
		return r.label == a.label || strings.HasSuffix(r.label, " › "+moreLabel(h.m.lang, a))
	})
	if i < 0 {
		h.t.Fatalf("%s is not found by name", id)
	}
	can := h.m.moreRows()[i].act != nil
	h.m.closeOverlay(overlayMenu)
	return can
}

var gapRe = regexp.MustCompile(` {2,}`)

// flat is the screen with every gap two columns wide: what is beside what, at any width.
func (h *harness) flat() string { return gapRe.ReplaceAllString(h.screen(), "  ") }

func screenFits(t *testing.T, s string, w, hgt int, what string) {
	t.Helper()
	lines := strings.Split(s, "\n")
	if len(lines) > hgt {
		t.Errorf("%s: %d lines on a %d-line screen", what, len(lines), hgt)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Errorf("%s: line wider than %d: %q", what, w, l)
			break
		}
	}
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	case "ctrl+f":
		return tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}
	case "ctrl+b":
		return tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

// ctrl presses ctrl and r.
func (h *harness) ctrl(r rune) { h.send(tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}) }

// wantAsk checks the question open for several tasks: what it asks, how many tasks change and
// how many have it already, each of them named with what it has now.
func (h *harness) wantAsk(title string, change, same int) {
	h.t.Helper()
	p := h.m.bulkAsk
	if p == nil {
		h.t.Fatalf("%q should be asked; status %q\n%s", title, h.m.status, h.screen())
	}
	s := h.screen()
	if !strings.Contains(s, title) || len(p.tasks) != change || len(p.all)-len(p.tasks) != same {
		h.t.Fatalf("want %q for %d (%d the same), got %d of %d:\n%s", title, change, same, len(p.tasks), len(p.all), s)
	}
	if p.now != nil && change+same <= askRows && h.m.height >= 24 {
		if n := strings.Count(s, tAskSame.In(h.m.lang)) + strings.Count(s, tAskSameLocal.In(h.m.lang)+"  "); n != same {
			h.t.Fatalf("%d rows say they stay as they are, want %d:\n%s", n, same, s)
		}
	}
}

// addLocal turns the add window open to its local tab.
func (h *harness) addLocal() {
	h.t.Helper()
	for range h.m.prompt.tabs {
		if !h.m.prompt.local {
			h.key("tab")
		}
	}
	if !h.m.prompt.local {
		h.t.Fatalf("no local tab:\n%s", h.screen())
	}
}

// typeDue opens the line for a due date typed, from the window of s.
func (h *harness) typeDue() {
	h.t.Helper()
	h.key("s", "s")
	h.pickLabel(tDueEnter.In(h.m.lang))
	if h.m.prompt.mode != promptDue {
		h.t.Fatalf("no line for the date: %q\n%s", h.m.status, h.screen())
	}
}

// appendTo opens the line that adds after the text field name of the task: s, the field, tab.
func (h *harness) appendTo(name string) {
	h.t.Helper()
	h.key("s")
	i := slices.IndexFunc(h.m.actRows(), func(r windowRow) bool { return r.label == name })
	if i < 0 {
		h.t.Fatalf("no %s in the window:\n%s", name, h.screen())
	}
	h.key(h.m.actRows()[i].key)
	if h.m.prompt.mode != promptFieldAppend { // (a value of several lines is only added to)
		h.key("tab")
	}
	if h.m.prompt.mode != promptFieldAppend || !h.m.prompt.input.Focused() {
		h.t.Fatalf("tab on %s: mode %v, status %q", name, h.m.prompt.mode, h.m.status)
	}
}

// tagPicker opens the chooser of every tag, as ほか N in the window of f does.
func (h *harness) tagPicker() {
	h.t.Helper()
	h.run(h.m.openTagPicker())
	if h.m.picker == nil || !strings.HasPrefix(h.m.picker.title, tTagFilterTitle.In(h.m.lang)) {
		h.t.Fatalf("no chooser of the tags: %q", h.m.status)
	}
}

// moveCardTo puts the selected task in the group (a section, an option, an assignee) named label:
// m m, then the group.
func (h *harness) moveCardTo(label string) {
	h.t.Helper()
	h.key("m", "m")
	if h.m.picker == nil {
		h.t.Fatalf("m m should offer the groups, status %q", h.m.status)
	}
	h.pickLabel(label)
}
