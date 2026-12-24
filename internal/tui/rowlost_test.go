package tui

import (
	"testing"
	"time"
)

// The task under the cursor goes with a reload, and the cursor on to the next one: a key that
// writes, pressed right then, was meant for the one that went.
func TestKeysMeantForTheTaskGone(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"x", "d", "e", "c", "s", "m"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, 140, 30)
			h.m.deps.RunEditor = fakeEditor(t, func(string) string {
				t.Error("the editor opened")
				return ""
			})
			now := testNow
			h.m.deps.Now = func() time.Time { return now }
			h.key("j")
			was := h.selected()
			h.dropFromList(was)
			next := h.selected()
			if next == "" || next == was {
				t.Fatalf("on %q, after %q", next, was)
			}
			if _, cmd := h.m.Update(keyMsg(key)); cmd != nil || h.m.top() != nil || h.completed(next) {
				t.Fatalf("%s was taken for the next one: command %v, status %q", key, cmd != nil, h.m.status)
			}
			if key != "x" {
				return
			}
			now = now.Add(confirmSettle)
			_, cmd := h.m.Update(keyMsg(key))
			h.run(cmd)
			if !h.completed(next) {
				t.Errorf("x is dropped for good: %q", h.m.status)
			}
		})
	}
}

// Reading goes on, a reload that keeps the task drops nothing, nor does a move with a key.
func TestKeysNotMeantForTheTaskGone(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]func(h *harness){
		"kept":  func(h *harness) { h.m.setRows(h.m.list.all) },
		"moved": func(h *harness) { h.m.Update(keyMsg("j")) },
		"another scope": func(h *harness) {
			h.m.list.scope = "elsewhere"
			h.dropFromList(h.selected())
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, 140, 30)
			before(h)
			on := h.selected()
			_, cmd := h.m.Update(keyMsg("x"))
			h.run(cmd)
			if !h.completed(on) {
				t.Errorf("x did nothing: %q", h.m.status)
			}
		})
	}
	h := newHarness(t, 140, 30)
	h.dropFromList(h.selected())
	h.m.Update(keyMsg("o"))
	if h.m.act == nil {
		t.Error("o did not open its window")
	}
}

// The marked tasks are what they were, whatever the cursor is on.
func TestMarkedTasksWhenTheOneUnderTheCursorGoes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("V")
	marked := h.selected()
	h.key("j")
	h.dropFromList(h.selected())
	if _, cmd := h.m.Update(keyMsg("x")); cmd == nil && h.m.top() == nil {
		t.Errorf("x did nothing to the marked %s: %q", marked, h.m.status)
	}
}
