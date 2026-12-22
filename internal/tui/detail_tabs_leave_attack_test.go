package tui

import (
	"context"
	"testing"
	"time"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// ; pressed on a task's detail, the task leaves the list while ⌂ is shown, then ; or esc
// goes back: the detail gone back to must be that task's, not the next one's, and stay so.
func TestLocalScreenGoesBackToItsTask(t *testing.T) {
	t.Parallel()
	for _, from := range []string{"enter", "tab"} {
		for _, back := range []string{";", "esc"} {
			h, st := detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
			h.key(from, ";")
			completeElsewhere(t, h, st)
			before := len(h.ops())
			h.key(back)
			h.run(h.m.reloadShown())
			if d := h.m.detail.task; h.m.localShown() || !h.m.inDetail() || d.GID != "login" {
				t.Errorf("%s ; %s: not back on login:\n%s", from, back, h.screen())
			}
			h.key("x")
			for _, op := range h.ops()[before:] {
				if op.TaskGID != "login" {
					t.Errorf("%s ; %s x: queued %s on %s", from, back, op.Kind, op.TaskGID)
				}
			}
			h.key("esc")
			if s, d := h.m.selectedTask(), h.m.detail.task; h.m.inDetail() || s == nil || d == nil || d.GID != s.GID {
				t.Errorf("%s ; %s esc: the list and the detail differ:\n%s", from, back, h.screen())
			}
		}
	}
}

// The task leaves the list while its ⌂ tab is shown (someone else completes it and the sync
// takes that in): what is typed next must not be written to another task.
func TestLocalTabStaysWhenTheTaskLeavesTheList(t *testing.T) {
	t.Parallel()
	for _, w := range []struct {
		name, keymap string
		keys         []string
	}{
		{"classic ;", settings.KeymapClassic, []string{";"}},
		{"classic ]", settings.KeymapClassic, []string{"enter", "]", "]"}},
		{"verbs ]", settings.KeymapVerbs, []string{"enter", "]", "]"}},
		{"verbs beside the list", settings.KeymapVerbs, []string{"tab", "]", "]"}},
	} {
		for _, k := range []string{"x", "c"} {
			h, st := detailOn(t, i18n.Ja, w.keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
			h.key(w.keys...)
			if !h.m.localFocused() || h.m.detail.task.GID != "login" {
				t.Fatalf("%s: not on the ⌂ tab of login:\n%s", w.name, h.screen())
			}
			before := len(h.ops())
			login := verbLogin(seeWeb)
			login.Completed, login.ModifiedAt = true, boardNow.Add(time.Minute)
			if err := st.UpsertTasks(context.Background(), []asana.Task{login}); err != nil {
				t.Fatal(err)
			}
			h.run(h.m.reloadShown())
			shown := h.m.detailGID()
			if !h.m.localFocused() || shown != "login" {
				t.Errorf("%s: turned to %s", w.name, shown)
			}
			h.key(k)
			if h.m.writing() {
				h.typeText("返事")
				h.key("enter")
			}
			for _, op := range h.ops()[before:] {
				t.Errorf("%s: %s: queued %s on %s (shown %s)", w.name, k, op.Kind, op.TaskGID, shown)
			}
		}
	}
}
