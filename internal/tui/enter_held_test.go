package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/i18n"
)

// The enter that answers a question, held down, does not go on to what is under it; and what
// only the bottom line says stays until it was read, whatever is opened from outside (Issue
// #458).

// enterEvery presses enter n times, every apart, the first after first.
func (h *harness) enterEvery(c *arriveClock, first, every time.Duration, n int) {
	h.t.Helper()
	c.add(first)
	for i := range n {
		if i > 0 {
			c.add(every)
		}
		h.key("enter")
	}
}

func TestEnterHeldStopsAtTheQuestion(t *testing.T) {
	t.Parallel()
	for name, ask := range map[string]func(h *harness, c *arriveClock, done *int){
		"yes": func(h *harness, _ *arriveClock, done *int) {
			h.m.picker = newConfirm(i18n.Ja, "消しますか", nil, pickerItem{label: "消す", act: func(*Model) tea.Cmd { *done++; return nil }})
			h.key("j")
		},
		"cancel": func(h *harness, _ *arriveClock, _ *int) {
			h.m.picker = newConfirm(i18n.Ja, "消しますか", nil, pickerItem{label: "消す"})
		},
		"whether to move": func(h *harness, c *arriveClock, _ *int) {
			h.m.editorOpen = true
			h.arrive(cliOpen(StartAt{Project: "1001"}))
			h.send(editorDoneMsg{msg: statusMsg("")})
			c.add(time.Second)
		},
	} {
		// as fast and as slow as terminals repeat a key
		for _, first := range []time.Duration{90 * time.Millisecond, 250 * time.Millisecond, 660 * time.Millisecond} {
			h, c := arriveHarness(t, viewsStore(t))
			h.m.focus = paneList
			done := 0
			ask(h, c, &done)
			h.key("enter")
			if h.m.picker != nil || h.m.arrive.askFor != nil {
				t.Fatalf("%s: not closed", name)
			}
			h.enterEvery(c, first, 90*time.Millisecond, 20)
			if h.m.focus != paneList || h.m.zoom {
				t.Errorf("%s, repeated after %v: went on to the detail", name, first)
			}
			if name == "yes" && done != 1 {
				t.Errorf("done %d times", done)
			}
			// let go, and pressed again soon
			c.add(enterNext)
			h.key("enter")
			if h.m.focus != paneDetail {
				t.Errorf("%s, repeated after %v: enter pressed again does nothing", name, first)
			}
		}
	}
}

// Pressed again, enter is not taken for a repeat for long: at once after another key, and
// at the second press at the latest.
func TestEnterPressedAgainIsTaken(t *testing.T) {
	t.Parallel()
	closed := func() (*harness, *arriveClock) {
		h, c := arriveHarness(t, viewsStore(t))
		h.m.focus = paneList
		h.m.picker = newConfirm(i18n.Ja, "消しますか", nil, pickerItem{label: "消す"})
		h.key("enter")
		return h, c
	}
	h, c := closed()
	c.add(100 * time.Millisecond)
	h.key("j", "enter")
	if h.m.focus != paneDetail {
		t.Error("after another key: dropped")
	}
	h, c = closed()
	c.add(enterFirst)
	h.key("enter")
	if h.m.focus != paneDetail {
		t.Error("after a while: dropped")
	}
	h, c = closed()
	h.enterEvery(c, 400*time.Millisecond, 300*time.Millisecond, 2)
	if h.m.focus != paneDetail {
		t.Error("the second press: dropped")
	}
	// one that closes no question is as before
	h, _ = arriveHarness(t, viewsStore(t))
	h.m.focus = paneList
	h.m.picker = &picker{title: "担当", items: []pickerItem{{label: "x"}}}
	h.key("enter", "enter")
	if h.m.focus != paneDetail {
		t.Error("after a chooser: dropped")
	}
}

// A comment that could not be saved is only on the bottom line: a place opened from outside
// waits until a key was pressed, and is asked about then.
func TestArriveWaitsForWhatWasLeft(t *testing.T) {
	t.Parallel()
	const left = "/x/asagao-comment-1.md"
	fails := func(h *harness) { h.send(writeDoneMsg{err: leftIn(i18n.Ja, errors.New("locked"), left)}) }

	h, c := arriveHarness(t, viewsStore(t))
	fails(h)
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenHeld {
		t.Errorf("answer %q", got)
	}
	if h.m.currentProject() == "1002" || !strings.Contains(h.m.status, left) {
		t.Fatalf("moved over it: %q", h.m.status)
	}
	c.add(3 * time.Second)
	h.key("j")
	if h.m.arrive.askFor == nil {
		t.Fatal("not asked once it was read")
	}
	c.add(time.Second)
	h.key("y")
	if h.m.currentProject() != "1002" {
		t.Error("y does not move")
	}

	// it fails while the task to move to is still being looked for
	h, _ = arriveHarness(t, viewsStore(t))
	_, cmd := h.m.Update(Arrived(OpenRequest{From: "cli", StartAt: StartAt{Task: "601"}, At: h.m.deps.Now()}, make(chan string, 1)))
	h.m.Update(writeDoneMsg{err: leftIn(i18n.Ja, errors.New("locked"), left)})
	h.run(cmd)
	if h.selected() != "601" || strings.Count(h.m.status, left) != 1 || !strings.Contains(h.m.status, "実家 を開きました") {
		t.Errorf("while moving: %q", h.m.status)
	}

	// an agent's place comes under the question: the one answered is asked about again
	h, c = arriveHarness(t, viewsStore(t))
	h.m.editorOpen = true
	h.arrive(cliOpen(StartAt{Task: "601"}))
	h.send(editorDoneMsg{msg: statusMsg("")})
	h.arrive(agentOpen("x", StartAt{Project: "1001"}))
	fails(h)
	c.add(time.Second)
	h.key("y", "j")
	c.add(time.Second)
	h.key("y")
	if h.selected() != "601" {
		t.Errorf("answered y, moved to %q", h.m.currentProject())
	}

	// it fails while the bottom line already asks whether to move
	for _, k := range []string{"n", "enter", "y"} {
		h, c := arriveHarness(t, viewsStore(t))
		h.m.editorOpen = true
		h.arrive(cliOpen(StartAt{Task: "601"}))
		h.send(editorDoneMsg{msg: statusMsg("")})
		fails(h)
		c.add(time.Second)
		h.key(k)
		if h.m.currentProject() == "1002" || h.m.arrive.askFor != nil || !strings.Contains(h.screen(), left) {
			t.Fatalf("%s: gone without being read: %q", k, h.m.status)
		}
		c.add(3 * time.Second)
		h.key("j")
		if asked := h.m.arrive.askFor != nil; asked != (k == "y") {
			t.Errorf("%s: asked again %v", k, asked)
		}
		if h.m.arrive.held == nil {
			t.Errorf("%s: the place is forgotten", k)
		}
	}
}
