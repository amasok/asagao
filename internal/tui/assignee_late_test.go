package tui

import "testing"

// The members come after the selection moved: no chooser opens for the task selected now.
// Back on the task it was asked for, it does (Issue #383).
func TestAssigneePickerOnlyForItsTask(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	asked := h.selected()
	cmd := h.m.openAssigneePicker()
	if cmd == nil {
		t.Fatal("the members are not read")
	}
	came := cmd()

	h.key("j")
	if h.selected() == asked {
		t.Fatal("the selection did not move")
	}
	h.send(came)
	if p := h.m.picker; p != nil {
		t.Fatalf("the chooser opened for %s, asked for %s", p.task.GID, asked)
	}

	h.key("k")
	h.send(came)
	if p := h.m.picker; p == nil || p.kind != pickAssignee || p.task.GID != asked {
		t.Fatalf("no chooser for %s: %+v", asked, p)
	}
}
