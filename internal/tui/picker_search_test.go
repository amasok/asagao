package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #261: / and typing narrow the items of every chooser.

func shownValues(p *picker) []string {
	var out []string
	for i, it := range p.items {
		if p.shown(i) && !it.header {
			out = append(out, it.value)
		}
	}
	return out
}

func TestPickerSearchAssigneeKeepsChosenAndClear(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l")
	h.run(h.m.openAssigneeFilterPicker())
	pickAt(t, h, "me") // chosen: stays whatever is typed
	h.key("/", "P", "A", "R")
	p := h.m.picker
	if p == nil || !p.search.typing || p.search.query != "PAR" {
		t.Fatalf("typing: %+v", p)
	}
	if got := shownValues(p); !reflect.DeepEqual(got, []string{narrowClear, "me", "u2"}) {
		t.Fatalf("shown: %v", got)
	}
	if p.items[p.cursor].value != "u2" {
		t.Fatalf("the cursor goes to the match: %q", p.items[p.cursor].value)
	}
	s := h.screen()
	if !strings.Contains(s, "/ PAR") || !strings.Contains(s, "Partner") {
		t.Fatalf("the words shown:\n%s", s)
	}
	h.key("j") // typed, not a move
	if h.m.picker.search.query != "PARj" {
		t.Fatalf("j while typing: %q", h.m.picker.search.query)
	}
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.key("enter") // the typing ends; enter again toggles
	if h.m.picker == nil || h.m.picker.search.typing || h.m.picker.search.query != "PAR" {
		t.Fatalf("enter ends the typing: %+v", h.m.picker)
	}
	h.key("k")
	if v := h.m.picker.items[h.m.picker.cursor].value; v != "me" {
		t.Fatalf("k moves among those shown: %q", v)
	}
	h.key("j", "enter")
	if !hasGID(h.m.list.assigneeFilters, "u2") || h.m.picker.search.query != "PAR" {
		t.Fatalf("toggled, the words kept: %v %q", h.m.list.assigneeFilters, h.m.picker.search.query)
	}
	h.key("esc")
	if h.m.picker == nil || h.m.picker.search.query != "" {
		t.Fatal("esc clears the words first")
	}
	h.key("esc")
	if h.m.picker != nil {
		t.Fatal("then closes")
	}
}

func TestPickerSearchNoMatch(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.tagPicker()
	h.key("/", "z", "z", "z")
	if s := h.screen(); !strings.Contains(s, "一致するものがありません") {
		t.Fatalf("no match:\n%s", s)
	}
	before := len(h.m.list.tagFilters)
	h.key("enter", "enter") // on 絞り込みを外す (kept): it clears, choosing no hidden tag
	if len(h.m.list.tagFilters) != before {
		t.Fatalf("a hidden tag chosen: %v", h.m.list.tagFilters)
	}
}

func TestPickerSearchEscWhileTypingEmptyCloses(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.tagPicker()
	h.key("/", "esc")
	if h.m.picker != nil {
		t.Fatal("esc with no words closes")
	}
	h.tagPicker()
	h.key("/", "x", "esc")
	if h.m.picker == nil || h.m.picker.search.query != "" || h.m.picker.search.typing {
		t.Fatalf("esc with words clears them: %+v", h.m.picker)
	}
}

func TestPickerSearchMultibyteAndControls(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.tagPicker()
	h.key("/")
	h.send(tea.KeyPressMsg{Code: '手', Text: "手続\x1b[31m"})
	p := h.m.picker
	if q := p.search.query; !strings.HasPrefix(q, "手続") || strings.ContainsAny(q, "\x1b\x00\n") {
		t.Fatalf("controls dropped: %q", q)
	}
	h.send(tea.KeyPressMsg{Code: tea.KeyEnter, Text: "\r"}) // (enter ends the typing, typing nothing)
	h.key("/")
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	h.send(tea.KeyPressMsg{Code: '手', Text: "手続"})
	if got := shownValues(p); !reflect.DeepEqual(got, []string{narrowClear, narrowMatch, "g2"}) {
		t.Fatalf("shown: %v", got)
	}
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if p.search.query != "手" {
		t.Fatalf("one rune back: %q", p.search.query)
	}
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if p.search.query != "" {
		t.Fatalf("ctrl+u clears: %q", p.search.query)
	}
}

func TestPickerSearchHeadersAndPlainPicker(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.m.picker = &picker{kind: pickReset, title: "t", items: []pickerItem{
		{label: "A", header: true}, {label: "apple", value: "1"}, {label: "Banana", value: "2"},
		{label: "B", header: true}, {label: "cherry", value: "3"},
	}, cursor: 1}
	h.key("/", "b")
	p := h.m.picker
	if !p.shown(0) || p.shown(3) || p.items[p.cursor].value != "2" {
		t.Fatalf("headers follow their items: %v %v cursor %d", p.shown(0), p.shown(3), p.cursor)
	}
	if s := h.screen(); strings.Contains(s, "cherry") || strings.Contains(s, "apple") {
		t.Fatalf("hidden items drawn:\n%s", s)
	}
}

func TestPickerSearchKeptOnReload(t *testing.T) {
	old := &picker{kind: pickFollowers, search: pickerSearch{query: "car"}}
	p := &picker{kind: pickFollowers, items: []pickerItem{{label: "[ ] Bob", value: "b"}, {label: "[ ] Carol", value: "c"}}}
	p.carrySearch(old)
	if p.search.query != "car" || p.items[p.cursor].value != "c" {
		t.Fatalf("carried: %+v", p)
	}
	if (pickerItem{label: "[ ] Bob"}).matches("[") {
		t.Fatal("the check box is not matched")
	}
}

func TestPickerSearchNewTagStays(t *testing.T) {
	h := newHarnessWithExtras(t, 160, 30)
	h.m.showTagEditor(taskTagsMsg{task: readmodel.TaskSummary{GID: "t1", Name: "x"},
		all: []readmodel.TagCount{{GID: "g1", Name: "a"}}, has: map[string]bool{}})
	p := h.m.picker
	p.setQuery("zzz")
	last := len(p.items) - 1
	if p.items[last].value != "+" || !p.shown(last) || p.cursor != last {
		t.Fatalf("新しいタグ stays under any words: %+v", p)
	}
}
