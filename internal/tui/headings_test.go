package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// emptyProject opens 採用 2027, two sections without a task (done: a completed one in the
// second), on the heading of the second.
func emptyProject(t *testing.T, done bool) *harness {
	t.Helper()
	ctx, st := context.Background(), boardStore(t)
	if err := st.ReplaceSections(ctx, "hire", []asana.Section{{GID: "h1", Name: "募集"}, {GID: "h2", Name: "面接"}}); err != nil {
		t.Fatal(err)
	}
	if done {
		if err := st.UpsertTasks(ctx, []asana.Task{{GID: "old", Name: "済んだもの", Completed: true, CreatedAt: boardNow, ModifiedAt: boardNow,
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "hire"}, Section: &asana.Ref{GID: "h2"}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
	h.openScopeOf("hire")
	h.toHeading("h2")
	return h
}

func (h *harness) toHeading(section string) {
	h.t.Helper()
	if !h.m.cursorToHeading(section) || h.m.headingRow() == nil {
		h.t.Fatalf("no heading %s:\n%s", section, h.screen())
	}
}

// In a project without a task, a on a heading adds a task to its section, and what is said
// of the key says so; with a task it adds a section again (Issue #374).
func TestHeadingAddsTheFirstTask(t *testing.T) {
	t.Parallel()
	for _, done := range []bool{false, true} {
		h := emptyProject(t, done)
		if s := h.screen(); !strings.Contains(s, "a でタスクを追加") || !strings.Contains(s, "ここにタスクを足す") ||
			strings.Contains(s, "次にセクションを足す") || strings.Contains(h.footer(), "セクションを足す") || !strings.Contains(h.footer(), "a 足す") {
			t.Fatalf("done %v: what a does is not said:\n%s", done, s)
		}
		h.key("a")
		if h.m.prompt.mode != promptCreate || !strings.Contains(h.screen(), "採用 2027 › 面接") {
			t.Fatalf("done %v: prompt %v:\n%s", done, h.m.prompt.mode, h.screen())
		}
		h.typeText("一次面接")
		h.key("enter", "esc")
		if got := h.m.selectedTask(); got == nil || got.Name != "一次面接" || got.Memberships[0].SectionGID != "h2" {
			t.Fatalf("done %v: made %+v", done, got)
		}
		h.toHeading("h2")
		if s := h.screen(); !strings.Contains(s, "次にセクションを足す") || !strings.Contains(h.footer(), "セクションを足す") {
			t.Errorf("done %v: with a task:\n%s", done, s)
		}
		h.key("a")
		if h.m.prompt.mode != promptNewSection {
			t.Errorf("done %v: with a task: prompt %v", done, h.m.prompt.mode)
		}
	}
}

// Tasks that are only hidden by what the user chose, or folded, are tasks: a adds a section.
func TestHeadingAddsASectionWhileNarrowed(t *testing.T) {
	t.Parallel()
	for name, hide := range map[string]func(h *harness){
		"filter":         func(h *harness) { h.m.list.filter = filterOverdue },
		"tag":            func(h *harness) { h.m.list.tagFilters = []namedGID{{gid: "none", name: "none"}} },
		"local assignee": func(h *harness) { h.m.list.deskAssignee = "agent" },
		"local deps":     func(h *harness) { h.m.list.deskDeps = deskDepsBlocked },
	} {
		h := emptyProject(t, true)
		hide(h)
		h.run(h.m.loadTasks())
		h.toHeading("h2")
		if !strings.Contains(h.footer(), "セクションを足す") {
			t.Errorf("%s: footer %q", name, h.footer())
		}
		if h.key("a"); h.m.prompt.mode != promptNewSection {
			t.Errorf("%s: prompt %v", name, h.m.prompt.mode)
		}
	}
	h := verbsJa(t, 160, 40)
	h.key("_")
	h.toHeading("todo")
	if h.key("a"); h.m.prompt.mode != promptNewSection {
		t.Errorf("folded: prompt %v", h.m.prompt.mode)
	}
}

// A section can still be added where a adds a task: by its name, with the keys that work.
func TestSectionAddedByNameWithoutATask(t *testing.T) {
	t.Parallel()
	h := emptyProject(t, false)
	h.space()
	h.key("/")
	h.typeText("new_section")
	rows := h.m.moreRows()
	if i := slices.IndexFunc(rows, func(r windowRow) bool { return r.usable() }); i < 0 || rows[i].value != "space /" {
		t.Fatalf("rows %+v", rows)
	}
	h.key("esc", "esc", "esc")
	h.space()
	h.key("/")
	h.typeText("add_task")
	if rows := h.m.moreRows(); len(rows) == 0 || !rows[0].usable() {
		t.Errorf("add_task is not offered: %+v", rows)
	}
	h.key("esc", "esc", "esc")
	h.byName("new_section")
	if h.m.prompt.mode != promptNewSection || h.m.prompt.hint != tSectionAddAfter.F(h.m.lang, "面接") { // (h2)
		t.Errorf("prompt %q: %q", h.m.prompt.mode, h.m.prompt.hint)
	}
}

// Where a adds a task with no task under the cursor, it goes where the cursor is, not to the
// first section: a heading in a plan without sections' changes, the board's empty column.
func TestAddGoesWhereTheCursorIs(t *testing.T) {
	t.Parallel()
	h := verbsJa(t, 160, 40)
	h.m.planOff = map[string]planWindow{plan.Sections: {from: boardNow.Add(-time.Hour), until: boardNow.Add(time.Hour)}}
	h.toHeading("todo")
	if s := h.footer(); strings.Contains(s, "セクションを足す") {
		t.Errorf("footer %q", s)
	}
	h.key("a")
	if h.m.prompt.mode != promptCreate || !strings.Contains(h.screen(), "› 未着手") {
		t.Errorf("not in the plan: prompt %v:\n%s", h.m.prompt.mode, h.screen())
	}

	h = emptyProject(t, false)
	h.key("v", "2", "l")
	if !h.m.emptyColumn() || h.m.board.col != 1 {
		t.Fatalf("not an empty column: %d", h.m.board.col)
	}
	h.key("a")
	h.typeText("二次面接")
	h.key("enter")
	if n := h.countOf(outbox.KindCreateTask); n != 1 {
		t.Fatalf("%d made", n)
	}
	if got := h.m.selectedTask(); got == nil || got.Memberships[0].SectionGID != "h2" {
		t.Errorf("made %+v", got)
	}
}
