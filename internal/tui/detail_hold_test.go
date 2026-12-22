package tui

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The detail kept on its task in every tab, when the list no longer selects it (holdDetail).

// newOps are the tasks of the changes queued since there were n.
func (h *harness) newOps(n int) []string {
	h.t.Helper()
	var out []string
	for _, op := range h.ops()[n:] {
		out = append(out, op.TaskGID)
	}
	return out
}

// eachHold runs f on the detail of the task g, full screen and beside the list, in the three
// tabs of Asana's and GitHub's, with both sets of keys.
func eachHold(t *testing.T, g string, f func(t *testing.T, h *harness, st *store.Store)) {
	t.Helper()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		for _, zoom := range []bool{true, false} {
			for _, tab := range []detailTab{tabFields, tabTalk, tabPulls} {
				t.Run(fmt.Sprintf("%s/zoom %v/tab %d", keymap, zoom, tab), func(t *testing.T) {
					h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
					h.run(h.m.moveList(slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == g }) - h.m.list.cursor))
					if zoom {
						h.key("enter")
					} else {
						h.key("tab")
						if !h.m.inDetail() { // (classic's tab goes on past the list)
							h.key("l")
						}
					}
					if keymap == settings.KeymapVerbs {
						h.showTab(tab)
					}
					if !h.m.inDetail() || h.m.zoom != zoom || h.m.detail.task.GID != g {
						t.Fatalf("not on %s:\n%s", g, h.screen())
					}
					f(t, h, st)
				})
			}
		}
	}
}

// Completed elsewhere: the detail stays on it and the tab as it was, and what is written goes to it.
func TestDetailHeldWhenTheTaskLeavesTheList(t *testing.T) {
	t.Parallel()
	eachHold(t, "login", func(t *testing.T, h *harness, st *store.Store) {
		tab := h.m.shownTab()
		completeElsewhere(t, h, st)
		if sel := h.m.selectedTask(); sel != nil && sel.GID == "login" {
			t.Fatal("still in the list")
		}
		h.run(h.m.reloadShown())
		if !h.m.inDetail() || h.m.detail.task.GID != "login" || h.m.shownTab() != tab || !h.m.detail.task.Completed {
			t.Fatalf("not held:\n%s", h.screen())
		}
		n := len(h.ops())
		h.key("c")
		h.typeText("見ました")
		h.key("enter")
		if got := h.newOps(n); !slices.Equal(got, []string{"login"}) {
			t.Errorf("c wrote to %v", got)
		}
	})
}

// Whatever key is pressed then, nothing is written to a task that is not the one shown.
func TestDetailHeldKeysWriteToNoOther(t *testing.T) {
	t.Parallel()
	eachHold(t, "login", func(t *testing.T, h *harness, st *store.Store) {
		completeElsewhere(t, h, st)
		n := len(h.ops())
		for _, key := range []string{"x", "a", "s", "e", "c", "d", "m", "@", "D", "p", "t", "X", "L", "n"} {
			if !h.m.inDetail() || h.m.detail.task.GID != "login" {
				t.Fatalf("before %s: on %s", key, h.m.detailGID())
			}
			tab := h.m.shownTab()
			h.key(key)
			h.key("enter")
			for range 4 {
				if h.m.inDetail() && h.m.act == nil && h.m.picker == nil && !h.m.writing() && h.m.overlay == overlayNone {
					break
				}
				h.key("esc")
			}
			if !h.m.inDetail() { // (deleted, or left with esc: the list's own from here)
				break
			}
			if len(h.m.detail.stack) > 1 {
				return // (a subtask opened with enter)
			}
			if h.m.shownTab() != tab {
				h.showTab(tab)
			}
		}
		for _, g := range h.newOps(n) {
			if g == "speed" || g == "top" || g == "header" || g == "lazy" || g == "cost" || g == "release" {
				t.Errorf("wrote to %s", g)
			}
		}
	})
}

// Deleted elsewhere: it stays shown as it was, and no key acts on the list's next one.
func TestDetailHeldWhenTheTaskIsDeleted(t *testing.T) {
	t.Parallel()
	eachHold(t, "speed", func(t *testing.T, h *harness, st *store.Store) {
		if _, err := st.DeleteGoneTasks(context.Background(), []string{"speed"}); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		h.run(h.m.reloadShown())
		if !h.m.inDetail() || h.m.detail.task.GID != "speed" || !h.m.detail.gone {
			t.Fatalf("not held:\n%s", h.screen())
		}
		n := len(h.ops())
		for _, key := range []string{"x", "s", "d", "m", "D"} {
			h.key(key)
			if h.m.act != nil || h.m.picker != nil {
				t.Errorf("%s opened a window:\n%s", key, h.screen())
				h.key("esc")
			}
		}
		if got := h.newOps(n); len(got) != 0 {
			t.Errorf("wrote to %v", got)
		}
		h.m.zoom = false
		for range 3 {
			if h.m.focus == paneDetail {
				h.key("esc")
			}
		}
		if sel := h.m.selectedTask(); sel == nil || h.m.detailGID() != sel.GID || h.m.actionTask() == nil || h.m.actionTask().GID != sel.GID {
			t.Errorf("the list has not its keys again: %+v, detail %s", sel, h.m.detailGID())
		}
	})
}

// The project open is no more: the task being read stays over the list that comes.
func TestDetailHeldWhenTheProjectIsGone(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		st := detailStore(t)
		ai := newDeskWriter(t, st, "mcp:claude", boardNow)
		memo := ai.project("消えるメモ")
		task := ai.task(desk.NewTask{ProjectGID: memo, Name: "読んでいる"})
		h := verbsOn(t, st, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.openDeskProject("消えるメモ")
		h.key("enter")
		if !h.m.inDetail() || h.m.detail.task.GID != task {
			t.Fatalf("%s: not on it:\n%s", keymap, h.screen())
		}
		if _, err := ai.d.DeleteProject(context.Background(), memo); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		n := len(h.ops())
		h.key("x")
		if h.m.detail.task == nil || h.m.detail.task.GID != task || len(h.ops()) != n {
			t.Errorf("%s: on %s, %d ops:\n%s", keymap, h.m.detailGID(), len(h.ops())-n, h.screen())
		}
	}
}

// x of one's own on the task shown: it leaves the list, and is still the one shown; moving in
// the list then takes the detail along.
func TestDetailHeldAfterOnesOwnComplete(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, _ := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		n := len(h.ops())
		h.key("enter", "x")
		if !h.m.inDetail() || h.m.detail.task.GID != "login" || !h.m.detail.task.Completed {
			t.Fatalf("%s: turned to another:\n%s", keymap, h.screen())
		}
		h.key("x") // (again: opened again)
		if got := h.newOps(n); slices.ContainsFunc(got, func(g string) bool { return g != "login" }) || h.m.detail.task.Completed {
			t.Errorf("%s: wrote to %v", keymap, got)
		}
		h.key("esc", "j")
		if sel := h.m.selectedTask(); sel == nil || h.m.detail.pinned || h.m.detailGID() != sel.GID {
			t.Errorf("%s: the detail does not follow the list", keymap)
		}
	}
}

// A subtask opened, its parent completed elsewhere: the subtask is still the one shown, and
// going back is to its parent.
func TestDetailHeldOnASubtask(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.key("enter")
		h.cursorTo(itemSubtask)
		h.key("enter")
		sub := h.m.detail.task.GID
		if sub == "login" {
			t.Fatalf("%s: no subtask opened:\n%s", keymap, h.screen())
		}
		completeElsewhere(t, h, st)
		if h.m.detail.task.GID != sub {
			t.Fatalf("%s: on %s", keymap, h.m.detail.task.GID)
		}
		n := len(h.ops())
		h.key("x")
		if got := h.newOps(n); !slices.Equal(got, []string{sub}) {
			t.Errorf("%s: x wrote to %v", keymap, got)
		}
		h.key("esc")
		if !h.m.inDetail() || h.m.detail.task.GID != "login" {
			t.Errorf("%s: back to %s:\n%s", keymap, h.m.detailGID(), h.screen())
		}
	}
}
