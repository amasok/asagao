package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// nestedHarness opens p1 of groupingStore grouped by stored (two axes).
func nestedHarness(t *testing.T, stored string) *harness {
	t.Helper()
	st := groupingStore(t)
	if err := st.SetGroupBy(context.Background(), "p1", stored); err != nil {
		t.Fatal(err)
	}
	return projectHarness(t, st, nil)
}

func (h *harness) assigneeOf(task string) string {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), task)
	if err != nil {
		h.t.Fatal(err)
	}
	if d.Assignee == nil {
		return ""
	}
	return d.Assignee.GID
}

func (h *harness) sectionOf(task string) string {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), task)
	if err != nil {
		h.t.Fatal(err)
	}
	return d.Memberships[0].SectionGID
}

// m in a list of two axes first asks which axis to change (the cursor on the first), then
// writes the chosen axis's value only: the second's value never goes to the first's.
func TestNestedMoveSecondAxis(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("m", "m")
	if h.m.picker == nil || h.m.picker.kind != pickGroupAxis {
		t.Fatalf("m should ask which axis: %+v status %q", h.m.picker, h.m.status)
	}
	if got, want := h.pickerLabels(), []string{"1 段目: 担当者", "2 段目: 作業ステータス"}; !slices.Equal(got, want) || h.m.picker.cursor != 0 {
		t.Fatalf("axes = %q cursor %d, want %q at 0", got, h.m.picker.cursor, want)
	}
	if h.m.picker.title != "変える項目" {
		t.Fatalf("title %q", h.m.picker.title)
	}
	h.pickLabel("2 段目")
	if h.m.picker == nil || h.m.picker.kind != pickGroupValue {
		t.Fatalf("the second axis should offer its values: %+v", h.m.picker)
	}
	h.pickLabel("進行中")
	if v := h.fieldValue("t1", "cf"); v != "b" {
		t.Fatalf("value = %v, want b", v)
	}
	if a := h.assigneeOf("t1"); a != "me" {
		t.Fatalf("the first axis (assignee) changed: %q", a)
	}
	if s := h.sectionOf("t1"); s != "s1" {
		t.Fatalf("the section changed: %q", s)
	}
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != outbox.KindSetCustomField || ops[0].TaskGID != "t1" {
		t.Fatalf("ops = %+v", ops)
	}

	// the first axis: the assignee's chooser (as m grouped by the assignee alone)
	h.m.selectInList("t2")
	h.key("m", "m")
	h.pickLabel("1 段目")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatalf("the first axis should offer the assignees: %+v status %q", h.m.picker, h.m.status)
	}
	h.key("esc")
	if len(h.ops()) != 1 {
		t.Fatalf("choosing the axis wrote: %+v", h.ops())
	}
}

// The first axis a field, the second the assignee: the first's values, the assignee kept.
func TestNestedMoveFirstAxisField(t *testing.T) {
	h := nestedHarness(t, "field:cf,assignee")
	h.m.selectInList("t4")
	h.key("m", "m")
	h.pickLabel("1 段目")
	if h.m.picker == nil || h.m.picker.kind != pickGroupValue {
		t.Fatalf("the first axis should offer its values: %+v", h.m.picker)
	}
	h.pickLabel("未着手")
	if v := h.fieldValue("t4", "cf"); v != "a" {
		t.Fatalf("value = %v, want a", v)
	}
	if a := h.assigneeOf("t4"); a != "u2" {
		t.Fatalf("the assignee changed: %q", a)
	}
	if ops := h.ops(); len(ops) != 1 || ops[0].Kind != outbox.KindSetCustomField || ops[0].TaskGID != "t4" {
		t.Fatalf("ops = %+v", ops)
	}
}

// The second axis a section: m moves the task to a section, its assignee kept.
func TestNestedMoveSectionAxis(t *testing.T) {
	h := nestedHarness(t, "assignee,section")
	h.m.selectInList("t1")
	h.key("m", "m")
	h.pickLabel("2 段目")
	if h.m.picker == nil || h.m.picker.kind != pickSection {
		t.Fatalf("the section axis should offer the sections: %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("手続き")
	if s := h.sectionOf("t1"); s != "s2" {
		t.Fatalf("section = %q, want s2", s)
	}
	if a := h.assigneeOf("t1"); a != "me" {
		t.Fatalf("the assignee changed: %q", a)
	}
}

// With marks, m asks the axis, then changes the marked tasks after the confirmation.
func TestNestedMoveMarked(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("V")
	h.m.selectInList("t4")
	h.key("V")
	h.m.list.cursor = 0 // on the parent header: the marks still go
	h.key("m", "m")
	if h.m.picker == nil || h.m.picker.kind != pickGroupAxis {
		t.Fatalf("m with marks should ask which axis: %+v status %q", h.m.picker, h.m.status)
	}
	h.pickLabel("2 段目")
	if h.m.picker == nil || h.m.picker.kind != pickGroupValue || len(h.m.picker.bulk) != 2 {
		t.Fatalf("the marked tasks' value chooser: %+v", h.m.picker)
	}
	h.pickLabel("進行中")
	h.key("y")
	if got := h.opsOf(outbox.KindSetCustomField); !slices.Equal(got, []string{"t1", "t4"}) {
		t.Fatalf("ops = %v, status %q", got, h.m.status)
	}
	for _, task := range []string{"t1", "t4"} {
		if v := h.fieldValue(task, "cf"); v != "b" {
			t.Fatalf("%s value = %v, want b", task, v)
		}
	}
	if h.assigneeOf("t1") != "me" || h.assigneeOf("t4") != "u2" {
		t.Fatal("the assignees changed")
	}
}

// m on a header without marks says so, and opens nothing; the label says 分けた値を変える.
func TestNestedMoveOnHeader(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.list.cursor = 0
	if !h.m.list.rows[0].parent {
		t.Fatal("row 0 should be the parent header")
	}
	h.byName("move") // (m on a heading is about its section)
	if h.m.picker != nil || h.m.status != tMoveNoTask.In(h.m.lang) {
		t.Fatalf("picker %+v status %q", h.m.picker, h.m.status)
	}
	if got := h.m.moveLabel(); got != "分けた値を変える" {
		t.Fatalf("label %q", got)
	}
	// the board: the first axis only (design 4)
	h.key("v", "v")
	if got := h.m.moveLabel(); !strings.Contains(got, "担当者") {
		t.Fatalf("board label %q", got)
	}
}

// ctrl+v: on a task its group of the second axis; on a parent header all its tasks shown.
func TestNestedMarkGroup(t *testing.T) {
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t2")
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t2") {
		t.Fatalf("進行中 of Me: %v", h.m.list.marked)
	}
	h.byName("mark_group") // unmark
	h.m.list.cursor = 0    // Me
	h.key("V")
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3") {
		t.Fatalf("Me: %v", h.m.list.marked)
	}
}

// Sections first, the assignee second: E renames the section of the parent header, not
// the child's key (<gid>|assignee:…), and the outbox gets the section's gid.
func TestNestedRenameSection(t *testing.T) {
	h := nestedHarness(t, "section,assignee")
	h.m.selectInList("t4") // 手続き › Partner
	h.byName("rename_section")
	if h.m.prompt.mode != promptRenameSection || h.m.prompt.renameGID != "s2" || h.m.prompt.input.Value() != "手続き" {
		t.Fatalf("prompt %v gid %q value %q, status %q", h.m.prompt.mode, h.m.prompt.renameGID, h.m.prompt.input.Value(), h.m.status)
	}
	h.m.prompt.input.SetValue("届け出")
	h.key("enter")
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != outbox.KindRenameSection || ops[0].TaskGID != "s2" {
		t.Fatalf("ops = %+v, status %q", ops, h.m.status)
	}
	// on the parent header too
	h.m.list.cursor = 0
	h.byName("rename_section")
	if h.m.prompt.renameGID != "s1" {
		t.Fatalf("on 家具: gid %q", h.m.prompt.renameGID)
	}
	h.key("esc")
	// down moves the parent's section
	h.m.selectInList("t1")
	h.byName("section_down")
	if got := h.opsOf(outbox.KindInsertSection); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("reorder ops = %v, status %q", got, h.m.status)
	}
}

// A section second (the first not sections): the section keys still refuse.
func TestNestedSectionKeysNeedSectionsFirst(t *testing.T) {
	h := nestedHarness(t, "assignee,section")
	h.m.selectInList("t1")
	h.byName("rename_section")
	if h.m.prompt.mode != promptNone || h.m.status != tSectionsOnlyBySection.In(h.m.lang) {
		t.Fatalf("prompt %v status %q", h.m.prompt.mode, h.m.status)
	}
}
