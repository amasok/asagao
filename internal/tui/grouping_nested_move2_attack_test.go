package tui

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Marked tasks, the second axis a section: only the sections change, the assignees stay.
func TestAttackNestedMoveMarkedSectionAxis(t *testing.T) {
	h := nestedHarness(t, "assignee,section")
	h.m.selectInList("t1")
	h.key("V")
	h.m.selectInList("t4")
	h.key("V")
	h.key("m", "m")
	h.pickLabel("2 段目")
	if h.m.picker == nil || h.m.picker.kind != pickSection {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("手続き")
	h.key("y")
	if h.sectionOf("t1") != "s2" {
		t.Fatalf("t1 section %q status %q ops %+v", h.sectionOf("t1"), h.m.status, h.ops())
	}
	if h.assigneeOf("t1") != "me" || h.assigneeOf("t4") != "u2" {
		t.Fatal("assignees changed")
	}
	for _, op := range h.ops() {
		if op.Kind == outbox.KindSetCustomField {
			t.Fatalf("unexpected op %+v", op)
		}
	}
}

// Marked tasks, the first axis the assignee, the second a field: the field stays.
func TestAttackNestedMoveMarkedFirstAxisKeepsSecond(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("V")
	h.m.selectInList("t2")
	h.key("V")
	h.key("m", "m")
	h.pickLabel("1 段目")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("Partner")
	h.key("y")
	if h.assigneeOf("t1") != "u2" || h.assigneeOf("t2") != "u2" {
		t.Fatalf("assignees %q %q, status %q", h.assigneeOf("t1"), h.assigneeOf("t2"), h.m.status)
	}
	if h.fieldValue("t1", "cf") != "a" || h.fieldValue("t2", "cf") != "b" {
		t.Fatalf("field changed: %v %v", h.fieldValue("t1", "cf"), h.fieldValue("t2", "cf"))
	}
	if got := h.opsOf(outbox.KindSetCustomField); len(got) != 0 {
		t.Fatalf("field ops %v", got)
	}
}

// Sections first, the assignee second: m on the second changes the assignee only.
func TestAttackNestedMoveSectionFirstAssigneeSecond(t *testing.T) {
	h := nestedHarness(t, "section,assignee")
	h.m.selectInList("t2")
	h.key("m", "m")
	h.pickLabel("2 段目")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("Partner")
	if h.assigneeOf("t2") != "u2" || h.sectionOf("t2") != "s2" {
		t.Fatalf("assignee %q section %q", h.assigneeOf("t2"), h.sectionOf("t2"))
	}
	for _, g := range h.sectionOpGIDs() {
		t.Fatalf("section op %q", g)
	}
	// the first axis: the section picker; the assignee stays
	h.m.selectInList("t2")
	h.key("m", "m")
	h.pickLabel("1 段目")
	if h.m.picker == nil || h.m.picker.kind != pickSection {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("家具")
	if h.sectionOf("t2") != "s1" || h.assigneeOf("t2") != "u2" {
		t.Fatalf("section %q assignee %q", h.sectionOf("t2"), h.assigneeOf("t2"))
	}
}

// A stale value chooser (a key no group has, or a zero axis) writes nothing.
func TestAttackNestedGroupValueChosenStale(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("m", "m")
	h.pickLabel("2 段目")
	p := h.m.picker
	if p == nil || p.kind != pickGroupValue {
		t.Fatalf("picker %+v", p)
	}
	for _, v := range []string{"", "zzz", "|", "a|b"} {
		if cmd := h.m.groupValueChosen(p, pickerItem{value: v}); cmd != nil && v != "" {
			t.Fatalf("value %q returned a command", v)
		}
	}
	zero := *p
	zero.axis = grouping{}
	if cmd := h.m.groupValueChosen(&zero, pickerItem{value: "b"}); cmd != nil {
		t.Fatal("zero axis returned a command")
	}
	if got := h.ops(); len(got) != 0 {
		t.Fatalf("ops %+v", got)
	}
}

// The axis chooser left open while the grouping drops to one axis: the stale axis is the
// one chosen, never an out-of-range panic; a non-task row writes nothing.
func TestAttackNestedStaleAxisChooser(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("m", "m")
	p := h.m.picker
	h.key("esc")
	h.m.list.grouping = h.m.list.grouping[:1]
	h.m.list.cursor = 0
	if cmd := h.m.groupAxisChosen(p, pickerItem{value: "1"}); cmd != nil && h.m.picker == nil {
		t.Fatalf("cmd without picker")
	}
	if got := h.ops(); len(got) != 0 {
		t.Fatalf("ops %+v", got)
	}
	_ = slices.Clone(h.ops())
}
