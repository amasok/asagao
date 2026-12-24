package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// What is written locally on an Asana task is seen at once (Issue #326): from its detail the
// ⌂ tab comes with it selected; from the list the bottom line says where it is.

// wantWritten fails unless the ⌂ tab of task g is shown with the comment text selected.
func (h *harness) wantWritten(g, text string) {
	h.t.Helper()
	_, c := h.m.anchorItem(h.m.anchorView.cursor)
	if !h.m.localFocused() || h.m.detail.task.GID != g || c == nil || c.TextMD != text || !strings.Contains(h.screen(), "│ "+text) {
		h.t.Errorf("%q is not shown and selected (tab %v, %+v):\n%s", text, h.m.shownTab(), c, h.screen())
	}
}

func TestLocalCommentFromDetailIsShown(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for name, tabs := range map[string]int{"fields": 0, "comments": 1, "local": 2} {
			for _, editor := range []bool{false, true} {
				h := verbsHarness(t, i18n.Ja, keymap, 100, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + "\n続き\n" })})
				h.key("enter")
				for range tabs {
					h.key("]")
				}
				h.key("c")
				if tabs < 2 {
					h.key("tab")
				}
				h.typeText("手元の控え")
				want := "手元の控え"
				if editor && keymap == settings.KeymapVerbs {
					h.send(ctrl('e'))
					want += "\n\n続き"
				} else {
					h.key("enter")
				}
				t.Log(keymap, name, editor)
				if want == "手元の控え" {
					h.wantWritten("login", want)
				} else if _, c := h.m.anchorItem(h.m.anchorView.cursor); !h.m.localFocused() || c == nil || c.TextMD != want {
					t.Errorf("written in the editor: %+v\n%s", c, h.screen())
				}
				if !strings.Contains(h.m.status, "ローカルの会話に書きました") || len(h.ops()) != 0 {
					t.Errorf("status %q, ops %+v", h.m.status, h.ops())
				}
			}
		}
	}
}

// C on the ⌂ tab of classic, with the selection elsewhere.
func TestLocalCommentByEditorIsSelected(t *testing.T) {
	t.Parallel()
	h := verbsHarness(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + "二つめ\n" })})
	h.key("enter", "]", "]", "c")
	h.typeText("一つめ")
	h.key("enter", "g", "C")
	h.wantWritten("login", "二つめ")
}

// What was just written is what is selected, not a comment that came after it; and a read
// begun before it was written does not lose it.
func TestLocalCommentSelectedAmongOthers(t *testing.T) {
	t.Parallel()
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
	h.key("enter")
	old := h.m.loadAnchor("login")() // (before anything is there)
	add := h.m.addAnchorComment("login", "わたしの")
	done := add()
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).AddComment(context.Background(), "login", "あとから"); err != nil {
		t.Fatal(err)
	}
	_, read := h.m.Update(done)
	h.send(old)
	h.run(read)
	h.wantWritten("login", "わたしの")
	h.key("j") // the user moved: a later read does not take it back
	h.run(h.m.loadAnchor("login"))
	h.wantWritten("login", "あとから")
}

func TestLocalCommentFromListSaysWhere(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for l, want := range map[i18n.Lang]string{
			i18n.Ja: "ローカルに書きました（Asana には送りません）— 詳細の ⌂ ローカル で見られます",
			i18n.En: "Wrote it locally (not sent to Asana) — see the tab ⌂ Local of its detail",
		} {
			h := verbsHarness(t, l, keymap, 80, 24, Deps{})
			h.key("c", "tab")
			h.typeText("控え")
			h.key("enter")
			if h.m.inDetail() || !strings.Contains(h.screen(), want) {
				t.Errorf("%s: %q is not whole on\n%s", keymap, want, h.screen())
			}
			if w := ansi.StringWidth(want) + 1; w > 80 {
				t.Errorf("%d columns", w)
			}
		}
	}
}

// Another task is shown by the time it is saved: the detail stays on it.
func TestLocalCommentNotShownOnAnotherTask(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{})
		h.key("enter")
		add := h.m.addAnchorComment("login", "控え")
		h.key("esc", "j", "enter")
		g := h.m.detail.task.GID
		if g == "login" || !h.m.inDetail() {
			t.Fatalf("still on %s", g)
		}
		h.run(add)
		if h.m.shownTab() != tabFields || h.m.detail.task.GID != g || !strings.Contains(h.m.status, "詳細の ⌂ ローカル で見られます") {
			t.Errorf("%s: tab %v of %s, status %q", keymap, h.m.shownTab(), h.m.detail.task.GID, h.m.status)
		}
	}
}

// Not saved: the tab stays, and the text is kept in a file.
func TestLocalCommentNotSavedStays(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{})
		h.key("enter", "c", "tab")
		long := strings.Repeat("長", desk.MaxTextLen+1)
		h.send(tea.PasteMsg{Content: long})
		h.key("enter")
		if h.m.shownTab() != tabFields {
			t.Errorf("%s: turned to %v", keymap, h.m.shownTab())
		}
		if got := keptFile(t, h.m.status); !strings.Contains(got, long) {
			t.Errorf("%s: kept %d bytes", keymap, len(got))
		}
		leftIsSaid(t, h)
	}
}

// A local subtask added in the detail: the ⌂ tab has it selected, and the window of verbs
// stays open for the next one.
func TestLocalSubtaskFromDetailIsShown(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for _, editor := range []bool{false, true} {
			if editor && keymap == settings.KeymapClassic {
				continue // (ctrl+e goes to the end of the line)
			}
			h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + "\n本文\n" })})
			if keymap == settings.KeymapClassic {
				h.key("enter", "S", "tab")
			} else { // (its window has a local subtask for an Asana task put in a local project)
				d := h.m.deps.App.Desk(h.m.deps.Now)
				p, err := d.CreateProject(context.Background(), desk.NewProject{Name: "控えの置き場"})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.LinkTasks(context.Background(), []string{"login"}, p, ""); err != nil {
					t.Fatal(err)
				}
				h.run(h.m.reloadShown())
				h.openScopeOf(p)
				h.m.selectInList("login")
				h.key("enter", "a", "tab")
			}
			if !h.m.localWrite() || h.m.shownTab() != tabFields || h.m.detail.task.GID != "login" {
				t.Fatalf("%s: not in 項目 with the local window:\n%s", keymap, h.screen())
			}
			names := []string{"一つめ"}
			if keymap == settings.KeymapVerbs {
				names = append(names, "二つめ")
			}
			for _, n := range names {
				h.typeText(n)
				if editor {
					h.send(ctrl('e'))
				} else {
					h.key("enter")
				}
			}
			if keymap == settings.KeymapVerbs {
				if !h.m.writing() || !h.m.localWrite() {
					t.Errorf("the window closed")
				}
				h.key("esc")
			}
			last := names[len(names)-1]
			s, _ := h.m.anchorItem(h.m.anchorView.cursor)
			if !h.m.localFocused() || s == nil || s.Name != last || !strings.Contains(h.screen(), last) || len(h.ops()) != 0 {
				t.Errorf("%s, editor %v: %q is not shown and selected (%+v, ops %+v, status %q):\n%s", keymap, editor, last, s, h.ops(), h.m.status, h.screen())
			}
		}
	}
}

// Closing the brief's editor without writing, where there is none, leaves nothing.
func TestBriefClosedLeavesNoFile(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	h := overviewHarness(t, briefStoreWith(t, nil), func(s string) string { return s })
	h.key(" ", "O", "b")
	left, err := os.ReadDir(os.TempDir())
	for _, f := range left {
		if strings.HasPrefix(f.Name(), "asagao-brief-") {
			t.Errorf("left %s", f.Name())
		}
	}
	if err != nil || h.m.status != tEditNoChange.In(h.m.lang) {
		t.Errorf("status %q, %v", h.m.status, err)
	}
}
