package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Keys given to the agent's window do not reach the list behind it, and another process's
// open does not move away from it.
func TestAskWindowAttackKeepsItsKeys(t *testing.T) {
	t.Parallel()
	h, f := talkJa(t, 160, 40)
	h.markThree()
	cursor, sel, marked := h.m.list.cursor, h.selected(), len(h.m.markedTasks())
	h.key("@")
	for _, k := range []string{"V", "d", "a", "e", "x", "space", "l", "h", "G", "[", "!", "/", "f", "v", "o", "?"} {
		h.key(k)
		if h.m.askWin == nil || h.m.overlay != overlayNone || h.m.picker != nil || h.m.act != nil || h.m.prompt.mode != promptNone {
			t.Fatalf("%s reached behind the window (overlay %v)", k, h.m.overlay)
		}
	}
	if h.m.list.cursor != cursor || h.selected() != sel || len(h.m.markedTasks()) != marked {
		t.Errorf("the list moved: cursor %d, %s, %d marked", h.m.list.cursor, h.selected(), len(h.m.markedTasks()))
	}
	reply := make(chan string, 1)
	h.send(Arrived(OpenRequest{From: "cli", StartAt: StartAt{Task: "top"}}, reply))
	if r := <-reply; r != OpenHeld || h.m.askWin == nil {
		t.Errorf("arrival: %s, window %v", r, h.m.askWin != nil)
	}
	if f.calls() != 0 {
		t.Errorf("%d asked", f.calls())
	}
}

// Every screen of the agent and the changes, on terminals too small for them, in both
// languages, with and without color.
func TestAgentScreensAttackSmall(t *testing.T) {
	t.Parallel()
	sizes := [][2]int{{60, 20}, {59, 9}, {100, 16}, {99, 40}, {40, 8}, {20, 5}, {1, 1}}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, noColor := range []bool{false, true} {
			a, _ := talkAgent(talkAnswer)
			h := verbsOn(t, talkStore(t), lang, settings.KeymapVerbs, 160, 40, Deps{Agent: a})
			h.m.noColor = noColor
			check := func(where string) {
				t.Helper()
				for _, size := range sizes {
					h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					s := h.m.render()
					if size[0] < 40 || size[1] < 8 {
						continue // (only that it does not panic)
					}
					lines := strings.Split(s, "\n")
					if len(lines) > size[1] {
						t.Errorf("%v %v %v %s: %d lines", lang, noColor, size, where, len(lines))
					}
					for _, l := range lines {
						if ansi.StringWidth(l) > size[0] {
							t.Errorf("%v %v %v %s: %d wide: %q", lang, noColor, size, where, ansi.StringWidth(l), ansi.Strip(l))
							break
						}
					}
				}
				h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
			}
			h.markThree()
			h.key("@")
			check("window")
			h.key("@")
			check("typing")
			h.key("esc", "esc", "esc")
			h.openTalk()
			check("conversation")
			h.key("enter")
			check("proposals")
			h.key("esc", "tab")
			check("list")
			h.key("/")
			h.typeText("zzzz")
			check("none found")
		}
		h := activityOver(t, settings.KeymapVerbs, 160, 40)
		h.m.lang = lang
		for _, size := range sizes {
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			_ = h.m.render()
		}
	}
}

// A question that can no longer be read is dropped on a resize: y then makes nothing.
func TestProposalsAttackResizeDropsTheQuestion(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	before := hangsOn(t, h, "login")
	h.key("enter", "*", "a")
	h.settle()
	h.send(tea.WindowSizeMsg{Width: 40, Height: 7})
	if h.m.waiting.ask != nil {
		t.Errorf("still asked on 40x7:\n%s", h.screen())
	}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.key("y", "enter")
	h.settle()
	if n := hangsOn(t, h, "login"); n != before {
		t.Errorf("%d there, were %d", n, before)
	}
}

// Answering twice before what was made comes back makes them once; the screen takes no
// other key meanwhile.
func TestProposalsAttackAnswerHammered(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	before := hangsOn(t, h, "login")
	h.key("enter", "*", "a")
	h.settle()
	_, cmd := h.m.Update(keyMsg("y"))
	for _, k := range []string{"y", "enter", "a", "d", "esc", "q", "e"} {
		if _, more := h.m.Update(keyMsg(k)); more != nil && h.m.proposals.applying == false {
			t.Errorf("%s did something", k)
		}
		if h.m.waiting.ask != nil || !h.m.showing(overlayProposals) || len(h.m.proposals.dropped) != 0 {
			t.Fatalf("%s while being made: overlay %v", k, h.m.overlay)
		}
	}
	h.run(cmd)
	if n := hangsOn(t, h, "login"); n != before+3 {
		t.Errorf("%d there, want 3 more than %d (%s)", n, before, h.m.status)
	}
}

// What comes back from the editor for a screen left meanwhile changes nothing, and the
// file is kept.
func TestProposalsAttackStaleEditor(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("enter")
	st := h.m.proposals.tp.Items[0]
	seq, turn := h.m.proposals.seq, h.m.proposals.tp.Turn
	for name, msg := range map[string]proposalEditorMsg{
		"another question": {seq: seq - 1, turn: turn, n: st.N},
		"another turn":     {seq: seq, turn: turn + 1, n: st.N},
		"no such number":   {seq: seq, turn: turn, n: 99},
	} {
		path, err := writeTemp("asagao-proposal-*.md", "書き直した名前\n")
		if err != nil {
			t.Fatal(err)
		}
		msg.path = path
		h.send(msg)
		if len(h.m.proposals.names)+len(h.m.proposals.bodies) != 0 || !strings.Contains(h.m.status, path) {
			t.Errorf("%s: taken (%q)", name, h.m.status)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: the file is gone", name)
		}
		_ = os.Remove(path)
	}
}

// f's narrowing is not remembered, and narrowing to nothing can be undone with f.
func TestActivityAttackNarrow(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	shown := func() (n int) {
		for _, r := range h.m.list.rows {
			if r.act != nil {
				n++
			}
		}
		return n
	}
	all := shown()
	h.key("g", "x", "f", "n", "esc")
	if n := shown(); n != 0 {
		t.Fatalf("all seen, only new: %d rows", n)
	}
	for _, k := range []string{"x", "e", "c", "o", "enter"} {
		h.key(k)
		if h.m.overlay != overlayNone || h.m.prompt.mode != promptNone || h.m.act != nil {
			t.Fatalf("%s on no change: overlay %v", k, h.m.overlay)
		}
	}
	h.key("f", "n", "esc")
	if n := shown(); n != all {
		t.Fatalf("narrowing undone: %d rows, want %d (%s)", n, all, h.m.status)
	}
	h.key("f", "m", "esc")
	if n := shown(); n == 0 || n >= all {
		t.Fatalf("mine only: %d of %d", n, all)
	}
	h.openScopeKind(scopeProject)
	h.openScopeKind(scopeDeskActivity)
	if n := shown(); n != all || h.m.activityWords() != "" {
		t.Errorf("opened again: %d of %d, narrowed by %q", n, all, h.m.activityWords())
	}
}

// classic has none of it: . keeps its prompt, and the marked scope is not offered.
func TestAskAttackClassicUnchanged(t *testing.T) {
	t.Parallel()
	a, _ := talkAgent(talkAnswer)
	h := verbsOn(t, talkStore(t), i18n.Ja, settings.KeymapClassic, 160, 40, Deps{Agent: a})
	h.markThree()
	h.key(".")
	if h.m.askWin != nil {
		t.Fatal("classic opens the window")
	}
	if h.m.prompt.mode == promptAsk && slices.Contains(h.m.prompt.ask.scopes(), app.AskScopeMarked) {
		t.Errorf("classic offers %v", h.m.prompt.ask.scopes())
	}
}
