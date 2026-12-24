package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// dropFromList simulates a reload that no longer lists gid.
func (h *harness) dropFromList(gid string) {
	h.t.Helper()
	var rows []row
	for _, r := range h.m.list.all {
		if r.task != nil && r.task.GID == gid {
			continue
		}
		rows = append(rows, r)
	}
	h.m.setRows(rows)
	if h.m.listed(gid) {
		h.t.Fatalf("%s should be gone", gid)
	}
}

func (h *harness) completed(gid string) bool {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), gid)
	if err != nil {
		h.t.Fatal(err)
	}
	return d.Completed
}

// A reload that hides a task while the question is waiting must not let the answer change it.
func TestBulkAttackReloadWhileAskingDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.key("x")
	if h.m.bulkAsk == nil {
		t.Fatal("should be asking")
	}
	h.dropFromList("t3")
	h.key("y")
	if h.completed("t3") {
		t.Fatal("t3 was hidden by a reload after the question, but was completed")
	}
	if ops := h.ops(); len(ops) > 1 {
		t.Fatalf("only the still-shown task may be written: %+v", ops)
	}
}

// Same while a section / assignee / due picker for the marked tasks is open.
func TestBulkAttackReloadWhilePickerOpenDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.key("s", "a")
	h.dropFromList("t3")
	p := h.m.picker
	if p == nil {
		t.Skip("picker closed by reload")
	}
	for i, it := range p.items {
		if it.value == "u2" {
			p.cursor = i
		}
	}
	h.key("enter", "y")
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t3"); d.Assignee != nil && d.Assignee.GID == "u2" {
		t.Fatal("hidden t3 got the assignee change")
	}
}

// A chooser for the marked tasks acts on those still listed when the choice is made, not on
// those it was opened for; also when it is the one esc of the question goes back to.
func TestBulkChoiceIsForTheTasksStillListed(t *testing.T) {
	t.Parallel()
	open := map[string]struct {
		keys   []string
		choose int
	}{
		"section":  {[]string{"m", "m"}, 0},
		"assignee": {[]string{"s", "a"}, 2},
		"due":      {[]string{"s", "s"}, 1},
	}
	for name, o := range open {
		for _, asked := range []bool{false, true} {
			h := projectHarness(t, fixtureStore(t), nil)
			h.markRows("t2", "t3", "t4")
			h.key(o.keys...)
			if asked {
				h.m.picker.cursor = o.choose
				h.key("enter")
				h.dropFromList("t3")
				h.key("esc")
			} else {
				h.dropFromList("t3")
			}
			if h.m.picker == nil {
				t.Fatalf("%s: no chooser (%s)", name, h.m.status)
			}
			h.m.picker.cursor = o.choose
			h.key("enter")
			if p := h.m.bulkAsk; p == nil || len(p.all) != 2 {
				t.Fatalf("%s, asked before %v: %+v (%s)", name, asked, p, h.m.status)
			}
			h.key("y")
			ops := h.ops()
			for _, op := range ops {
				if op.TaskGID == "t3" {
					t.Errorf("%s, asked before %v: t3, no longer listed, was changed", name, asked)
				}
			}
			if len(ops) != 2 {
				t.Errorf("%s, asked before %v: %d changes", name, asked, len(ops))
			}
		}
	}

	st := fixtureStore(t)
	spec, _, memo := assigneeDesk(t, st)
	h := deskHarness(t, st, 140, 40)
	h.openDeskProject("調べもの")
	h.markRows(spec, memo)
	h.key("s", "a")
	h.dropFromList(spec)
	h.pickLabel("AI")
	h.key("y")
	for g, want := range map[string]string{spec: desk.AssigneeMe, memo: desk.AssigneeAgent} {
		if r := h.deskTask(g); r.Assignee != want {
			t.Errorf("%s has %q, want %q (%s)", r.Name, r.Assignee, want, h.m.status)
		}
	}
}

// Same for the free-form date prompt.
func TestBulkAttackReloadWhileDatePromptDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.typeDue()
	h.dropFromList("t3")
	h.typeText("2026-12-05")
	h.key("enter", "y")
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t3"); d.DueOn == "2026-12-05" {
		t.Fatal("hidden t3 got the due date")
	}
}

// Cancelling the bulk date prompt must not leave the marked tasks to be taken for a later single date entry.
func TestBulkAttackCancelledDatePromptDoesNotLeakIntoSingleDue(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.typeDue()
	h.key("esc", "q", "esc") // and clear the marks
	if len(h.m.list.marked) != 0 {
		t.Fatalf("marked %v", h.m.list.marked)
	}
	h.m.selectInList("t1")
	h.typeDue() // single-task date entry
	h.m.prompt.input.SetValue("")
	h.typeText("2026-12-09")
	h.key("enter")
	if h.m.bulkAsk != nil {
		t.Fatalf("single date entry must not ask about marked tasks: %q", h.footer())
	}
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t1"); d.DueOn != "2026-12-09" {
		t.Fatalf("t1 due = %q", d.DueOn)
	}
}

// Non-answer keys keep asking; q / esc / n cancel (and q does not quit).
func TestBulkAttackAskingKeys(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2")
	h.key("x")
	for _, k := range []string{"x", "m", "V", "*", "j", "/"} {
		h.key(k)
		h.wantAsk("1 件を済みにしますか", 1, 0)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Fatalf("nothing written: %+v", ops)
	}
	h.key("q")
	if h.m.bulkAsk != nil {
		t.Fatal("q cancels")
	}
}

// Completed + open mixed: only open ones are completed; offline (no sync) just queues.
func TestBulkAttackMixedCompletionCountsOnlyChanged(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.chooseFilter(filterAll)
	h.markRows("t2", "t5")
	h.key("x")
	h.wantAsk("1 件を済みにしますか", 1, 1)
}

// Tasks that already have the chosen due date are not counted; none left says so, no question.
func TestBulkAttackDueSkipsUnchanged(t *testing.T) {
	h := newHarness(t, 140, 30)
	d, _ := storeOf(h.m).GetTask(context.Background(), "t1")
	if d.DueOn == "" {
		t.Skip("t1 has no due date in the fixture")
	}
	h.markRows("t1", "t2")
	h.typeDue()
	h.m.prompt.input.SetValue("")
	h.typeText(d.DueOn)
	h.key("enter")
	h.wantAsk("期日を ", 1, 1) // t1 has the date already
	h.key("n", "q", "esc")
	h.markRows("t1")
	h.typeDue()
	h.m.prompt.input.SetValue("")
	h.typeText(d.DueOn)
	h.key("enter")
	if h.m.bulkAsk != nil || !strings.Contains(h.footer(), "すべてすでに期日が") {
		t.Fatalf("footer=%q", h.footer())
	}
}
