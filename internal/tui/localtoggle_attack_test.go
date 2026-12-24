package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on Issue #269: a sentence meant to be local must never reach Asana (the outbox).

// scopeIndexWhere is the index of the first scope that f accepts (-1: none).
func (h *harness) scopeIndexWhere(f func(s scope) bool) int {
	for i, s := range h.m.scopes {
		if f(s) {
			return i
		}
	}
	return -1
}

func deskTaskNamed(t *testing.T, h *harness, name string) bool {
	t.Helper()
	st := storeOf(h.m)
	ps, err := st.DeskProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		ts, err := st.DeskTasks(context.Background(), readmodel.TaskFilter{ProjectGID: p.GID})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ts {
			if x.Name == name {
				return true
			}
		}
	}
	return false
}

// tab to local in an Asana project, then the cursor moves to another screen (the scopes
// were read again and reordered): enter makes nothing anywhere; the second enter must not
// reach Asana either, because the prompt is still local.
func TestLocalToggleAttackLocalThenScopeMovesNeverQueues(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	h.addLocal()
	h.typeText("ローカルのつもり")
	for _, k := range []scopeKind{scopeMyTasks, scopeInbox, scopeRecent} {
		i := h.scopeIndexWhere(func(s scope) bool { return s.kind == k })
		if i < 0 {
			continue
		}
		h.m.scopeCursor = i
		h.key("enter")
		if len(h.ops()) != 0 {
			t.Fatalf("%v: ops %+v", k, h.ops())
		}
		if h.m.prompt.mode != promptCreate || h.m.prompt.input.Value() != "ローカルのつもり" {
			t.Fatalf("%v: typed not kept: mode %v %q", k, h.m.prompt.mode, h.m.prompt.input.Value())
		}
		if !h.m.prompt.local {
			t.Fatalf("%v: lost the local choice", k)
		}
		if !strings.Contains(h.addLines()[0], "[⌂ ") {
			t.Fatalf("%v: head not local:\n%s", k, h.screen())
		}
	}
	// the second enter makes it locally, in 作業メモ, not in Asana
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Fatalf("second enter reached Asana: %+v", h.ops())
	}
	if !deskTaskNamed(t, h, "ローカルのつもり") {
		t.Errorf("not made locally: %q", h.m.status)
	}
}

// From a local project the scope moves to an Asana project while typing. The prompt was
// local (the tab [⌂ …]); after the notice, a second enter must not send it to Asana
// while the head still reads local, nor flip the head silently.
func TestLocalToggleAttackLocalProjectThenAsanaScope(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{ProjectGID: ai.project("メモ帳"), Name: "下書き"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("メモ帳")
	h.key("a")
	h.typeText("ローカルのつもり")
	i := h.scopeIndexWhere(func(s scope) bool { return s.kind == scopeProject && !s.local && s.gh == nil && placeable(s.project) })
	if i < 0 {
		t.Fatal("no asana project")
	}
	h.m.scopeCursor = i
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Fatalf("first enter: ops %+v", h.ops())
	}
	// Now the prompt is re-shown for Asana. The user pressed enter on a local prompt; pressing
	// it again must not queue an Asana create unless the head says Asana.
	head := ansi.Strip(h.screen())
	h.key("enter")
	if len(h.ops()) != 0 && strings.Contains(head, "[⌂ ") {
		t.Errorf("head said local but an Asana op was queued: %+v", h.ops())
	}
	if len(h.ops()) != 0 {
		t.Errorf("a prompt opened as local reached Asana on the second enter (ops %+v); the head was:\n%s", h.ops(), head)
	}
}

// The same, going from My Tasks (local chosen) to a screen with no switch at all (a local
// project or a GitHub Project): the sentence must not reach Asana.
func TestLocalToggleAttackLocalChosenThenNoSwitchScope(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.project("メモ帳")
	h := deskHarness(t, st, 160, 40)
	h.key("a")
	h.addLocal()
	h.typeText("ローカルのつもり")
	i := h.scopeIndexWhere(func(s scope) bool { return s.kind == scopeProject && s.local })
	if i < 0 {
		t.Fatal("no local project")
	}
	h.m.scopeCursor = i
	h.key("enter")
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("reached Asana: %+v", h.ops())
	}
}

// The desk goes away (desk.on false) after tab: nothing is queued.
func TestLocalToggleAttackDeskGoneAfterTab(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	h.addLocal()
	h.typeText("ローカルのつもり")
	h.m.desk.on = false
	h.key("enter")
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("reached Asana: %+v", h.ops())
	}
}

// The calendar / a search opened by direct state change between a and enter (same scope):
// local stays local, nothing queued.
func TestLocalToggleAttackModeChangesAfterTab(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"calendar", "search"} {
		h, _, _, _ := placedHarness(t)
		h.key("a")
		h.addLocal()
		h.typeText("ローカル " + name)
		if name == "calendar" {
			h.m.mode = viewCalendar
		} else {
			h.m.search.query = "ソファ"
		}
		h.key("enter")
		if len(h.ops()) != 0 {
			t.Errorf("%s: ops %+v", name, h.ops())
		}
		ts, err := storeOf(h.m).DeskTasks(context.Background(), readmodel.TaskFilter{ProjectGID: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		made := false
		for _, x := range ts {
			made = made || x.Name == "ローカル "+name
		}
		if !made {
			t.Errorf("%s: not made locally: %q", name, h.m.status)
		}
	}
}

// Escape then a again clears the old choice: the new prompt starts on Asana (a stale local
// flag would hide where the task goes).
func TestLocalToggleAttackEscResetsChoice(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	h.addLocal()
	h.key("esc")
	h.key("a")
	if h.m.prompt.local {
		t.Fatal("local carried over")
	}
	h.typeText("Asana のはず")
	h.key("enter")
	if len(h.ops()) == 0 {
		t.Errorf("expected an Asana op, status %q", h.m.status)
	}
}

// Hostile default-project names: the guide is one line, no control characters, within
// the width; the status line too.
func TestLocalToggleAttackHostileDefaultName(t *testing.T) {
	t.Parallel()
	names := []string{
		"a\tb\rc\nd",
		"x\x1b]0;title\x07y",
		"x\x9b31my",
		"x\u0085y z w",
		"\x00\x01\x7f名前",
		strings.Repeat("あ", 200),
		strings.Repeat("a", 500),
		"‮evil‬",
		"é́́́́",
		"   ",
	}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, width := range []int{50, 80, 160} {
			for k, name := range names {
				t.Run(fmt.Sprintf("%v %d name %d", lang, width, k), func(t *testing.T) {
					t.Parallel()
					st := fixtureStore(t)
					ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
					g, err := ai.d.DefaultProject(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					n := name
					if err := ai.d.UpdateProject(context.Background(), g, desk.ProjectChanges{Name: &n}); err != nil {
						return // (the desk refuses this name: nothing to attack)
					}
					h := deskHarness(t, st, width, 30)
					h.m.lang = lang
					h.key("a")
					for _, tab := range []bool{false, true} {
						if tab {
							h.addLocal()
						}
						raw := h.screen()
						if strings.ContainsAny(raw, "\x00\x07\u009b\u0085  \x7f") {
							t.Errorf("%d/%d/%v: control character on the screen: %q", k, width, lang, raw)
						}
						if strings.Contains(ansi.Strip(raw), "\x1b") {
							t.Errorf("%d/%d: ESC left after strip", k, width)
						}
						lines := strings.Split(raw, "\n")
						guides := 0
						for _, l := range lines {
							pl := ansi.Strip(l)
							// (the screen pads every line to its widest: the guide's own width)
							place := strings.Contains(pl, "置く場所  ") || strings.Contains(pl, "Place     ")
							if w := ansi.StringWidth(strings.TrimRight(pl, " ")); place && w > width {
								t.Errorf("%d/%d/%v: line wider than the terminal (%d): %q", k, width, lang, w, pl)
							}
							if place {
								guides++
							}
						}
						if guides != 1 {
							t.Errorf("%d/%d: guide on %d lines", k, width, guides)
						}
						// (the sidebar prints a local project's name with its newline as before #269:
						// only the names without one are checked here)
						if len(lines) != 30 && !strings.ContainsAny(name, "\r\n") {
							t.Errorf("%d/%d/%v: screen is %d lines, not 30 (the guide wrapped?)", k, width, lang, len(lines))
						}
					}
					h.typeText("書く")
					h.key("enter")
					if strings.ContainsAny(h.m.status, "\n\r\x1b\x07\u009b\u0085  ") {
						t.Errorf("%d/%d/%v: status %q", k, width, lang, h.m.status)
					}
				})
			}
		}
	}
}

// Narrow terminals, every width from 1 to 30, both languages, all three guides: no panic,
// no line wider than the terminal, the guide is at most one line.
func TestLocalToggleAttackNarrowWidths(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for w := 1; w <= 30; w++ {
			t.Run(fmt.Sprintf("%v %d", lang, w), func(t *testing.T) {
				t.Parallel()
				h, _, _, _ := placedHarness(t)
				h.send(tea.WindowSizeMsg{Width: w, Height: 20})
				h.m.lang = lang
				h.key("a")
				h.key("tab")
				h.key("tab")
				for _, l := range strings.Split(h.screen(), "\n") {
					// (the panes have a minimum width of their own; the footer lines are the ones under test)
					// (the guide line; the input line is as wide as textinput makes it, as before
					// #269; the screen pads every line to its widest)
					if !strings.Contains(l, "tab ⇄") {
						continue
					}
					if gw := ansi.StringWidth(strings.TrimRight(ansi.Strip(l), " ")); gw > w {
						t.Errorf("w=%d %v: line %q is %d wide", w, lang, ansi.Strip(l), gw)
					}
				}
				if n := strings.Count(ansi.Strip(h.screen()), "tab ⇄"); n > 1 {
					t.Errorf("w=%d: guide %d times", w, n)
				}
			})
		}
	}
}

// The footer's height does not change when tab flips the guide (the list below does not
// jump), and a typed character keeps the guide.
func TestLocalToggleAttackFooterHeightStable(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	n := len(strings.Split(h.screen(), "\n"))
	h.key("tab")
	h.typeText("あいう")
	h.key("tab")
	if m := len(strings.Split(h.screen(), "\n")); m != n {
		t.Errorf("screen height %d → %d", n, m)
	}
}
