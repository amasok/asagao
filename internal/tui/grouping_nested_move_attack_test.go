package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// otherStore is groupingStore with a task with no section (その他) and one in a section that
// is not found, both of the assignee Me.
func otherStore(t *testing.T, stored string) *harness {
	t.Helper()
	st := groupingStore(t)
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(context.Background(), []asana.Task{
		{GID: "o1", Name: "どこにも属さない", Assignee: ref("me", "Me"), Memberships: []asana.Membership{{Project: ref("p1", "")}}},
		{GID: "o2", Name: "消えた節の子", Assignee: ref("me", "Me"), Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("gone", "")}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGroupBy(context.Background(), "p1", stored); err != nil {
		t.Fatal(err)
	}
	return projectHarness(t, st, nil)
}

// rowOfHeader is the index of the first header row whose text contains s at level.
func (h *harness) rowOfHeader(s string, level int) int {
	h.t.Helper()
	for i, r := range h.m.list.rows {
		if r.isHeader() && !r.note && r.level == level && strings.Contains(ansi.Strip(r.header), s) {
			return i
		}
	}
	h.t.Fatalf("no header %q at level %d", s, level)
	return -1
}

func (h *harness) dumpRows() string {
	var b strings.Builder
	for i, r := range h.m.list.rows {
		b.WriteString(strings.Join([]string{string(rune('0' + i%10)), ":", r.key, "|", ansi.Strip(r.header), "\n"}, " "))
	}
	return b.String()
}

// sectionOps are the section ops queued: none may name anything but a real section gid.
func (h *harness) sectionOpGIDs() []string {
	var out []string
	for _, op := range h.ops() {
		switch op.Kind {
		case outbox.KindRenameSection, outbox.KindInsertSection, outbox.KindDeleteSection, outbox.KindCreateSection:
			out = append(out, op.TaskGID)
		}
	}
	return out
}

// sectionActions change the section under the cursor.
var sectionActions = []string{"rename_section", "section_up", "section_down", "delete_section"}

// Sections first, the assignee second: every section action, on every row, on the section
// that is the cursor's parent, never on a child's key (<gid>|assignee:...).
func TestAttackNestedSectionKeysNeverQueueChildKey(t *testing.T) {
	t.Parallel()
	for _, key := range append(slices.Clone(sectionActions), "new_section") {
		h := nestedHarness(t, "section,assignee")
		for i, r := range h.m.list.rows {
			if !r.selectable() {
				continue
			}
			h.m.list.cursor = i
			h.m.status = ""
			h.byName(key)
			if h.m.prompt.mode != promptNone {
				if strings.Contains(h.m.prompt.renameGID, "|") || strings.Contains(h.m.prompt.newSectionAfter, "|") {
					t.Fatalf("%s on row %d: prompt carries a child key %q %q", key, i, h.m.prompt.renameGID, h.m.prompt.newSectionAfter)
				}
				h.key("esc")
			}
			if p := h.m.picker; p != nil {
				for _, it := range p.items {
					if strings.Contains(it.value, "|") {
						t.Fatalf("%s on row %d: picker value %q", key, i, it.value)
					}
				}
				h.key("esc")
			}
		}
		for _, g := range h.sectionOpGIDs() {
			if strings.Contains(g, "|") || (g != "s1" && g != "s2") {
				t.Fatalf("%s queued %q", key, g)
			}
		}
	}
}

// E / H on a child header (the assignee's group under a section) act on the section.
func TestAttackNestedSectionOnChildHeader(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "section,assignee")
	child := h.rowOfHeader("Partner", 1)
	h.m.list.cursor = child
	h.byName("rename_section")
	if h.m.prompt.mode != promptRenameSection || h.m.prompt.renameGID != "s2" {
		t.Fatalf("E on a child header: mode %v gid %q status %q\n%s", h.m.prompt.mode, h.m.prompt.renameGID, h.m.status, h.dumpRows())
	}
	h.key("esc")
	h.m.list.cursor = child
	h.byName("delete_section")
	if p := h.m.picker; p == nil || p.kind != pickDeleteSection || p.items[1].value != "s2" {
		t.Fatalf("H on a child header: %+v status %q", p, h.m.status)
	}
	h.key("esc")
	h.m.list.cursor = child
	h.byName("new_section")
	if h.m.prompt.mode != promptNewSection || h.m.prompt.newSectionAfter != "s2" {
		t.Fatalf("n on a child header: mode %v after %q", h.m.prompt.mode, h.m.prompt.newSectionAfter)
	}
	h.key("esc")
	if len(h.ops()) != 0 {
		t.Fatalf("ops queued: %+v", h.ops())
	}
}

// その他 and a section not found, as the first axis: no rename/move/delete from the parent,
// the children or the tasks; nothing is queued.
func TestAttackNestedSectionKeysOnOtherAndMissing(t *testing.T) {
	t.Parallel()
	h := otherStore(t, "section,assignee")
	var targets []int
	for i, r := range h.m.list.rows {
		if r.selectable() && (strings.Contains(r.key, "other") || strings.Contains(r.key, "desk-missing:") ||
			(r.task != nil && (r.task.GID == "o1" || r.task.GID == "o2"))) {
			targets = append(targets, i)
		}
	}
	if len(targets) == 0 {
		t.Fatalf("no rows for その他 / missing:\n%s", h.dumpRows())
	}
	for _, i := range targets {
		for _, key := range sectionActions {
			h.m.list.cursor = i
			h.byName(key)
			if h.m.prompt.mode != promptNone || h.m.picker != nil {
				t.Fatalf("%s on row %d (%s) opened a prompt %v / picker %+v\n%s", key, i, h.m.list.rows[i].key, h.m.prompt.mode, h.m.picker, h.dumpRows())
			}
		}
	}
	if got := h.sectionOpGIDs(); len(got) != 0 {
		t.Fatalf("section ops queued: %v\n%s", got, h.dumpRows())
	}
}

// The second axis a section, the first the assignee: no section op reaches the outbox.
func TestAttackNestedSectionSecondNeverWrites(t *testing.T) {
	t.Parallel()
	h := otherStore(t, "assignee,section")
	for i, r := range h.m.list.rows {
		if !r.selectable() {
			continue
		}
		for _, key := range sectionActions {
			h.m.list.cursor = i
			h.byName(key)
			if h.m.prompt.mode != promptNone || h.m.picker != nil {
				t.Fatalf("%s on row %d opened a prompt/picker", key, i)
			}
		}
	}
	if len(h.ops()) != 0 {
		t.Fatalf("ops %+v", h.ops())
	}
}

// One axis: the section keys act on the header as before (not through the parent code).
func TestAttackOneAxisSectionKeysUnchanged(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "section")
	h.m.selectInList("t4")
	h.byName("rename_section")
	if h.m.prompt.mode != promptRenameSection || h.m.prompt.renameGID != "s2" {
		t.Fatalf("one axis E: %v %q", h.m.prompt.mode, h.m.prompt.renameGID)
	}
	h.key("esc")
	// grouped by the assignee alone: sections do not apply
	h2 := nestedHarness(t, "assignee")
	h2.m.selectInList("t1")
	h2.byName("rename_section")
	if h2.m.prompt.mode != promptNone || h2.m.status != tSectionsOnlyBySection.In(h2.m.lang) {
		t.Fatalf("assignee alone: %v %q", h2.m.prompt.mode, h2.m.status)
	}
}

// One axis: m goes straight to the value chooser, as before (no axis step), and on a
// header without marks it behaves as it did (no new status line).
func TestAttackOneAxisMoveUnchanged(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee")
	h.m.selectInList("t1")
	h.key("m", "m")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatalf("one axis m: %+v", h.m.picker)
	}
	h.key("esc", "esc") // the chooser, then the window it is in
	h.m.list.cursor = 0
	h.m.status = ""
	h.byName("move")
	if h.m.picker != nil && h.m.picker.kind == pickGroupAxis {
		t.Fatal("axis chooser in a one-axis list")
	}
	if h.m.status == tMoveNoTask.In(h.m.lang) {
		t.Fatal("two-level status in a one-axis list")
	}
	hf := nestedHarness(t, "field:cf")
	hf.m.selectInList("t1")
	hf.key("m", "m")
	if hf.m.picker == nil || hf.m.picker.kind != pickGroupValue {
		t.Fatalf("field alone m: %+v", hf.m.picker)
	}
}

// m on a child header with no marks says so; with marks it goes to the marked ones (the
// marks are not narrowed to the header).
func TestAttackNestedMoveChildHeader(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	child := h.rowOfHeader("進行中", 1)
	h.m.list.cursor = child
	h.byName("move")
	if h.m.picker != nil || h.m.status != tMoveNoTask.In(h.m.lang) {
		t.Fatalf("no marks on a child header: picker %+v status %q", h.m.picker, h.m.status)
	}
	h.m.selectInList("t4")
	h.key("V")
	h.m.list.cursor = child
	h.key("m", "m")
	h.pickLabel("2 段目")
	if h.m.picker == nil || len(h.m.picker.bulk) != 1 || h.m.picker.bulk[0].GID != "t4" {
		t.Fatalf("marks on a header: %+v", h.m.picker)
	}
	h.pickLabel("進行中")
	h.key("y")
	if got := h.opsOf(outbox.KindSetCustomField); !slices.Equal(got, []string{"t4"}) {
		t.Fatalf("ops %v", got)
	}
	if v := h.fieldValue("t1", "cf"); v != "a" {
		t.Fatalf("t1 changed: %v", v)
	}
}

// The menu (space) shows m on a header only when two axes; its footer/hint says so, and
// a one-axis header does not list the action.
func TestAttackNestedMoveMenuOnHeader(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	h.m.list.cursor = 0
	if !slices.Contains(h.availableIDs(), "move") {
		t.Fatalf("move not offered on the parent header: %v", h.availableIDs())
	}
	h1 := nestedHarness(t, "assignee")
	h1.m.list.cursor = 0
	if slices.Contains(h1.availableIDs(), "move") {
		t.Fatalf("move offered on a one-axis header: %v", h1.availableIDs())
	}
	// the board is not nested: no header, a card is selected
	h.key("v", "v")
	if h.m.nestedList() {
		t.Fatal("the board is not a nested list")
	}
}

// The board uses the first axis only: H / L write the first's value, never the second's.
func TestAttackNestedBoardWritesFirstAxis(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "field:cf,assignee")
	h.key("v", "v")
	h.m.selectInBoard("t1")
	before := h.assigneeOf("t1")
	h.moveCardTo("進行中")
	if v := h.fieldValue("t1", "cf"); v == "a" {
		t.Fatalf("the field was not moved: %v status %q", v, h.m.status)
	}
	if h.assigneeOf("t1") != before {
		t.Fatalf("the assignee (second axis) changed: %q", h.assigneeOf("t1"))
	}
	h2 := nestedHarness(t, "assignee,field:cf")
	h2.key("v", "v")
	h2.m.selectInBoard("t1")
	h2.moveCardTo("Partner")
	if v := h2.fieldValue("t1", "cf"); v != "a" {
		t.Fatalf("the board wrote the second axis (field): %v", v)
	}
	if h2.assigneeOf("t1") == "me" {
		t.Fatalf("the assignee not moved on the board: %q status %q", h2.assigneeOf("t1"), h2.m.status)
	}
}

// ctrl+v on a task marks its group of the second axis only; on a child header the same
// group; on a parent header every child's tasks; and a second press unmarks.
func TestAttackNestedMarkGroupLevels(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	h.m.list.cursor = h.rowOfHeader("進行中", 1) // 進行中 of Me: t2
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t2") {
		t.Fatalf("child header: %v", h.m.list.marked)
	}
	h.byName("mark_group")
	if len(h.m.list.marked) != 0 {
		t.Fatalf("not unmarked: %v", h.m.list.marked)
	}
	// Partner: t4 only; Me's are untouched
	h.m.list.cursor = h.rowOfHeader("Partner", 0)
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t4") {
		t.Fatalf("Partner: %v", h.m.list.marked)
	}
	// marking Me then, with t4 already marked: all of Me are marked, t4 stays
	h.m.list.cursor = h.rowOfHeader("Me", 0)
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3", "t4") {
		t.Fatalf("Me with t4: %v", h.m.list.marked)
	}
	// pressing on Me again unmarks Me's tasks only
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t4") {
		t.Fatalf("unmark Me: %v", h.m.list.marked)
	}
}

// The tasks of a collapsed group are not marked: a collapsed parent (every child under it
// hidden) marks nothing and says so; a collapsed child leaves its tasks out of the parent's.
func TestAttackNestedMarkGroupCollapsed(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	me := h.rowOfHeader("Me", 0)
	h.m.list.cursor = me
	h.key("enter") // collapse (the group's toggle key)
	if !h.m.list.collapsed[h.m.list.rows[h.rowOfHeader("Me", 0)].key] {
		// not the key; use toggleGroup directly
		h.m.toggleGroup()
	}
	if !h.m.list.collapsed[h.m.list.rows[h.rowOfHeader("Me", 0)].key] {
		t.Fatalf("Me not collapsed: %v", h.m.list.collapsed)
	}
	h.m.list.cursor = h.rowOfHeader("Me", 0)
	h.m.status = ""
	h.byName("mark_group")
	if len(h.m.list.marked) != 0 {
		t.Fatalf("a collapsed parent marked hidden tasks: %v", h.m.list.marked)
	}
	if h.m.status != tBulkGroupEmpty.In(h.m.lang) {
		t.Fatalf("status %q", h.m.status)
	}
}

func TestAttackNestedMarkGroupCollapsedChild(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	child := h.rowOfHeader("進行中", 1)
	h.m.list.cursor = child
	h.m.toggleGroup()
	if !h.m.list.collapsed[h.m.list.rows[h.rowOfHeader("進行中", 1)].key] {
		t.Fatalf("child not collapsed: %v", h.m.list.collapsed)
	}
	h.m.list.cursor = h.rowOfHeader("Me", 0)
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t1", "t3") {
		t.Fatalf("Me with the 進行中 child collapsed (t2 hidden): %v", h.m.list.marked)
	}
	// on the collapsed child itself: nothing shown, nothing marked
	h.m.list.marked = nil
	h.m.list.cursor = h.rowOfHeader("進行中", 1)
	h.byName("mark_group")
	if len(h.m.list.marked) != 0 {
		t.Fatalf("collapsed child marked: %v", h.m.list.marked)
	}
}

// A parent's range stops at the next parent, and at a group of one axis; the first row of
// the next parent's tasks are never taken (the last parent too).
func TestAttackNestedMarkGroupBoundaries(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	last := h.rowOfHeader("Partner", 0)
	h.m.list.cursor = last
	start, end := groupRows(h.m.list.rows, last)
	if end != len(h.m.list.rows) || start != last+1 {
		t.Fatalf("last parent range [%d,%d) of %d rows", start, end, len(h.m.list.rows))
	}
	first := h.rowOfHeader("Me", 0)
	start, end = groupRows(h.m.list.rows, first)
	if start != first+1 || end != last {
		t.Fatalf("first parent range [%d,%d), want [%d,%d)", start, end, first+1, last)
	}
	// out of range / empty list
	if s, e := groupRows(nil, 0); s != 0 || e != 0 {
		t.Fatalf("empty: %d %d", s, e)
	}
	if s, e := groupRows(h.m.list.rows, len(h.m.list.rows)); s != 0 || e != 0 {
		t.Fatalf("past the end: %d %d", s, e)
	}
}

// One axis: ctrl+v is unchanged (a task's group, a header's tasks).
func TestAttackOneAxisMarkGroupUnchanged(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee")
	h.m.selectInList("t3")
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3") {
		t.Fatalf("Me: %v", h.m.list.marked)
	}
	h.byName("mark_group")
	h.m.selectInList("t4")
	h.byName("mark_group")
	if !reflectKeys(h.m.list.marked, "t4") {
		t.Fatalf("Partner: %v", h.m.list.marked)
	}
}

// m on the second axis in the middle of a pending local change (a task whose assignee is
// pending in the outbox): the second axis's write leaves the pending assignee alone.
func TestAttackNestedMovePendingFirstAxis(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	h.key("m", "m")
	h.pickLabel("1 段目")
	h.pickLabel("Partner")
	if len(h.ops()) != 1 {
		t.Fatalf("assign queued %+v status %q", h.ops(), h.m.status)
	}
	h.m.selectInList("t1")
	h.key("m", "m")
	h.pickLabel("2 段目")
	h.pickLabel("進行中")
	var fieldOps, otherOps int
	for _, op := range h.ops() {
		if op.Kind == outbox.KindSetCustomField {
			fieldOps++
		} else {
			otherOps++
		}
	}
	if fieldOps != 1 || otherOps != 1 {
		t.Fatalf("ops %+v", h.ops())
	}
	if a := h.assigneeOf("t1"); a != "u2" {
		t.Fatalf("pending assignee lost: %q", a)
	}
}

// The axis chooser's bad input: a value not an index, out of range, or a stale chooser
// after the grouping changed to one axis, writes nothing.
func TestAttackNestedAxisChosenGarbage(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	h.m.selectInList("t1")
	p := &picker{kind: pickGroupAxis, axes: slices.Clone(h.m.list.grouping)}
	for _, v := range []string{"", "x", "-1", "2", "99", "1e0"} {
		if cmd := h.m.groupAxisChosen(p, pickerItem{value: v}); cmd != nil {
			t.Fatalf("value %q returned a command", v)
		}
	}
	if len(h.ops()) != 0 {
		t.Fatalf("ops %+v", h.ops())
	}
}

// moveCard on a local-only task already being sent to Asana refuses, on any axis.
func TestAttackNestedMoveCardSendingRefused(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	var tk readmodel.TaskSummary
	tk.GID = "desk-x"
	tk.Place = gid.PlaceDesk
	tk.SendingTo = "9999"
	for _, ax := range h.m.list.grouping {
		if cmd := h.m.moveCard(tk, ax, taskGroup{Key: "k", Name: "n", Value: "b"}); cmd != nil {
			t.Fatalf("axis %v returned a command", ax.Kind)
		}
	}
	if len(h.ops()) != 0 {
		t.Fatalf("ops %+v", h.ops())
	}
}

// The footer hint while tasks are marked reads regroup for two axes only.
func TestAttackNestedMoveHint(t *testing.T) {
	t.Parallel()
	h := nestedHarness(t, "assignee,field:cf")
	if got := h.m.moveHint(); got != "分けた値" {
		t.Fatalf("hint %q", got)
	}
	h1 := nestedHarness(t, "assignee")
	if got := h1.m.moveHint(); got == "分けた値" {
		t.Fatalf("one axis hint %q", got)
	}
}
