package tui

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on keeping the ⌂ tab on its task while the list drops it (holdDetail).

// The list read again as empty, several times: the ⌂ tab stays and nothing goes to Asana;
// once the keys left, the empty list has no task's detail.
func TestLocalTabHeldOverAnEmptyList(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := onLocalTab(t, keymap, Deps{})
		for range 3 {
			h.run(h.m.setRows(nil))
		}
		if !h.m.localFocused() || h.m.detail.task.GID != "login" {
			t.Fatalf("%s: not held:\n%s", keymap, h.screen())
		}
		before := len(h.ops())
		h.key("c")
		h.typeText("手元へ")
		h.key("enter")
		h.key("x")
		if a := anchoredOf(t, st, "login"); a.CommentsTotal != 4 || len(h.ops()) != before {
			t.Errorf("%s: %d comments, %d ops", keymap, a.CommentsTotal, len(h.ops())-before)
		}
	}
}

// The task deleted while its ⌂ tab, turned to with ], is shown: the tab stays alone, and no
// key writes to it or to the task the list selects instead.
func TestLocalTabHeldWhenDeleted(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.run(h.m.moveList(slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == "lazy" }) - h.m.list.cursor))
		h.key("enter", "]", "]")
		if !h.m.localFocused() || h.m.detail.task.GID != "lazy" {
			t.Fatalf("%s: not on the ⌂ tab of lazy:\n%s", keymap, h.screen())
		}
		if _, err := st.DeleteGoneTasks(context.Background(), []string{"lazy"}); err != nil {
			t.Fatal(err)
		}
		before := len(h.ops())
		for range 3 {
			h.run(h.m.reloadShown())
		}
		if !h.m.localFocused() || h.m.detail.task.GID != "lazy" || !h.m.detail.bare {
			t.Fatalf("%s: bare %v:\n%s", keymap, h.m.detail.bare, h.screen())
		}
		for _, k := range []string{"c", "a", "s", "e", "x", "m"} { // (d deletes what is left here)
			h.key(k)
			if h.m.writing() || h.m.act != nil || h.m.picker != nil {
				t.Errorf("%s: %q opened something:\n%s", keymap, k, h.screen())
				h.key("esc")
			}
		}
		if len(h.ops()) != before {
			t.Errorf("%s: %d ops", keymap, len(h.ops())-before)
		}
	}
}

// The add window open on the ⌂ tab when the task leaves the list adds under that task.
func TestLocalTabAddWindowKeepsItsTask(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := onLocalTab(t, keymap, Deps{})
		before := len(h.ops())
		h.key("a")
		h.typeText("裏で足す")
		completeElsewhere(t, h, st)
		h.key("enter")
		if a := anchoredOf(t, st, "login"); len(a.Subtasks) != 4 || len(h.ops()) != before {
			t.Errorf("%s: %d subtasks, %d ops", keymap, len(a.Subtasks), len(h.ops())-before)
		}
	}
}

// Once the keys leave the held task for the list, the detail shows what the list selects.
func TestLocalTabLetsGo(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.key("tab", "]", "]")
		completeElsewhere(t, h, st)
		h.key("esc")
		if keymap == settings.KeymapVerbs { // (esc turns to 項目 first: still on the held task)
			if h.m.detail.task.GID != "login" {
				t.Fatalf("%s: turned to %s", keymap, h.m.detail.task.GID)
			}
			h.key("esc")
		}
		sel := h.m.selectedTask()
		if h.m.focus == paneDetail || sel == nil || h.m.detail.task == nil || h.m.detail.task.GID != sel.GID || h.m.detail.pinned {
			t.Errorf("%s: focus %d, selected %+v, detail %s, pinned %v", keymap, h.m.focus, sel, h.m.detailGID(), h.m.detail.pinned)
		}
	}
}
