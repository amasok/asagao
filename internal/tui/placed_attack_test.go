package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for Issue #151 段 2b (local-only tasks placed in an Asana project, TUI).

func (h *harness) sidebarLine(name string) string {
	for _, l := range h.sidebar() {
		if strings.Contains(l, name) {
			return norm(l)
		}
	}
	return ""
}

// Marked tasks, Asana's and local-only mixed: no bulk change reaches the outbox for the
// local-only one.
func TestPlacedAttackBulkMixedNeverQueuesLocal(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"x", "D", "m", "A"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			h, _, plan, _ := placedHarness(t)
			h.markRows("t1", plan)
			h.key(key)
			for i := 0; i < 3; i++ {
				h.key("enter")
				h.key("y")
			}
			for _, op := range h.ops() {
				if strings.Contains(fmt.Sprint(op.Payload), plan) || op.TaskGID == plan {
					t.Errorf("key %s queued an op for the local-only task: %+v", key, op)
				}
			}
		})
	}
}

func TestPlacedAttackBulkCompleteOnlyAsana(t *testing.T) {
	t.Parallel()
	h, _, plan, _ := placedHarness(t)
	h.markRows("t1", plan)
	h.key("x")
	h.key("y")
	ops := h.ops()
	for _, op := range ops {
		if op.TaskGID == plan {
			t.Errorf("op for the local-only task: %+v", op)
		}
	}
	if len(ops) != 1 {
		t.Errorf("ops: %+v (want just t1's)", ops)
	}
}

// x / Z on a single local-only task in an Asana project never queue an op.
func TestPlacedAttackSingleKeysStayOnDesk(t *testing.T) {
	t.Parallel()
	h, _, plan, mine := placedHarness(t)
	h.m.selectInList(plan)
	h.key("x")
	h.m.selectInList(mine)
	h.space()
	h.key("Z")
	if h.m.picker == nil {
		t.Fatalf("no delete dialog:\n%s", h.screen())
	}
	h.choose("消す")
	if len(h.ops()) != 0 {
		t.Errorf("ops: %+v", h.ops())
	}
}

// a with a task of a gone section selected must not make the task there.
func TestPlacedAttackAddOnGoneSectionTask(t *testing.T) {
	t.Parallel()
	for _, tab := range []bool{false, true} {
		h, st, _, mine := placedHarness(t)
		ctx := context.Background()
		if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}}); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.loadScopes())
		h.run(h.m.loadTasks())
		h.m.selectInList(mine)
		h.key("a")
		if tab {
			h.key("tab")
		}
		h.typeText("新規のタスク")
		h.key("enter")
		for _, op := range h.ops() {
			if strings.Contains(fmt.Sprint(op.Payload), "s2") {
				t.Errorf("tab=%v: op into the gone section: %s", tab, op.Payload)
			}
		}
		tasks, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tk := range tasks {
			if tk.Name == "新規のタスク" {
				if !tab {
					t.Errorf("an Asana add made a desk task")
				}
				for _, m := range tk.Memberships {
					if m.SectionGID == "s2" {
						t.Errorf("made in the gone section: %+v", m)
					}
				}
			}
		}
	}
}

// esc closes the prompt; a opens again on Asana, even after tab.
func TestPlacedAttackEscResetsToAsana(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	h.key("tab")
	h.key("tab")
	if !strings.Contains(h.addLines()[0], "[タスク]  ⌂ ローカル") {
		t.Errorf("two tabs:\n%s", h.screen())
	}
	h.key("tab")
	h.key("esc")
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  ⌂ ローカル") {
		t.Errorf("reopened: %q", ls)
	}
	// One tab is chosen at a time.
	h.key("tab")
	h.key("tab")
	h.key("tab")
	if ls := h.addLines(); !strings.Contains(ls[0], "タスク  [⌂ ローカル]") {
		t.Errorf("three tabs: %q", ls)
	}
}

// Same for S, and the head is not kept for the next S.
func TestPlacedAttackSubtaskEscResets(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.key("S")
	h.key("tab")
	h.key("esc")
	h.key("S")
	if ls := h.addLines(); !strings.Contains(ls[0], "[サブタスク]  ⌂ ローカル") {
		t.Errorf("S again: %q", ls)
	}
}

// No switch: a subtask of a local-only task. (A search switches since Issue #269.)
func TestPlacedAttackNoSwitchElsewhere(t *testing.T) {
	t.Parallel()
	h, _, plan, _ := placedHarness(t)
	h.m.selectInList(plan)
	h.key("S")
	if ls := h.addLines(); !strings.Contains(ls[0], "[⌂ サブタスク]") || strings.Contains(ls[0], "⌂ ローカル") {
		t.Errorf("S on a local-only task: %q", ls)
	}
	h.key("esc")
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  ⌂ ローカル") {
		t.Errorf("a while searching: %q", ls)
	}
	h.key("tab")
	h.key("esc")
}

// A name with control characters or a newline in a gone section: the heading is one line,
// without the controls.
func TestPlacedAttackGoneSectionNameControlChars(t *testing.T) {
	t.Parallel()
	h, st, _, _ := placedHarness(t)
	ctx := context.Background()
	hostile := "手続き\x1b[2J\n\x07偽の行\r"
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: hostile}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadTasks())
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadTasks())
	for _, hd := range h.headers() {
		if strings.ContainsAny(hd, "\x1b\n\r\x07") {
			t.Errorf("header: %q", hd)
		}
	}
	for _, view := range []string{"list", "board"} {
		if view == "board" {
			h.key("v")
			for _, c := range h.m.boardColumns() {
				if strings.ContainsAny(c.Name, "\x1b\n\r\x07") {
					t.Errorf("column: %q", c.Name)
				}
			}
		}
		raw := h.m.render()
		if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x07") {
			t.Errorf("%s screen has controls: %q", view, raw)
		}
		if strings.Contains(h.screen(), "偽の行") && !strings.Contains(h.screen(), "元: 手続き") {
			t.Errorf("%s: injected line:\n%s", view, h.screen())
		}
	}
}

// Into a section made offline: refused in words, not moved, nothing queued.
func TestPlacedAttackMoveIntoOfflineSection(t *testing.T) {
	t.Parallel()
	h, st, plan, _ := placedHarness(t)
	ctx := context.Background()
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}, {GID: "local:9", Name: "新しい"}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadTasks())
	h.key("v")
	h.m.selectInBoard(plan)
	h.key("L")
	h.key("L")
	r, err := st.DeskTaskRecord(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if r.SectionGID == "local:9" {
		t.Errorf("moved into an offline section: %+v", r)
	}
	if !strings.Contains(h.m.status, "まだ Asana に送っていません") {
		t.Errorf("status %q", h.m.status)
	}
	if len(h.ops()) != 0 {
		t.Errorf("ops: %+v", h.ops())
	}
}

// The sidebar's count follows make, complete, delete.
func TestPlacedAttackSidebarCountFollows(t *testing.T) {
	t.Parallel()
	h, _, plan, mine := placedHarness(t)
	want := func(step, n string) {
		t.Helper()
		if l := h.sidebarLine("新居プロジェクト"); !strings.HasSuffix(l, n+" 4") { // (and Asana's own)
			t.Errorf("%s: sidebar %q, want %s", step, l, n)
		}
	}
	want("start", "⌂2")
	h.key("a")
	h.key("tab")
	h.typeText("三つ目")
	h.key("enter")
	want("made", "⌂3")
	h.m.selectInList(plan)
	h.key("x")
	want("completed", "⌂2")
	h.m.selectInList(mine)
	h.space()
	h.key("Z")
	if h.m.picker == nil {
		t.Fatalf("selected %q status %q\n%s", h.selected(), h.m.status, h.screen())
	}
	h.choose("消す")
	want("deleted", "⌂1")
}
