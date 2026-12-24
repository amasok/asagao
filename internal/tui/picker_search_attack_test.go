package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Attacks on the narrowing of a chooser by typing (Issue #261).

func numberedPicker(kind pickerKind, n int) *picker {
	p := &picker{kind: kind, title: "t"}
	for i := 0; i < n; i++ {
		p.items = append(p.items, pickerItem{label: fmt.Sprintf("item%02d", i), value: fmt.Sprintf("v%02d", i)})
	}
	return p
}

func mustSelectable(t *testing.T, p *picker, why string) {
	t.Helper()
	if !p.selectable(p.cursor) {
		t.Fatalf("%s: the cursor %d is on an item that is hidden or not choosable (query %q)", why, p.cursor, p.search.query)
	}
}

func typeRunes(h *harness, s string) {
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestPickerSearchAttackEmptyQuery(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.m.picker = numberedPicker(pickReset, 5)
	h.m.picker.cursor = 3
	h.key("/", "enter")
	p := h.m.picker
	if p == nil || p.search.typing || p.search.query != "" || p.cursor != 3 {
		t.Fatalf("/ enter with no words must change nothing: %+v", p)
	}
	if len(shownValues(p)) != 5 {
		t.Fatalf("all shown: %v", shownValues(p))
	}
	// / then backspace on nothing, still typing
	h.key("/")
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if h.m.picker == nil || !h.m.picker.search.typing || h.m.picker.search.query != "" {
		t.Fatalf("backspace on nothing: %+v", h.m.picker)
	}
	h.key("esc")
	if h.m.picker != nil {
		t.Fatal("esc with no words closes")
	}
}

func TestPickerSearchAttackNoMatchSelectsNothing(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	opened := false
	_ = opened
	h.m.picker = numberedPicker(pickDayTask, 4)
	h.key("/", "z", "z", "enter")
	for _, k := range []string{"enter", "enter"} {
		h.key(k)
		if h.m.picker == nil {
			t.Fatal("a hidden item was chosen (the chooser closed)")
		}
	}
	h.send(tea.KeyPressMsg{Code: ' ', Text: " "})
	h.send(tea.KeyPressMsg{Code: tea.KeySpace})
	if h.m.picker == nil {
		t.Fatal("space chose a hidden item")
	}
	for _, k := range []string{"j", "k", "g", "G"} {
		h.key(k)
		if h.m.picker == nil {
			t.Fatalf("%s closed", k)
		}
	}
	h.key("enter")
	if h.m.picker == nil {
		t.Fatal("enter after moving chose a hidden item")
	}
	if s := h.screen(); !strings.Contains(s, "一致するものがありません") || strings.Contains(s, "item0") {
		t.Fatalf("screen:\n%s", s)
	}
	// backspace to a match: the cursor lands on a shown one
	h.key("/")
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	mustSelectable(t, h.m.picker, "back to no words")
}

func TestPickerSearchAttackCursorAfterToggle(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l")
	h.run(h.m.openAssigneeFilterPicker())
	pickAt(t, h, "me")
	pickAt(t, h, "u2")
	h.key("/", "z")
	// everything chosen stays; nothing matches "z"
	p := h.m.picker
	mustSelectable(t, p, "no match, chosen ones stay")
	h.key("enter")
	// cursor on a chosen one: take it off, it goes (unchecked, no match)
	for i, it := range p.items {
		if it.value == "me" {
			p.cursor = i
		}
	}
	h.key("enter")
	p = h.m.picker
	if p == nil {
		t.Fatal("closed")
	}
	for _, v := range shownValues(p) {
		if v == "me" {
			t.Fatalf("an unchecked non-match stays: %v", shownValues(p))
		}
	}
	mustSelectable(t, p, "after the item went")
	if p.items[p.cursor].value == "me" {
		t.Fatal("cursor on the vanished item")
	}
	// the other one goes too: only the clear item stays
	for i, it := range p.items {
		if it.value == "u2" {
			p.cursor = i
		}
	}
	h.key("enter")
	p = h.m.picker
	mustSelectable(t, p, "everything went but the clear item")
	if p.items[p.cursor].value != narrowClear {
		t.Fatalf("cursor on %q", p.items[p.cursor].value)
	}
}

func TestPickerSearchAttackPagingAndEnds(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 14)
	p := numberedPicker(pickDayTask, 60)
	h.m.picker = p
	h.key("/", "7")
	h.key("enter")
	want := shownValues(p)
	if len(want) != 6 { // 07 17 27 37 47 57 (and items x7 only)
		t.Fatalf("shown %v", want)
	}
	h.key("G")
	if p.items[p.cursor].value != "v57" {
		t.Fatalf("G: %s", p.items[p.cursor].value)
	}
	h.key("g")
	if p.items[p.cursor].value != "v07" {
		t.Fatalf("g: %s", p.items[p.cursor].value)
	}
	for _, k := range []tea.KeyPressMsg{
		{Code: 'f', Mod: tea.ModCtrl}, {Code: 'f', Mod: tea.ModCtrl}, {Code: 'd', Mod: tea.ModCtrl},
		{Code: 'b', Mod: tea.ModCtrl}, {Code: 'u', Mod: tea.ModCtrl}, {Code: tea.KeyPgDown}, {Code: tea.KeyPgUp},
		{Code: tea.KeyEnd}, {Code: tea.KeyHome}, {Code: tea.KeyDown}, {Code: tea.KeyUp},
		{Code: 'n', Mod: tea.ModCtrl}, {Code: 'p', Mod: tea.ModCtrl},
	} {
		h.send(k)
		mustSelectable(t, p, k.String())
	}
	// j walks exactly the shown items, in order, and stops at the end
	h.key("g")
	var seen []string
	for i := 0; i < 20; i++ {
		v := p.items[p.cursor].value
		if len(seen) == 0 || seen[len(seen)-1] != v {
			seen = append(seen, v)
		}
		h.key("j")
	}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Fatalf("j walked %v, want %v", seen, want)
	}
	// paging keys while typing move through the shown ones too
	h.key("/")
	h.send(tea.KeyPressMsg{Code: tea.KeyHome})
	mustSelectable(t, p, "home while typing")
	if p.items[p.cursor].value != "v07" || !p.search.typing {
		t.Fatalf("home typing: %s %v", p.items[p.cursor].value, p.search.typing)
	}
	h.send(tea.KeyPressMsg{Code: tea.KeyEnd})
	if p.items[p.cursor].value != "v57" {
		t.Fatalf("end typing: %s", p.items[p.cursor].value)
	}
}

func TestPickerSearchAttackSelectAfterNarrowing(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 20)
	h.m.picker = numberedPicker(pickDayTask, 12)
	h.m.picker.cursor = 9
	h.key("/", "0", "3")
	if v := h.m.picker.items[h.m.picker.cursor].value; v != "v03" {
		t.Fatalf("cursor on %s", v)
	}
	h.key("enter") // ends typing, chooses nothing
	if h.m.picker == nil {
		t.Fatal("enter chose while typing")
	}
}

func TestPickerSearchAttackHeadersOnly(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 20)
	p := &picker{kind: pickDayTask, title: "t", items: []pickerItem{
		{label: "First", header: true},
		{label: "alpha", value: "a"},
		{label: "Second", header: true},
		{label: "beta", value: "b", disabled: true, hint: "why"},
		{label: "Third", header: true},
		{label: "gamma", value: "g", checked: true},
		{label: "Fourth", header: true},
	}}
	h.m.picker = p
	h.key("/", "a", "l", "p")
	if !p.shown(0) || p.shown(2) || !p.shown(4) { // (Third: gamma is chosen)
		t.Fatalf("headers: %v %v %v", p.shown(0), p.shown(2), p.shown(4))
	}
	// a chosen item keeps its heading even with no match
	h.key("x")
	if !p.shown(4) || !p.shown(5) || p.shown(1) || p.shown(0) {
		t.Fatalf("checked keeps heading: %v %v", p.shown(4), p.shown(5))
	}
	if p.shown(6) {
		t.Fatal("a heading with nothing under it")
	}
	mustSelectable(t, p, "chosen item")
	if p.items[p.cursor].value != "g" {
		t.Fatalf("cursor %d", p.cursor)
	}
	// disabled never takes the cursor
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.key("/", "e", "t", "a")
	if it := p.items[p.cursor]; it.disabled || it.header {
		t.Fatalf("cursor on %+v", it)
	}
	// a heading-only list (no item at all) must not panic or loop
	h.m.picker = &picker{kind: pickDayTask, title: "t", items: []pickerItem{{label: "H", header: true}}}
	h.key("/", "q", "enter", "j", "k", "g", "G", "enter", "esc", "esc")
	_ = h.screen()
	h.m.picker = &picker{kind: pickDayTask, title: "t"}
	h.key("/", "q", "enter", "j", "G", "enter")
	_ = h.screen()
}

func TestPickerSearchAttackMultibyteBackspaceAndLimit(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 20)
	h.m.picker = &picker{kind: pickDayTask, title: "t", items: []pickerItem{
		{label: "日本語の手続き", value: "1"}, {label: "😀 smile", value: "2"}, {label: "Éclair", value: "3"},
	}}
	h.key("/")
	typeRunes(h, "日本語")
	if got := shownValues(h.m.picker); len(got) != 1 || got[0] != "1" {
		t.Fatalf("shown %v", got)
	}
	for i := 0; i < 3; i++ {
		h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	if h.m.picker.search.query != "" {
		t.Fatalf("query %q", h.m.picker.search.query)
	}
	typeRunes(h, "😀")
	if got := shownValues(h.m.picker); len(got) != 1 || got[0] != "2" {
		t.Fatalf("emoji: %v", got)
	}
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if h.m.picker.search.query != "" {
		t.Fatalf("emoji backspace left %q", h.m.picker.search.query)
	}
	typeRunes(h, "é") // case-folded non-ASCII
	if got := shownValues(h.m.picker); len(got) != 1 || got[0] != "3" {
		t.Fatalf("é: %v", got)
	}
	// ctrl+h also deletes one rune
	h.send(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if h.m.picker.search.query != "" {
		t.Fatalf("ctrl+h: %q", h.m.picker.search.query)
	}
	// the limit never splits a rune
	typeRunes(h, strings.Repeat("手", 150))
	q := h.m.picker.search.query
	if n := len([]rune(q)); n != pickerQueryMax {
		t.Fatalf("limit %d", n)
	}
	h.send(tea.KeyPressMsg{Code: 'x', Text: strings.Repeat("手", 300)}) // a paste
	if n := len([]rune(h.m.picker.search.query)); n != pickerQueryMax {
		t.Fatalf("paste limit %d", n)
	}
	_ = h.screen()
}

func TestPickerSearchAttackControlsAndModifiers(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 20)
	h.m.picker = numberedPicker(pickDayTask, 5)
	h.key("/")
	for _, k := range []tea.KeyPressMsg{
		{Code: 'a', Text: "a", Mod: tea.ModAlt},
		{Code: 'a', Text: "a", Mod: tea.ModCtrl},
		{Code: 'a', Text: "a", Mod: tea.ModSuper},
		{Code: 'a', Text: "a", Mod: tea.ModMeta},
		{Code: 'a', Text: "a", Mod: tea.ModHyper},
		{Code: tea.KeyTab, Text: "\t"},
		{Code: tea.KeyEscape, Text: "\x1b"}, // (a bare ESC byte as text)
		{Code: 'x', Text: "\x1b[2J"},
		{Code: 'x', Text: "\x1b]0;evil\x07"},
		{Code: 'x', Text: "\x00\x07\x08\x7f\r\n"},
		{Code: 'x', Text: "\u0085\u009b"},
		{Code: 'x', Text: string([]byte{0xff, 0xfe})},
	} {
		h.send(k)
		if h.m.picker == nil {
			t.Fatalf("%v closed the chooser", k)
		}
		q := h.m.picker.search.query
		if k.Mod != 0 && strings.Contains(q, "a") {
			t.Fatalf("%v typed through a modifier: %q", k, q)
		}
		for _, r := range q {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0xfffd {
				t.Fatalf("%v: control left in %q", k, q)
			}
		}
	}
	// (the body of an escape sequence is typed as plain text once its ESC byte is dropped)
	h.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if q := h.m.picker.search.query; q != "" {
		t.Fatalf("ctrl+u: %q", q)
	}
	// shift keeps typing
	h.send(tea.KeyPressMsg{Code: 'a', ShiftedCode: 'A', Text: "A", Mod: tea.ModShift})
	if h.m.picker.search.query != "A" {
		t.Fatalf("shifted: %q", h.m.picker.search.query)
	}
	// the screen has no raw escape in the words line
	if s := h.m.render(); strings.Contains(s, "\x1b]0;") {
		t.Fatal("escape in the screen")
	}
}

func TestPickerSearchAttackEscTwoStages(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 120, 20)
	h.m.picker = numberedPicker(pickDayTask, 5)
	// typed, enter, then esc: clears; esc again closes
	h.key("/", "i", "t", "enter", "esc")
	if h.m.picker == nil || h.m.picker.search.query != "" || h.m.picker.search.typing {
		t.Fatalf("1st esc: %+v", h.m.picker)
	}
	h.key("esc")
	if h.m.picker != nil {
		t.Fatal("2nd esc must close")
	}
	// typing with words: 1st esc clears and stops typing, so j moves again
	h.m.picker = numberedPicker(pickDayTask, 5)
	h.key("/", "i", "esc")
	if h.m.picker == nil || h.m.picker.search.typing || h.m.picker.search.query != "" {
		t.Fatalf("esc while typing: %+v", h.m.picker)
	}
	h.key("j")
	if h.m.picker.cursor != 1 || h.m.picker.search.query != "" {
		t.Fatalf("j after esc: %+v", h.m.picker)
	}
	// q closes even with words
	h.key("/", "i", "enter", "q")
	if h.m.picker != nil {
		t.Fatal("q closes")
	}
	// q while typing is typed
	h.m.picker = numberedPicker(pickDayTask, 5)
	h.key("/", "q")
	if h.m.picker == nil || h.m.picker.search.query != "q" {
		t.Fatal("q typed")
	}
	// "/" typed again while typing is part of the words
	h.key("/")
	if h.m.picker.search.query != "q/" {
		t.Fatalf("slash: %q", h.m.picker.search.query)
	}
	// "/" again after enter continues the words
	h.key("enter", "/")
	if !h.m.picker.search.typing || h.m.picker.search.query != "q/" {
		t.Fatalf("resume: %+v", h.m.picker.search)
	}
}

func TestPickerSearchAttackLowScreenKeepsCursorVisible(t *testing.T) {
	t.Parallel()
	for _, hgt := range []int{10, 12, 16} {
		t.Run(fmt.Sprint(hgt), func(t *testing.T) {
			t.Parallel()
			h := newHarnessWithExtras(t, 100, hgt)
			p := numberedPicker(pickDayTask, 40)
			h.m.picker = p
			check := func(why string) {
				t.Helper()
				mustSelectable(t, p, why)
				if s := h.screen(); !strings.Contains(s, p.items[p.cursor].label) {
					t.Fatalf("%s: cursor %q not on the screen:\n%s", why, p.items[p.cursor].label, s)
				}
			}
			check("start")
			for i := 0; i < 39; i++ {
				h.key("j")
				check(fmt.Sprintf("j %d", i))
			}
			h.key("/", "1")
			h.key("enter")
			check("narrowed")
			for i := 0; i < 14; i++ {
				h.key("j")
				check(fmt.Sprintf("narrowed j %d", i))
			}
			h.key("G")
			check("G")
			h.key("g")
			check("g")
			for _, k := range []tea.KeyPressMsg{{Code: 'f', Mod: tea.ModCtrl}, {Code: 'f', Mod: tea.ModCtrl}, {Code: 'b', Mod: tea.ModCtrl}} {
				h.send(k)
				check(k.String())
			}
		})
	}
}

func TestPickerSearchAttackConfirmationWithBody(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 100, 14)
	p := &picker{kind: pickDayTask, title: "sure?", body: []string{"line one is long " + strings.Repeat("x", 120), "line two", "line three", "line four"},
		items: []pickerItem{{label: "はい", value: "yes"}, {label: "いいえ", value: "no"}}}
	h.m.picker = p
	h.key("/", "z", "enter", "enter")
	if h.m.picker == nil {
		t.Fatal("a hidden choice was confirmed")
	}
	_ = h.screen()
	h.key("esc", "esc")
	if h.m.picker != nil {
		t.Fatal("closes after two esc")
	}
}

func TestPickerSearchAttackTagEditorReload(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.key("h", "j", "j", "j", "j", "j", "l")
	task := h.m.actionTask()
	if task == nil {
		t.Fatal("no task selected")
	}
	h.run(h.m.openTagEditorFor(*task))
	if h.m.picker == nil || h.m.picker.kind != pickTags {
		t.Fatalf("no tag editor: %v", h.m.status)
	}
	p := h.m.picker
	h.key("/", "手")
	if got := shownValues(h.m.picker); len(got) == 0 {
		t.Fatalf("nothing shown for 手: %v", h.m.picker.items)
	}
	p = h.m.picker
	if p.items[p.cursor].value == "+" {
		t.Fatalf("cursor on the new tag row though it is hidden")
	}
	h.key("enter") // end typing
	cur := h.m.picker.items[h.m.picker.cursor]
	h.key("enter") // toggle a tag; the editor reloads through tagToggledMsg
	p = h.m.picker
	if p == nil || p.kind != pickTags {
		t.Fatalf("editor gone: %+v", p)
	}
	if p.search.query != "手" {
		t.Fatalf("the words lost on reload: %q (toggled %q)", p.search.query, cur.value)
	}
	mustSelectable(t, p, "after reload")
	// toggle again, the other way
	h.key("enter")
	p = h.m.picker
	if p == nil || p.search.query != "手" {
		t.Fatalf("second reload: %+v", p)
	}
	mustSelectable(t, p, "after 2nd reload")
	// words while a reload arrives mid-typing keeps typing on
	h.key("/", "x")
	p = h.m.picker
	h.run(h.m.openTagEditorFor(p.task))
	if h.m.picker == nil || h.m.picker.search.query != "手x" || !h.m.picker.search.typing {
		t.Fatalf("reload mid typing: %+v", h.m.picker.search)
	}
	mustSelectable(t, h.m.picker, "reload no match")
}

func TestPickerSearchAttackCardFieldsKeepWords(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.key("v", "p")
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %v", h.m.status)
	}
	var first pickerItem
	for _, it := range h.m.picker.items {
		if !it.header && it.value != "" && it.value != cardFieldsReset && it.value != cardFieldsAutoWidth {
			first = it
			break
		}
	}
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(first.label, "[ ] "), "[✓] "))
	if name == "" {
		t.Fatalf("no item: %v", h.pickerLabels())
	}
	q := string([]rune(name)[:1])
	h.key("/")
	typeRunes(h, q)
	h.key("enter")
	p := h.m.picker
	mustSelectable(t, p, "narrowed")
	h.key("enter") // toggles the field; the chooser is rebuilt
	p = h.m.picker
	if p == nil || p.search.query != q {
		t.Fatalf("the words lost: %+v", p)
	}
	mustSelectable(t, p, "after toggle")
	h.key("enter")
	p = h.m.picker
	if p == nil || p.search.query != q {
		t.Fatalf("the words lost (2nd): %+v", p)
	}
	mustSelectable(t, p, "after 2nd toggle")
}

func TestPickerSearchAttackTagFilterKeepsWordsAcrossToggle(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 160, 30)
	h.tagPicker()
	h.key("/", "手")
	h.key("enter")
	p := h.m.picker
	mustSelectable(t, p, "narrowed")
	pickedTag := p.items[p.cursor].value
	h.key("enter") // toggle
	p = h.m.picker
	if p == nil || p.search.query != "手" {
		t.Fatalf("lost: %+v", p)
	}
	mustSelectable(t, p, "after toggle")
	_ = pickedTag
	// the match-mode row and the clear row always stay
	vals := shownValues(p)
	hasClear, hasMatch := false, false
	for _, v := range vals {
		hasClear = hasClear || v == narrowClear
		hasMatch = hasMatch || v == narrowMatch
	}
	if !hasClear || !hasMatch {
		t.Fatalf("keep rows hidden: %v", vals)
	}
}

func TestPickerSearchAttackWordsLineRendered(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 60, 20)
	h.m.picker = numberedPicker(pickDayTask, 3)
	h.key("/")
	typeRunes(h, strings.Repeat("あ", 80))
	s := h.m.render()
	for _, line := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(line); w > 60 {
			t.Fatalf("a line is %d wide on a 60 wide screen: %q", w, line)
		}
	}
}
