package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// More attack tests for Issue #240 stage 3: English, narrow widths, repeated toggling,
// choosers with nothing to offer, odd names.

// English shows no Japanese in the choosers, the badge row or the empty text.
func TestNarrowAttack2English(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.lang = i18n.En
	narrowOpenProject(h)
	h.tagPicker()
	pickAt(t, h, "g1")
	pickAt(t, h, "g2")
	s := h.screen()
	for _, want := range []string{"Filter by tag (2, any)", "Match: any ⇄ all", "Clear this filter", "enter/space toggle"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q:\n%s", want, s)
		}
	}
	pickAt(t, h, narrowMatch)
	if s := h.screen(); !strings.Contains(s, "Filter by tag (2, all)") {
		t.Fatalf("all:\n%s", s)
	}
	h.key("esc")
	h.run(h.m.openAssigneeFilterPicker())
	if h.m.picker == nil {
		t.Fatalf("no assignee chooser: %q", h.m.status)
	}
	pickAt(t, h, "me")
	s = h.screen()
	if !strings.Contains(s, "Filter by assignee (1)") || !strings.Contains(s, "me") {
		t.Fatalf("assignee chooser:\n%s", s)
	}
	h.key("esc")
	h.m.list.assigneeFilters = []namedGID{{gid: "nobody", name: "x"}}
	h.m.list.tagFilters = nil
	h.run(h.m.loadTasks())
	s = h.screen()
	if !strings.Contains(s, "Narrowed by an assignee") {
		t.Fatalf("empty text:\n%s", s)
	}
	for _, line := range strings.Split(s, "\n") {
		for _, r := range line {
			if r >= 0x3040 && r <= 0x30ff { // kana
				if strings.Contains(line, "絞") {
					t.Fatalf("Japanese in English UI: %q", line)
				}
			}
		}
	}
}

// Narrow terminals: the header and the choosers never exceed the width or panic.
func TestNarrowAttack2NarrowTerminal(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 30, 40} {
		h := newHarnessWithExtras(t, w, 20)
		narrowOpenProject(h)
		h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}, {gid: "g2", name: "手続き系"}}
		h.m.list.fieldFilters = []fieldFilter{{field: "f", fieldName: "優先度", value: "高"}}
		h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}}
		h.run(h.m.loadTasks())
		h.tagPicker()
		for i, line := range strings.Split(h.screen(), "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Fatalf("w=%d line %d is %d wide: %q", w, i, got, line)
			}
		}
	}
}

// Toggling the same tag many times, and on/off in any order, ends where the parity says.
func TestNarrowAttack2RepeatedToggle(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.tagPicker()
	for i := 0; i < 51; i++ {
		pickAt(t, h, "g1")
		if i%3 == 0 {
			pickAt(t, h, "g2")
			pickAt(t, h, "g2")
		}
	}
	if !reflect.DeepEqual(h.m.list.tagFilters, []namedGID{{gid: "g1", name: "買い物"}}) {
		t.Fatalf("%v", h.m.list.tagFilters)
	}
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("%v", got)
	}
	n := 0
	for _, it := range h.m.picker.items {
		if it.checked {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d checked", n)
	}
	// cursor stays inside the items and the list cursor resets
	if h.m.picker.cursor < 0 || h.m.picker.cursor >= len(h.m.picker.items) {
		t.Fatalf("cursor %d", h.m.picker.cursor)
	}
}

// The field chooser opens with nothing on offer when a filter is chosen (to take it off),
// and says so when there is nothing at all.
func TestNarrowAttack2FieldPickerNoOptions(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showFieldFilterPickerOf(nil, "")
	if h.m.picker != nil || h.m.status == "" {
		t.Fatalf("picker %v status %q", h.m.picker, h.m.status)
	}
	h.m.list.fieldFilters = []fieldFilter{{field: "f1", fieldName: "優先度", value: "高"}}
	h.m.showFieldFilterPickerOf(nil, "")
	if h.m.picker == nil {
		t.Fatal("no chooser to take the filter off")
	}
	pickAt(t, h, fieldOptionValue(h.m.list.fieldFilters[0]))
	if len(h.m.list.fieldFilters) != 0 {
		t.Fatalf("not taken off: %v", h.m.list.fieldFilters)
	}
}

// The same option name in two fields is two filters, taken off one at a time.
func TestNarrowAttack2SameValueTwoFields(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showFieldFilterPickerOf([]readmodel.FieldOption{
		{FieldGID: "f1", FieldName: "優先度", Option: "高", Tasks: 1},
		{FieldGID: "f2", FieldName: "重要度", Option: "高", Tasks: 1},
	}, "")
	pickAt(t, h, "f1\x00優先度\x00高")
	pickAt(t, h, "f2\x00重要度\x00高")
	if len(h.m.list.fieldFilters) != 2 {
		t.Fatalf("%v", h.m.list.fieldFilters)
	}
	ms := fieldMatches(h.m.list.fieldFilters)
	if len(ms) != 2 {
		t.Fatalf("%+v", ms)
	}
	pickAt(t, h, "f1\x00優先度\x00高")
	if !reflect.DeepEqual(h.m.list.fieldFilters, []fieldFilter{{field: "f2", fieldName: "重要度", value: "高"}}) {
		t.Fatalf("%v", h.m.list.fieldFilters)
	}
}

// A field name with a NUL still toggles on and off (the item's value carries the name).
func TestNarrowAttack2FieldNameWithNUL(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showFieldFilterPickerOf([]readmodel.FieldOption{
		{FieldGID: "f1", FieldName: "優\x00先", Option: "高", Tasks: 1},
	}, "")
	for i := 0; i < 2; i++ {
		h.m.picker.cursor = 1
		h.key("enter")
		want := 1 - i
		if len(h.m.list.fieldFilters) != want {
			t.Fatalf("toggle %d: %+v", i, h.m.list.fieldFilters)
		}
	}
}

// With no one to choose, the chooser stays closed; with only a chosen person gone, it opens.
func TestNarrowAttack2AssigneeNoPeople(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.showAssigneeFilterPicker(assigneeFilterMsg{})
	if h.m.picker != nil || h.m.status == "" {
		t.Fatalf("%v %q", h.m.picker, h.m.status)
	}
	h.m.list.assigneeFilters = []namedGID{{gid: "gone", name: "去った人"}}
	h.m.showAssigneeFilterPicker(assigneeFilterMsg{})
	if h.m.picker == nil {
		t.Fatal("a chosen person who is gone cannot be taken off")
	}
	pickAt(t, h, "gone")
	if len(h.m.list.assigneeFilters) != 0 {
		t.Fatal("not off")
	}
}

// A load error of the people only says so; it does not open or change anything.
func TestNarrowAttack2AssigneeError(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "P"}}
	h.send(assigneeFilterMsg{err: errString("boom\x1b[31m")})
	if h.m.picker != nil || len(h.m.list.assigneeFilters) != 1 || !strings.Contains(h.m.status, "boom") {
		t.Fatalf("%v %v %q", h.m.picker, h.m.list.assigneeFilters, h.m.status)
	}
	if strings.Contains(h.screen(), "boom\x1b") {
		t.Fatal("escape sequence shown")
	}
}

// The chooser arriving after the user left the project for My Tasks does not open.
func TestNarrowAttack2AssigneePickerArrivesOnMyTasks(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.send(assigneeFilterMsg{users: []readmodel.UserRef{{GID: "u2", Name: "P"}}, me: "me"})
	if h.m.picker != nil {
		t.Fatal("opened on My Tasks")
	}
}

// Narrowing by a tag then opening another project: the list is loaded with the filter by
// gid, not left showing the old project's rows.
func TestNarrowAttack2TagKeptAcrossScopes(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}}
	narrowOpenProject(h)
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("%v", got)
	}
	h.key("h", "k", "k", "k", "k", "k", "l")
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("back on My Tasks: %v", got)
	}
}

// A saved search shown on My Tasks lets the assignee apply; leaving it takes it off again.
func TestNarrowAttack2SavedSearchOnMyTasksAssignee(t *testing.T) {
	t.Parallel()
	h := savedSearchHarness(t, savedSearchFile(t, readmodel.SavedSearch{Name: "all", Assignee: "any"}))
	h.run(h.m.applySavedSearch("all"))
	if h.m.assigneeFilterOff() {
		t.Fatal("the assignee chooser is off under a saved search")
	}
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "P"}}
	h.run(h.m.loadTasks())
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("saved search narrowed by Partner: %v", got)
	}
	h.run(h.m.applySavedSearch(clearSavedSearch))
	if !h.m.assigneeFilterOff() {
		t.Fatal("the assignee chooser is on My Tasks again")
	}
}
