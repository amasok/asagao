package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on the windows of Issue #326 stage 1.

func keyEnter() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter} }

// enter pressed again on a comment before the answer: one is sent.
func TestAttackCommentEnterTwiceSendsOne(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{})
		h.key("c")
		h.typeText("一度だけ")
		_, first := h.m.Update(keyEnter())
		_, second := h.m.Update(keyEnter())
		h.run(first)
		h.run(second)
		if ops := h.ops(); len(ops) != 1 {
			t.Errorf("%s: %+v", keymap, ops)
		}
	}
}

// Text typed as ⌂ (comment, and its editor) is never queued for Asana.
func TestAttackLocalCommentNeverToAsana(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		var edit func(string) string
		h := verbsHarness(t, i18n.Ja, keymap, 160, 40, Deps{RunEditor: func(path string, done func(error) tea.Msg) tea.Cmd {
			return fakeEditor(t, func(s string) string { return edit(s) })(path, done)
		}})
		h.key("c", "tab")
		h.typeText("内緒 @佐藤")
		if len(h.m.candidates()) != 0 {
			t.Errorf("%s: candidates on ⌂", keymap)
		}
		h.key("enter")
		if len(h.ops()) != 0 {
			t.Errorf("%s: queued %+v", keymap, h.ops())
		}
		if keymap == settings.KeymapClassic {
			continue
		}
		edit = func(s string) string { return s + "\nエディタで足した\n" }
		h.key("c", "tab")
		h.typeText("内緒")
		h.send(ctrl('e'))
		if len(h.ops()) != 0 || h.m.writing() {
			t.Errorf("editor: queued %+v, writing %v, %q", h.ops(), h.m.writing(), h.m.status)
		}
	}
}

// The editor: an empty name makes nothing and keeps what was typed; a failed editor too; a
// comment closed as it was or emptied sends nothing.
func TestAttackEditorMakesNothing(t *testing.T) {
	t.Parallel()
	var edit func(string) string
	var fail error
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{RunEditor: func(path string, done func(error) tea.Msg) tea.Cmd {
		if fail != nil {
			return func() tea.Msg { return done(fail) }
		}
		return fakeEditor(t, func(s string) string { return edit(s) })(path, done)
	}})
	kept := func(what, want, got string) {
		t.Helper()
		if len(h.ops()) != 0 || !h.m.writing() || got != want {
			t.Errorf("%s: %d ops, writing %v, typed %q, status %q", what, len(h.ops()), h.m.writing(), got, h.m.status)
		}
	}
	h.key("a")
	h.typeText("直す 明日")
	edit = func(string) string { return "" }
	h.send(ctrl('e'))
	kept("emptied", "直す 明日", h.m.prompt.input.Value())
	edit = func(s string) string { return strings.Replace(s, "直す", "", 1) }
	h.send(ctrl('e'))
	kept("no name", "直す 明日", h.m.prompt.input.Value())
	fail = fmt.Errorf("exit 1")
	h.send(ctrl('e'))
	kept("failed", "直す 明日", h.m.prompt.input.Value())
	h.key("esc", "esc", "c")
	h.typeText("書きかけ")
	h.send(ctrl('e'))
	kept("comment, failed", "書きかけ", h.m.prompt.area.Value())
	fail = nil
	edit = func(s string) string { return s }
	h.send(ctrl('e'))
	kept("comment, as it was", "書きかけ", h.m.prompt.area.Value())
	edit = func(string) string { return "  \n\n" }
	h.send(ctrl('e'))
	kept("comment, emptied", "書きかけ", h.m.prompt.area.Value())
}

// A name in a mention cannot make another link or another mention.
func TestAttackMentionNames(t *testing.T) {
	t.Parallel()
	for i, name := range []string{
		`zz](asana:user:yamada) [@x`, `zz [evil](https://evil.example)`, `zz<a href="x">`, "zz`code` *b* _i_ ~s~", `zz\`, `zz&amp;&lt;b&gt;`,
		"zz\nline\x1b[31m", `zz (paren)`, `zz!![img](x)`, `zz https://evil.example/a_b`, `zz@example.com`,
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			st := boardStore(t)
			if err := st.UpsertUsers(context.Background(), []asana.User{{GID: "987654", Name: name}}); err != nil {
				t.Fatal(err)
			}
			h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
			h.key("c")
			h.typeText("@zz")
			if cs := h.m.candidates(); len(cs) != 1 {
				t.Fatalf("%q: %+v", name, cs)
			}
			h.key("enter")
			h.typeText("end")
			h.key("enter")
			ops := h.ops()
			if len(ops) != 1 {
				t.Fatalf("%q: %+v (status %q, value %q)", name, ops, h.m.status, h.m.prompt.area.Value())
			}
			html := fmt.Sprint(ops[0].Payload)
			if strings.Count(html, "data-asana-gid") != 1 || !strings.Contains(html, `data-asana-gid="987654"`) || strings.Contains(html, "href=\"https://evil") || strings.Contains(html, "<img") || strings.Contains(html, "\x1b") {
				t.Errorf("%q: %s", name, html)
			}
		})
	}
}

// Every size down to nothing: no panic, no line wider than the terminal.
func TestAttackTinyTerminals(t *testing.T) {
	t.Parallel()
	opens := [][]string{{"a"}, {"c"}, {"c", "@"}, {" "}, {" ", "t"}, {" ", "/"}, {"?"}, {"?", "tab"}, {"?", "tab", "tab"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, keys := range opens {
			h := verbsHarness(t, l, settings.KeymapVerbs, 160, 40, Deps{})
			for _, k := range keys {
				if k == "@" {
					h.typeText("@" + map[i18n.Lang]string{i18n.Ja: "佐", i18n.En: "佐"}[l])
					continue
				}
				h.key(k)
			}
			for _, w := range []int{1, 2, 3, 5, 8, 12, 20, 40, 59, 60, 61, 99, 100} {
				for _, ht := range []int{1, 2, 3, 4, 6, 8, 10, 13, 14, 15, 20} {
					h.send(tea.WindowSizeMsg{Width: w, Height: ht})
					lines := strings.Split(h.screen(), "\n")
					if w < 40 || ht < 8 {
						continue // (only no panic)
					}
					if len(lines) > ht {
						t.Errorf("%s %v %dx%d: %d lines", l, keys, w, ht, len(lines))
					}
					for _, s := range lines {
						if ansi.StringWidth(s) > w {
							t.Errorf("%s %v %dx%d: wide %q", l, keys, w, ht, s)
							break
						}
					}
				}
			}
		}
	}
}

// classic: a comment window keeps esc (closes at once) and ctrl+e (end of the line, not the
// editor), and the add window closes on enter.
func TestAttackClassicWindowKeys(t *testing.T) {
	t.Parallel()
	ran := false
	h := verbsHarness(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{RunEditor: func(string, func(error) tea.Msg) tea.Cmd {
		ran = true
		return nil
	}})
	h.key("c")
	h.typeText("あい")
	h.key("left")
	h.send(ctrl('e'))
	h.typeText("う")
	if ran || h.m.prompt.area.Value() != "あいう" {
		t.Errorf("ctrl+e: editor %v, %q", ran, h.m.prompt.area.Value())
	}
	h.key("esc")
	if h.m.writing() {
		t.Error("esc did not close at once")
	}
	h.key("a")
	h.typeText("一件")
	h.key("enter")
	if h.m.writing() || len(h.ops()) != 1 {
		t.Errorf("enter: writing %v, %d ops", h.m.writing(), len(h.ops()))
	}
}

// The clock going back does not leave a question unanswerable.
func TestAttackConfirmClockGoesBack(t *testing.T) {
	t.Parallel()
	now := boardNow
	h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: func() time.Time { return now }})
	h.key(" ", "Z")
	asked := h.m.confirming()
	if asked == nil {
		t.Fatal("nothing asked")
	}
	now = now.Add(-time.Hour)
	h.key("enter")
	if h.m.confirming() == asked {
		t.Error("enter refused after the clock went back")
	}
}
