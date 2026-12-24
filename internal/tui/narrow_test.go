package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #240 (design 6 章): the TUI narrows by several tags, field values and assignees.

func listGIDs(h *harness) []string {
	var gids []string
	for _, r := range h.m.list.rows {
		if r.task != nil {
			gids = append(gids, r.task.GID)
		}
	}
	return gids
}

// pickAt chooses the item of the open chooser whose value is v.
func pickAt(t *testing.T, h *harness, v string) {
	t.Helper()
	if h.m.picker == nil {
		t.Fatalf("no chooser open (choosing %q)", v)
	}
	for i, it := range h.m.picker.items {
		if it.value == v {
			h.m.picker.cursor = i
			h.key("enter")
			return
		}
	}
	t.Fatalf("no item %q in %+v", v, h.m.picker.items)
}

func TestNarrowTagsToggleOpenAndMatch(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l") // the project: everyone's tasks
	h.tagPicker()
	pickAt(t, h, "g1") // #買い物: t1
	if h.m.picker == nil {
		t.Fatal("the chooser should stay open")
	}
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("one tag: %v", got)
	}
	pickAt(t, h, "g2") // and #手続き系: t4 (any of them)
	if got := listGIDs(h); len(got) != 2 {
		t.Fatalf("two tags, any: %v", got)
	}
	s := h.screen()
	if !strings.Contains(s, "タグで絞り込む (2 つ・いずれか)") || !strings.Contains(s, "[✓] #買い物") || !strings.Contains(s, "[✓] #手続き系") {
		t.Fatalf("chooser:\n%s", s)
	}
	if !strings.Contains(s, "#買い物 | #手続き系") {
		t.Fatalf("header badge:\n%s", s)
	}
	pickAt(t, h, narrowMatch) // all of them: no task has both
	if !h.m.list.tagsAll || len(listGIDs(h)) != 0 {
		t.Fatalf("all: %v %v", h.m.list.tagsAll, listGIDs(h))
	}
	if s := h.screen(); !strings.Contains(s, "#買い物 & #手続き系") || !strings.Contains(s, "(2 つ・すべて)") {
		t.Fatalf("all, header and title:\n%s", s)
	}
	pickAt(t, h, "g1") // off again: one tag left, all or any the same
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("g1 off: %v", got)
	}
	pickAt(t, h, narrowClear)
	if len(h.m.list.tagFilters) != 0 || h.m.list.tagsAll || len(listGIDs(h)) != 4 {
		t.Fatalf("clear: %v %v %v", h.m.list.tagFilters, h.m.list.tagsAll, listGIDs(h))
	}
	if h.m.picker == nil || h.m.picker.title != "タグで絞り込む" {
		t.Fatalf("the chooser stays, its plain title: %+v", h.m.picker)
	}
	h.key("esc")
	if h.m.picker != nil {
		t.Fatal("esc closes it")
	}
}

func TestNarrowTagPickerChosenFirst(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = []namedGID{{gid: "g2", name: "手続き系"}}
	h.tagPicker()
	var tags []string
	for _, it := range h.m.picker.items {
		if !strings.HasPrefix(it.value, "\x00") {
			tags = append(tags, it.value)
		}
	}
	if !reflect.DeepEqual(tags, []string{"g2", "g1"}) || h.m.picker.items[h.m.picker.cursor].value != "g2" {
		t.Fatalf("the chosen tag first: %v (cursor %d)", tags, h.m.picker.cursor)
	}
}

func TestNarrowAssigneesInProject(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l")
	h.run(h.m.openAssigneeFilterPicker())
	if h.m.picker == nil || h.m.picker.kind != pickAssigneeFilter {
		t.Fatalf("assignee chooser: %q", h.m.status)
	}
	if it := h.m.picker.items[1]; it.value != "me" || !strings.Contains(it.label, "自分") {
		t.Fatalf("自分 first: %+v", h.m.picker.items)
	}
	pickAt(t, h, "u2")
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("Partner's: %v", got)
	}
	pickAt(t, h, "me") // either of them
	if got := listGIDs(h); len(got) != 4 {
		t.Fatalf("Partner's or mine: %v", got)
	}
	if s := h.screen(); !strings.Contains(s, "担当者で絞り込む (2 人)") || !strings.Contains(s, "@") {
		t.Fatalf("title and header:\n%s", s)
	}
	pickAt(t, h, narrowClear)
	if len(h.m.list.assigneeFilters) != 0 {
		t.Fatal("clear")
	}
}

func TestNarrowAssigneesNotOnMyTasks(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.run(h.m.openAssigneeFilterPicker())
	if h.m.picker != nil || h.m.status != tAssigneeFilterMine.In(i18n.Ja) {
		t.Fatalf("no chooser on My Tasks: %q", h.m.status)
	}
	h.m.search.query = "契約" // searching on My Tasks: still not
	h.run(h.m.openAssigneeFilterPicker())
	if h.m.picker != nil {
		t.Fatal("no chooser while searching on My Tasks")
	}
	h.m.search.query = ""
	// chosen in a project, then back on My Tasks: kept, not used, not shown
	h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}}
	h.run(h.m.loadTasks())
	if got := listGIDs(h); len(got) == 0 || strings.Contains(h.screen(), "@Partner") {
		t.Fatalf("My Tasks ignores the assignees: %v\n%s", got, h.screen())
	}
	h.key("h", "j", "j", "j", "j", "j", "l")
	if got := listGIDs(h); !reflect.DeepEqual(got, []string{"t4"}) || !strings.Contains(h.screen(), "@Partner") {
		t.Fatalf("they apply again in the project: %v", got)
	}
}

func TestNarrowSavedSearchReplacedByKind(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	ctx, st := context.Background(), h.m.deps.App
	x := readmodel.SavedSearch{Name: "s", Tag: "買い物", Assignee: "any"}
	rows := func(n narrowing) []string {
		t.Helper()
		rs, err := savedRows(ctx, i18n.Ja, st, x, "", filterOpen, n, testNow)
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
	if got := rows(narrowing{}); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Fatalf("the search alone: %v", got)
	}
	if got := rows(narrowing{tags: []namedGID{{gid: "g2"}}}); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("the list's tag replaces the search's: %v", got)
	}
	if got := rows(narrowing{assignees: []namedGID{{gid: "u2"}}}); len(got) != 0 {
		t.Fatalf("the assignee is ANDed with the search's tag (kept): %v", got)
	}
	x.Tag, x.Assignee = "", "me"
	if got := rows(narrowing{assignees: []namedGID{{gid: "u2"}}}); !reflect.DeepEqual(got, []string{"t4"}) {
		t.Fatalf("the list's assignee replaces the search's: %v", got)
	}
}

func TestNarrowDeletedTagLeavesFilter(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}, {gid: "g2", name: "手続き系"}}
	h.m.choosing.tag = readmodel.TagCount{GID: "g1", Name: "別の名前"}
	if _, ok := h.m.handleSectionTagPicker(&picker{kind: pickDeleteTag}, pickerItem{value: "g1"}); !ok {
		t.Fatal("not handled")
	}
	if !reflect.DeepEqual(h.m.list.tagFilters, []namedGID{{gid: "g2", name: "手続き系"}}) {
		t.Fatalf("the deleted tag (by gid) should leave: %v", h.m.list.tagFilters)
	}
}

func TestNarrowFieldMatches(t *testing.T) {
	got := fieldMatches([]fieldFilter{{field: "f1", value: "高"}, {field: "f2", value: "進行中"}, {field: "f1", value: "中"}})
	want := []readmodel.FieldMatch{{Field: "f1", Values: []string{"高", "中"}}, {Field: "f2", Values: []string{"進行中"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("one match per field: %+v", got)
	}
	got = fieldMatches([]fieldFilter{{field: "f1", value: "高"}, {field: "f1"}})
	if len(got) != 1 || got[0].Values != nil {
		t.Fatalf("has a value takes in the values: %+v", got)
	}
}

func TestNarrowFieldPickerToggles(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showFieldFilterPickerOf([]readmodel.FieldOption{
		{FieldGID: "f1", FieldName: "優先度", Option: "高", Tasks: 2},
		{FieldGID: "f1", FieldName: "優先度", Option: "中", Tasks: 1},
	}, "")
	p := h.m.picker
	if p == nil || p.kind != pickFieldFilter || p.items[0].value != narrowClear {
		t.Fatalf("chooser: %+v", p)
	}
	pickAt(t, h, "f1\x00優先度\x00高")
	pickAt(t, h, "f1\x00優先度\x00中")
	if h.m.picker == nil || len(h.m.list.fieldFilters) != 2 || !strings.Contains(h.m.picker.title, "(2 つ)") {
		t.Fatalf("two values, open: %+v", h.m.list.fieldFilters)
	}
	if b := h.m.narrowing().badges(160); !reflect.DeepEqual(b, []string{"優先度=高|中"}) {
		t.Fatalf("badge: %v", b)
	}
	pickAt(t, h, "f1\x00優先度\x00高")
	if !reflect.DeepEqual(h.m.list.fieldFilters, []fieldFilter{{field: "f1", fieldName: "優先度", value: "中"}}) {
		t.Fatalf("off: %+v", h.m.list.fieldFilters)
	}
	pickAt(t, h, narrowClear)
	if len(h.m.list.fieldFilters) != 0 {
		t.Fatal("clear")
	}
}

func TestNarrowBadges(t *testing.T) {
	n := narrowing{
		tags:      []namedGID{{name: "急ぎ"}, {name: "確認待ち"}, {name: "デザイン"}, {name: "バグ"}},
		fields:    []fieldFilter{{field: "f1", fieldName: "優先度", value: "高"}, {field: "f2", fieldName: "状態", value: "進行中"}},
		assignees: []namedGID{{name: "自分"}, {name: "田中"}},
	}
	got := n.badges(300)
	want := []string{"#急ぎ|#確認待ち|#デザイン|#バグ", "優先度=高", "状態=進行中", "@自分|@田中"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wide: %v", got)
	}
	if got := n.badges(36); got[0] != "#急ぎ|…(+3)" || got[3] != "@自分|@田中" {
		t.Fatalf("narrow: %v", got)
	}
	n.tagsAll = true
	if got := n.badges(300); got[0] != "#急ぎ&#確認待ち&#デザイン&#バグ" {
		t.Fatalf("all: %v", got)
	}
	if got := (narrowing{tags: []namedGID{{name: "a\x1b[31m"}}}).badges(300); strings.ContainsRune(got[0], 0x1b) {
		t.Fatalf("not termsafe: %q", got)
	}
}

func TestNarrowEmptyListSaysAssignee(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l")
	h.m.list.assigneeFilters = []namedGID{{gid: "nobody", name: "誰か"}}
	h.run(h.m.loadTasks())
	if s := h.screen(); !strings.Contains(s, "担当者で絞り込んでいます") {
		t.Fatalf("empty text:\n%s", s)
	}
}
