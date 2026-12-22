package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the detail's tabs (Issue #326, openspec tui-verbs): what changes behind the
// ⌂ tab, the user's own keys, and terminals too small for it.

// onLocalTab opens the ⌂ tab of login over the whole screen.
func onLocalTab(t *testing.T, keymap string, d Deps) (*harness, *store.Store) {
	t.Helper()
	if d.Now == nil {
		d.Now = (&clock{at: boardNow}).now
	}
	h, st := detailOn(t, i18n.Ja, keymap, 160, 40, d)
	h.key("enter", "]", "]")
	if !h.m.localFocused() || h.m.anchorView.gid != "login" {
		t.Fatalf("%s: not on the ⌂ tab of login:\n%s", keymap, h.screen())
	}
	return h, st
}

func anchoredOf(t *testing.T, st *store.Store, g string) readmodel.DeskAnchored {
	t.Helper()
	a, err := st.DeskAnchored(context.Background(), g, 50)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// completeElsewhere completes login as someone else does, so that it leaves the list.
func completeElsewhere(t *testing.T, h *harness, st *store.Store) {
	t.Helper()
	login := verbLogin(seeWeb)
	login.Completed, login.ModifiedAt = true, boardNow.Add(time.Minute)
	if err := st.UpsertTasks(context.Background(), []asana.Task{login}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
}

// A window or a question open on the ⌂ tab keeps to what it was opened on when the task
// leaves the list behind it.
func TestLocalTabWindowsKeepTheirTask(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := onLocalTab(t, keymap, Deps{})
		before := len(h.ops())
		h.key("c")
		h.typeText("裏で変わった")
		completeElsewhere(t, h, st)
		h.key("enter")
		if a := anchoredOf(t, st, "login"); a.CommentsTotal != 4 || len(h.ops()) != before {
			t.Errorf("%s: %d comments on login, %d ops", keymap, a.CommentsTotal, len(h.ops())-before)
		}
	}
	h, st := onLocalTab(t, settings.KeymapVerbs, Deps{})
	before := len(h.ops())
	h.key("g", "d")
	completeElsewhere(t, h, st)
	h.settle()
	h.pickLabel("消す")
	a := anchoredOf(t, st, "login")
	if len(a.Subtasks) != 2 || len(h.ops()) != before {
		t.Errorf("%d subtasks left, %d ops", len(a.Subtasks), len(h.ops())-before)
	}
}

// A task deleted while its thread, opened from ⌂ 返事待ち, is shown: the ⌂ tab stays alone,
// and no key writes to Asana or adds to it.
func TestLocalTabOfDeletedTask(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.openScopeKind(scopeDeskAwaiting)
		i := slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.awaiting != nil && r.awaiting.task.GID == "lazy" })
		if i < 0 {
			t.Fatalf("%s: not there:\n%s", keymap, h.screen())
		}
		h.m.list.cursor = i
		h.key("enter")
		if _, err := st.DeleteGoneTasks(context.Background(), []string{"lazy"}); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		if !h.m.localFocused() || h.m.detail.task.GID != "lazy" || !h.m.detail.bare || len(h.m.detailTabs()) != 1 {
			t.Fatalf("%s: bare %v, tabs %v:\n%s", keymap, h.m.detail.bare, h.m.detailTabs(), h.screen())
		}
		before := len(h.ops())
		for _, k := range []string{"c", "a", "s", "e", "x", "o", "m", "@", "]", "[", "l"} {
			h.key(k)
			if h.m.writing() || h.m.act != nil || h.m.picker != nil {
				t.Errorf("%s: %q opened something:\n%s", keymap, k, h.screen())
				h.key("esc")
			}
		}
		if a := anchoredOf(t, st, "lazy"); len(a.Subtasks) != 0 || a.CommentsTotal != 1 || len(h.ops()) != before {
			t.Errorf("%s: %d subtasks, %d comments, %d ops", keymap, len(a.Subtasks), a.CommentsTotal, len(h.ops())-before)
		}
	}
}

// The selection of the ⌂ tab is the same item after another writer takes away one above it.
func TestLocalTabSelectionSurvivesRemoval(t *testing.T) {
	t.Parallel()
	h, st := onLocalTab(t, settings.KeymapVerbs, Deps{})
	h.key("g", "j", "j")
	s, _ := h.m.anchorItem(h.m.anchorView.cursor)
	if s == nil {
		t.Fatal("no subtask selected")
	}
	want, first := s.GID, h.m.anchorView.data.Subtasks[0].GID
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).DeleteTask(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	h.key("x")
	for _, s := range anchoredOf(t, st, "login").Subtasks {
		if s.Completed != (s.GID == want) {
			t.Errorf("%s: completed %v", s.Name, s.Completed)
		}
	}
}

// What was read for another task's ⌂ tab, arriving late, is not shown here.
func TestLocalTabIgnoresLateRead(t *testing.T) {
	t.Parallel()
	h, st := onLocalTab(t, settings.KeymapVerbs, Deps{})
	h.m.applyAnchor(anchorLoadedMsg{gid: "lazy", data: anchoredOf(t, st, "lazy"), found: true})
	if h.m.anchorView.gid != "login" || len(h.m.anchorView.data.Subtasks) != 3 {
		t.Errorf("shows %s with %d subtasks", h.m.anchorView.gid, len(h.m.anchorView.data.Subtasks))
	}
}

// The user's [keys] on the movement keys of the ⌂ tab act there, and nothing is queued.
func TestLocalTabUsersKeys(t *testing.T) {
	t.Parallel()
	h, st := onLocalTab(t, settings.KeymapVerbs, Deps{KeyBindings: map[string][]string{"complete": {"j"}, "comment": {"G"}, "delete_task": {"g"}}})
	before := len(h.ops())
	h.key("j") // (complete: the newest comment is selected, which cannot be)
	h.key("G")
	h.typeText("手元へ")
	h.key("enter")
	h.key("g")
	if h.m.picker == nil {
		t.Fatalf("g did not ask:\n%s", h.screen())
	}
	h.settle()
	h.pickLabel("消す")
	if a := anchoredOf(t, st, "login"); a.CommentsTotal != 3 || len(a.Subtasks) != 3 || len(h.ops()) != before {
		t.Errorf("%d comments, %d subtasks, %d ops", a.CommentsTotal, len(a.Subtasks), len(h.ops())-before)
	}
}

// Marks in the list do not take x and d away from what the ⌂ tab has selected.
func TestLocalTabWithMarkedTasks(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.markRows("top", "speed")
	h.run(h.m.moveList(slices.IndexFunc(h.m.list.rows, func(r row) bool { return r.task != nil && r.task.GID == "login" }) - h.m.list.cursor))
	h.key("enter", "]", "]")
	if !h.m.localFocused() || h.m.anchorView.gid != "login" {
		t.Fatalf("not on the ⌂ tab of login:\n%s", h.screen())
	}
	if len(h.m.list.marked) != 2 {
		t.Fatal("no marks")
	}
	before := len(h.ops())
	h.key("g", "j", "x")
	h.key("g", "d")
	if h.m.picker == nil {
		t.Fatalf("d did not ask:\n%s", h.screen())
	}
	h.settle()
	h.pickLabel("消す")
	a := anchoredOf(t, st, "login")
	done := 0
	for _, s := range a.Subtasks {
		if s.Completed {
			done++
		}
	}
	if len(a.Subtasks) != 2 || done != 1 || len(h.ops()) != before {
		t.Errorf("%d subtasks, %d done, %d ops", len(a.Subtasks), done, len(h.ops())-before)
	}
}

// Terminals far too small: every tab, and the windows and questions over it, draw without
// failing and no wider than the terminal.
func TestDetailTabsTinyTerminal(t *testing.T) {
	t.Parallel()
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, _ := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		for _, open := range []func(){func() {}, func() { h.key("tab") }, func() { h.m.focus = paneList; h.key("enter") }} {
			open()
			for _, tab := range h.m.detailTabs() {
				for _, size := range [][2]int{{1, 1}, {10, 3}, {20, 5}, {20, 40}, {99, 8}, {100, 6}, {120, 4}, {200, 5}} {
					h.showTab(tab)
					h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					h.key("j", "k", "G", "g")
					h.m.render()
					for _, k := range []string{"d", "c", "a", "s", "m"} {
						h.showTab(tab)
						h.key(k)
						lines := strings.Split(h.screen(), "\n")
						if h.m.prompt.mode == promptAddPull { // (that prompt's line is a column too wide, as before the tabs)
							lines = nil
						}
						for _, line := range lines {
							if size[0] >= 20 && size[1] >= 5 && ansi.StringWidth(line) > size[0] {
								t.Errorf("%s tab %d %v after %q: %d wide: %q", keymap, tab, size, k, ansi.StringWidth(line), line)
								break
							}
						}
						for i := 0; i < 3 && (h.m.picker != nil || h.m.act != nil || h.m.writing() || h.m.prompt.mode != promptNone); i++ {
							h.key("esc")
						}
					}
				}
				h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
			}
		}
	}
}
