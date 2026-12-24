package tui

import (
	"reflect"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for Issue #240 stage 3 (TUI, design 6 章).

func calendarCount(h *harness) int {
	n := 0
	for _, ts := range h.m.cal.tasks {
		n += len(ts)
	}
	return n
}

// msgsOf runs cmd and returns the messages it makes (a batch flattened).
func msgsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch m := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range m {
			out = append(out, msgsOf(c)...)
		}
		return out
	default:
		return []tea.Msg{m}
	}
}

func narrowOpenProject(h *harness) { h.key("h", "j", "j", "j", "j", "j", "l") }

// A toggle never writes into the slices a running load was given, even with spare room.
func TestNarrowAttackToggleDoesNotWriteIntoLoadsSlice(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = append(make([]namedGID, 0, 16), namedGID{gid: "g1", name: "買い物"})
	h.m.list.assigneeFilters = append(make([]namedGID, 0, 16), namedGID{gid: "u2", name: "P"})
	h.m.list.fieldFilters = append(make([]fieldFilter, 0, 16), fieldFilter{field: "f1", fieldName: "n", value: "a"})
	n := h.m.narrowing()
	n.assignees = h.m.list.assigneeFilters // My Tasks leaves assignees out of narrowing()
	oldTags, oldAs, oldFs := n.tags, n.assignees, n.fields
	wantTags := append([]namedGID(nil), n.tags...)
	wantAs := append([]namedGID(nil), n.assignees...)
	wantFs := append([]fieldFilter(nil), n.fields...)
	narrowOpenProject(h)

	h.m.showTagPicker([]readmodel.TagCount{{GID: "g1", Name: "買い物"}, {GID: "g2", Name: "手続き系"}})
	pickAt(t, h, "g2")
	pickAt(t, h, "g1")
	pickAt(t, h, "g2")
	h.m.showFieldFilterPickerOf([]readmodel.FieldOption{{FieldGID: "f1", FieldName: "n", Option: "b", Tasks: 1}}, "")
	pickAt(t, h, fieldOptionValue(fieldFilter{field: "f1", fieldName: "n", value: "b"}))
	h.m.showAssigneeFilterPicker(assigneeFilterMsg{users: []readmodel.UserRef{{GID: "u3", Name: "Q"}}, me: "me"})
	pickAt(t, h, "u3")
	pickAt(t, h, "me")

	if !reflect.DeepEqual(oldTags, wantTags) || !reflect.DeepEqual(oldAs, wantAs) || !reflect.DeepEqual(oldFs, wantFs) {
		t.Fatalf("a toggle wrote into a slice a load holds: %+v %+v %+v", oldTags, oldAs, oldFs)
	}
	if oldTags[:cap(oldTags)][1].gid != "" || oldAs[:cap(oldAs)][1].gid != "" || oldFs[:cap(oldFs)][1].field != "" {
		t.Fatal("wrote past the end of an old slice")
	}
}

// Loads running in the background while the choosers keep toggling (run with -race).
func TestNarrowAttackToggleWhileLoading(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.tagPicker()
	p := h.m.picker
	var cmds []tea.Cmd
	for i := 0; i < 12; i++ {
		g := []string{"g1", "g2"}[i%2]
		cmds = append(cmds, h.m.pickTagFilter(p, pickerItem{value: g, name: g}))
	}
	var wg sync.WaitGroup
	for _, c := range cmds {
		wg.Add(1)
		go func() { defer wg.Done(); msgsOf(c) }()
	}
	for i := 0; i < 6; i++ { // more toggling meanwhile
		h.m.pickTagFilter(p, pickerItem{value: "g1", name: "買い物"})
	}
	wg.Wait()
}

// An older load arriving after a newer toggle does not replace the list.
func TestNarrowAttackStaleLoadIgnored(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.tagPicker()
	c1 := h.m.pickTagFilter(h.m.picker, pickerItem{value: "g1", name: "買い物"}) // t1 only
	c2 := h.m.pickTagFilter(h.m.picker, pickerItem{value: "g1", name: "買い物"}) // off: all
	m1, m2 := msgsOf(c1), msgsOf(c2)
	for _, m := range m2 {
		h.send(m)
	}
	for _, m := range m1 {
		h.send(m)
	}
	if got := listGIDs(h); len(got) != 4 {
		t.Fatalf("the older load replaced the newer: %v", got)
	}
}

// One tag: "all" and "any" are the same; the badge uses | and the filter is not ANDed.
func TestNarrowAttackSingleTagAll(t *testing.T) {
	t.Parallel()
	n := narrowing{tags: []namedGID{{gid: "g1", name: "a"}}, tagsAll: true}
	var f readmodel.TaskFilter
	n.apply(&f)
	if f.TagsAll || !reflect.DeepEqual(f.Tags, []string{"g1"}) {
		t.Fatalf("filter: %+v", f)
	}
	if b := n.badges(100); !reflect.DeepEqual(b, []string{"#a"}) {
		t.Fatalf("badge: %v", b)
	}
	n.tags = append(n.tags, namedGID{gid: "g2", name: "b"})
	f = readmodel.TaskFilter{}
	n.apply(&f)
	if !f.TagsAll {
		t.Fatal("two tags, all")
	}
	// nothing chosen leaves a filter's own conditions
	f = readmodel.TaskFilter{Tags: []string{"x"}, TagsAll: true, AssigneeGIDs: []string{"y"}}
	narrowing{}.apply(&f)
	if !f.TagsAll || len(f.Tags) != 1 || len(f.AssigneeGIDs) != 1 {
		t.Fatalf("empty narrowing changed the filter: %+v", f)
	}
}

// tagsAll left on with no tags chosen does not leak into the filter.
func TestNarrowAttackTagsAllWithoutTags(t *testing.T) {
	t.Parallel()
	f := readmodel.TaskFilter{}
	narrowing{tagsAll: true}.apply(&f)
	if f.TagsAll || f.Tags != nil {
		t.Fatalf("%+v", f)
	}
}

// Toggling the match with one tag chosen or none does not break the list.
func TestNarrowAttackMatchToggleFewTags(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.tagPicker()
	pickAt(t, h, narrowMatch)
	pickAt(t, h, narrowMatch)
	if h.m.list.tagsAll || len(listGIDs(h)) != 4 {
		t.Fatalf("%v %v", h.m.list.tagsAll, listGIDs(h))
	}
	pickAt(t, h, "g1")
	pickAt(t, h, narrowMatch)
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("one tag, all: %v", got)
	}
	s := h.screen()
	if strings.Contains(s, "&") && strings.Contains(s, "#買い物&") {
		t.Fatalf("one tag shown as all:\n%s", s)
	}
}

// Badges: width extremes, wide characters, control characters in every axis.
func TestNarrowAttackBadgesEdges(t *testing.T) {
	t.Parallel()
	esc := "x\x1b[31m\x07y"
	n := narrowing{
		tags:      []namedGID{{name: esc}, {name: "かなり長い名前のタグ"}},
		fields:    []fieldFilter{{field: "f", fieldName: esc, value: esc}, {field: "f", fieldName: esc, value: "かなり長い値かなり長い値"}},
		assignees: []namedGID{{name: esc}, {name: "田中太郎"}},
	}
	for _, w := range []int{-5, 0, 1, 2, 3, 9, 30, 200} {
		for _, b := range n.badges(w) {
			if strings.ContainsAny(b, "\x1b\x07") {
				t.Fatalf("w=%d not termsafe: %q", w, b)
			}
		}
	}
	got := n.badges(0)
	if len(got) != 3 || !strings.Contains(got[0], "…(+1)") || !strings.Contains(got[1], "…(+1)") || !strings.Contains(got[2], "…(+1)") {
		t.Fatalf("w=0: %q", got)
	}
	// a single long value is never cut into the (+n) form
	one := narrowing{tags: []namedGID{{name: strings.Repeat("あ", 40)}}}
	if b := one.badges(10); strings.Contains(b[0], "…") {
		t.Fatalf("%q", b)
	}
	// nothing narrowed: no badge
	if b := (narrowing{}).badges(80); len(b) != 0 {
		t.Fatalf("%q", b)
	}
	// a field with several values in two fields keeps two badges in first-chosen order
	m := narrowing{fields: []fieldFilter{{field: "b", fieldName: "B", value: "1"}, {field: "a", fieldName: "A", value: "2"}, {field: "b", fieldName: "B", value: "3"}}}
	if b := m.badges(100); !reflect.DeepEqual(b, []string{"B=1|3", "A=2"}) {
		t.Fatalf("%q", b)
	}
}

// The header never overflows the width with many narrowings, and stays termsafe.
func TestNarrowAttackHeaderWidth(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 120} {
		h := newHarnessWithExtras(t, w, 24)
		narrowOpenProject(h)
		h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物\x1b[31m"}, {gid: "g2", name: "手続き系"}, {gid: "g3", name: "長い長い長い長い長い"}}
		h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}, {gid: "me", name: "自分"}}
		h.run(h.m.loadTasks())
		for i, line := range strings.Split(h.screen(), "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Fatalf("w=%d line %d is %d wide: %q", w, i, got, line)
			}
		}
		if strings.ContainsRune(h.m.render(), 0x07) {
			t.Fatal("bell in output")
		}
	}
}

// On My Tasks (searching too) the assignees neither apply nor show; a saved search in its
// place lets the chooser open again.
func TestNarrowAttackMyTasksAssignee(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}}
	before := len(h.m.narrowing().assignees)
	if before != 0 {
		t.Fatal("assignee in the narrowing on My Tasks")
	}
	h.m.search.query = "ガス"
	if len(h.m.narrowing().assignees) != 0 || h.m.narrowing().badges(100) != nil && len(h.m.narrowing().badges(100)) != 0 {
		t.Fatal("searching on My Tasks")
	}
	h.m.search.query = ""
	h.run(h.m.loadTasks())
	if len(listGIDs(h)) == 0 {
		t.Fatal("My Tasks emptied by an assignee that must not apply")
	}
	if s := h.screen(); strings.Contains(s, "担当者で絞り込んでいます") {
		t.Fatalf("the empty text on a non-empty list:\n%s", s)
	}
	// the window of f says why instead of its people
	h.key("f")
	if s := h.screen(); !strings.Contains(s, tAssigneeFilterMine.In(h.m.lang)) {
		t.Fatalf("f on My Tasks does not say why not:\n%s", s)
	}
	h.key("esc")
	// back to the project: it applies again, and the picker shows it chosen
	narrowOpenProject(h)
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("%v", got)
	}
	h.run(h.m.openAssigneeFilterPicker())
	if h.m.picker == nil || h.m.picker.kind != pickAssigneeFilter {
		t.Fatalf("no chooser: %q", h.m.status)
	}
	for _, it := range h.m.picker.items {
		if it.value == "u2" && !it.checked {
			t.Fatal("the chosen person is not checked")
		}
	}
}

// Tags and fields still apply on My Tasks.
func TestNarrowAttackMyTasksTagApplies(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = []namedGID{{gid: "g2", name: "手続き系"}} // t4 is Partner's
	h.run(h.m.loadTasks())
	if got := listGIDs(h); len(got) != 0 {
		t.Fatalf("my tasks with #手続き系: %v", got)
	}
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}}
	h.run(h.m.loadTasks())
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("%v", got)
	}
}

// A saved search chosen takes off every condition (all kinds, the match too).
func TestNarrowAttackSavedSearchClearsAll(t *testing.T) {
	t.Parallel()
	h := savedSearchHarness(t, savedSearchFile(t, readmodel.SavedSearch{Name: "契約", Query: "契約"}))
	h.m.list.tagFilters = []namedGID{{gid: "g1"}, {gid: "g2"}}
	h.m.list.tagsAll = true
	h.m.list.fieldFilters = []fieldFilter{{field: "f", value: "v"}}
	h.m.list.assigneeFilters = []namedGID{{gid: "u2"}}
	h.run(h.m.applySavedSearch("契約"))
	l := h.m.list
	if l.tagFilters != nil || l.tagsAll || l.fieldFilters != nil || l.assigneeFilters != nil {
		t.Fatalf("conditions left: %+v", l)
	}
	if l.saved == nil || l.saved.Name != "契約" {
		t.Fatal("not shown")
	}
	// leaving the saved search keeps what was then chosen (nothing) and loads
	h.run(h.m.applySavedSearch(clearSavedSearch))
	if h.m.list.saved != nil {
		t.Fatal("still saved")
	}
}

// Saved search conditions: each kind replaces whole, the others keep; tag_match too.
func TestNarrowAttackSavedRowsKinds(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	rows := func(x readmodel.SavedSearch, n narrowing) []string {
		t.Helper()
		rs, err := savedRows(h.m.ctx, h.m.lang, h.m.deps.App, x, "", filterOpen, n, testNow)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rs {
			if r.task != nil {
				out = append(out, r.task.GID)
			}
		}
		return out
	}
	x := readmodel.SavedSearch{Name: "s", Tag: "買い物", Assignee: "any"}
	// two tags chosen, any: the search's tag is replaced (t1 or t4)
	got := rows(x, narrowing{tags: []namedGID{{gid: "g1"}, {gid: "g2"}}})
	if len(got) != 2 {
		t.Fatalf("any of two: %v", got)
	}
	// two tags, all: none has both
	if got := rows(x, narrowing{tags: []namedGID{{gid: "g1"}, {gid: "g2"}}, tagsAll: true}); len(got) != 0 {
		t.Fatalf("all of two: %v", got)
	}
	// a saved search with tag_match all, the list picks one tag: any/one replaces the match
	x2 := readmodel.SavedSearch{Name: "s2", Tag: "買い物", TagMatch: "all", Assignee: "any"}
	if got := rows(x2, narrowing{tags: []namedGID{{gid: "g2"}}}); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("%v", got)
	}
	// an unknown gid narrows to nothing, not to everything
	if got := rows(x, narrowing{tags: []namedGID{{gid: "nope"}}}); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// Deleting a tag takes it off by gid only; cancelling or another tag leaves the filter.
func TestNarrowAttackDeleteTagByGID(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}, {gid: "g2", name: "手続き系"}}
	h.m.choosing.tag = readmodel.TagCount{GID: "g2", Name: "買い物"}                   // the name of the other one
	h.m.handleSectionTagPicker(&picker{kind: pickDeleteTag}, pickerItem{value: ""}) // やめる
	h.m.handleSectionTagPicker(&picker{kind: pickDeleteTag}, pickerItem{value: "g1"})
	if len(h.m.list.tagFilters) != 2 {
		t.Fatalf("left without a delete: %v", h.m.list.tagFilters)
	}
	h.m.handleSectionTagPicker(&picker{kind: pickDeleteTag}, pickerItem{value: "g2"})
	if !reflect.DeepEqual(h.m.list.tagFilters, []namedGID{{gid: "g1", name: "買い物"}}) {
		t.Fatalf("%v", h.m.list.tagFilters)
	}
	// not in the filter: nothing added
	h.m.choosing.tag = readmodel.TagCount{GID: "g9"}
	h.m.handleSectionTagPicker(&picker{kind: pickDeleteTag}, pickerItem{value: "g9"})
	if len(h.m.list.tagFilters) != 1 {
		t.Fatalf("a tag not in the filter was added: %v", h.m.list.tagFilters)
	}
}

// The calendar is narrowed by the tags and the assignees too.
func TestNarrowAttackCalendar(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.key("v", "v")
	if !h.m.calendarActive() {
		t.Fatal("no calendar")
	}
	all := calendarCount(h)
	if all == 0 {
		t.Fatal("fixture has nothing due in the month")
	}
	h.m.list.tagFilters = []namedGID{{gid: "g2", name: "手続き系"}}
	h.run(h.m.loadTasks())
	if n := calendarCount(h); n != 0 {
		t.Fatalf("tag g2 on my tasks: %d", n)
	}
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}}
	h.run(h.m.loadTasks())
	if n := calendarCount(h); n == 0 {
		t.Fatal("tag g1 emptied the calendar")
	}
	h.m.list.tagFilters = nil
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}}
	h.run(h.m.loadTasks()) // My Tasks: the assignee is not used
	if n := calendarCount(h); n != all {
		t.Fatalf("assignee used on My Tasks calendar: %d vs %d", n, all)
	}
}

// Field value with a NUL byte or a clashing value does not break the chooser's keys.
func TestNarrowAttackFieldValueWithNUL(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showFieldFilterPickerOf([]readmodel.FieldOption{
		{FieldGID: "f1", FieldName: "優先度", Option: "高\x00x", Tasks: 1},
		{FieldGID: "f1", FieldName: "優先度", Option: "低", Tasks: 1},
	}, "")
	for _, it := range h.m.picker.items {
		if strings.HasPrefix(it.value, "\x00") {
			continue
		}
		before := len(h.m.list.fieldFilters)
		h.m.picker.cursor = indexOfValue(h.m.picker, it.value)
		h.key("enter")
		if h.m.picker == nil {
			t.Fatal("chooser closed")
		}
		if len(h.m.list.fieldFilters) != before+1 {
			t.Fatalf("choosing %q did not toggle on (%d -> %d)", it.value, before, len(h.m.list.fieldFilters))
		}
	}
	for _, b := range h.m.narrowing().badges(200) {
		if strings.ContainsRune(b, 0) {
			t.Fatalf("NUL in the badge: %q", b)
		}
	}
}

func indexOfValue(p *picker, v string) int {
	for i, it := range p.items {
		if it.value == v {
			return i
		}
	}
	return -1
}

// A tag chosen but gone from the tag list stays in the chooser (to take it off).
func TestNarrowAttackChosenTagGoneStaysOffable(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.list.tagFilters = []namedGID{{gid: "gone", name: "消えた"}}
	h.run(h.m.loadTasks())
	if got := listGIDs(h); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	h.tagPicker()
	pickAt(t, h, "gone")
	if len(h.m.list.tagFilters) != 0 || len(listGIDs(h)) != 4 {
		t.Fatalf("%v %v", h.m.list.tagFilters, listGIDs(h))
	}
}

// A tag name with control characters is safe in the chooser and its title.
func TestNarrowAttackTagPickerTermsafe(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showTagPicker([]readmodel.TagCount{{GID: "g1", Name: "a\x1b]52;c;AAAA\x07b", Open: 1}})
	pickAt(t, h, "g1")
	out := h.m.render()
	if strings.Contains(out, "]52") && strings.Contains(out, "\x1b]52") {
		t.Fatalf("escape reached the screen: %q", out)
	}
}

// Empty-list explanations: a local project and a GitHub Project say they have no tags or
// assignees; an Asana project does not.
func TestNarrowAttackEmptyLocalProject(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	memo := ai.project("作業メモ")
	ai.task(desk.NewTask{ProjectGID: memo, Name: "メモ"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); !strings.Contains(s, "タグを持たない") && !strings.Contains(s, "担当者・タグを持たない") {
		t.Fatalf("local project:\n%s", s)
	}
	h.m.list.tagFilters = nil
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "P"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); !strings.Contains(s, "担当者・タグを持たない") {
		t.Fatalf("local project, assignee:\n%s", s)
	}
	h.m.list.assigneeFilters = nil
	h.m.list.fieldFilters = []fieldFilter{{field: "f", fieldName: "n", value: "v"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); strings.Contains(s, "担当者・タグを持たない") {
		t.Fatalf("a field-only narrowing blamed on tags:\n%s", s)
	}
}

func TestNarrowAttackEmptyGitHubProject(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarness(t, 160, 40)
	h.openGitHubProject("amasok/1")
	// a GitHub Project says so with its own note (the filters its items cannot have)
	explained := func(s, what string) bool {
		return strings.Contains(s, "担当者・タグを持たない") || strings.Contains(s, "GitHub の Item には"+what+"の絞り込みが効かない")
	}
	h.m.list.tagFilters = []namedGID{{gid: "x", name: "x"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); !explained(s, "タグ") {
		t.Fatalf("GitHub project, tag:\n%s", s)
	}
	h.m.list.tagFilters = nil
	h.m.list.assigneeFilters = []namedGID{{gid: "x", name: "x"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); !explained(s, "担当") {
		t.Fatalf("GitHub project, assignee:\n%s", s)
	}
	h.m.list.assigneeFilters = nil
	h.run(h.m.loadTasks())
	if s := h.screen(); strings.Contains(s, "担当者・タグを持たない") || strings.Contains(s, "絞り込みが効かない") {
		t.Fatalf("no narrowing, still explained:\n%s", s)
	}
}

func TestNarrowAttackEmptyAsanaProjectNoNote(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.list.tagFilters = []namedGID{{gid: "nope", name: "x"}}
	h.run(h.m.loadTasks())
	s := h.screen()
	if strings.Contains(s, "担当者・タグを持たない") || !strings.Contains(s, "タグで絞っています") {
		t.Fatalf("Asana project:\n%s", s)
	}
}

// One tag chosen with the match on all: the title says any (they are the same then).
func TestNarrowAttackOneTagTitleNotAll(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.showTagPicker([]readmodel.TagCount{{GID: "g1", Name: "買い物"}, {GID: "g2", Name: "手続き系"}})
	pickAt(t, h, narrowMatch)
	pickAt(t, h, "g1")
	if got := h.m.picker.title; got != "タグで絞り込む (1 つ・いずれか)" {
		t.Fatalf("title %q", got)
	}
	pickAt(t, h, "g2")
	if got := h.m.picker.title; got != "タグで絞り込む (2 つ・すべて)" {
		t.Fatalf("title %q", got)
	}
}

// A person the users list twice is in the chooser once.
func TestNarrowAttackAssigneeTwiceOnce(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	narrowOpenProject(h)
	h.m.showAssigneeFilterPicker(assigneeFilterMsg{me: "me", users: []readmodel.UserRef{{GID: "u2", Name: "P"}, {GID: "u2", Name: "P"}}})
	n := 0
	for _, it := range h.m.picker.items {
		if it.value == "u2" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("u2 shown %d times", n)
	}
}
