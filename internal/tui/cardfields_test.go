package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// cardFieldStore is fixtureStore with, on 新居プロジェクト (p1), an important single select
// 優先度 (101), an important number 見積 (102) and a text メモ (103); t1 has 高, 3 and 急ぎ.
func cardFieldStore(t *testing.T) *store.Store {
	t.Helper()
	st, ctx := fixtureStore(t), context.Background()
	prio := asana.CustomField{GID: "101", Name: "優先度", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "1011", Name: "高"}}}
	est := asana.CustomField{GID: "102", Name: "見積", ResourceSubtype: store.CFNumber}
	memo := asana.CustomField{GID: "103", Name: "メモ", ResourceSubtype: store.CFText}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: prio, IsImportant: true}, {CustomField: est, IsImportant: true}, {CustomField: memo}}); err != nil {
		t.Fatal(err)
	}
	three, threeText, note := 3.0, "3", "急ぎ"
	ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Assignee: ref("me"),
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
		CustomFields: []asana.CustomField{
			{GID: "101", Name: "優先度", ResourceSubtype: store.CFEnum, EnumValue: &asana.EnumOption{GID: "1011", Name: "高"}},
			{GID: "102", Name: "見積", ResourceSubtype: store.CFNumber, NumberValue: &three, DisplayValue: &threeText},
			{GID: "103", Name: "メモ", ResourceSubtype: store.CFText, TextValue: &note, DisplayValue: &note},
		}}}); err != nil {
		t.Fatal(err)
	}
	return st
}

func cardFieldHarness(t *testing.T) (*harness, *store.Store) {
	t.Helper()
	st := cardFieldStore(t)
	h := projectHarness(t, st, nil)
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("board should be active")
	}
	h.m.board.lines = false
	return h, st
}

// taskByGID is the task gid of the list's rows.
func (h *harness) taskByGID(gid string) *taskRef {
	h.t.Helper()
	for _, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == gid {
			return &taskRef{h: h, gid: gid}
		}
	}
	h.t.Fatalf("no task %s in %v", gid, h.visibleGIDs())
	return nil
}

type taskRef struct {
	h   *harness
	gid string
}

// fields is the card's field line of the task now.
func (r *taskRef) fields() string {
	for _, row := range r.h.m.list.rows {
		if row.task != nil && row.task.GID == r.gid {
			return r.h.m.cardFieldText(row.task)
		}
	}
	r.h.t.Fatalf("task %s is gone", r.gid)
	return ""
}

func (h *harness) checkedCardFields() []string {
	var out []string
	for _, it := range h.m.picker.items {
		if it.checked {
			out = append(out, it.value)
		}
	}
	return out
}

// uncheckedCardFields are the chooser's items not shown, in its order.
func (h *harness) uncheckedCardFields() []string {
	var out []string
	for _, it := range h.m.picker.items {
		if !it.checked && it.value != "" && !strings.HasPrefix(it.value, "\x00") {
			out = append(out, it.value)
		}
	}
	return out
}

func (h *harness) cursorToCardField(id string) {
	h.t.Helper()
	i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.value == id })
	if i < 0 {
		h.t.Fatalf("no item %s in %v", id, h.pickerLabels())
	}
	h.m.picker.cursor = i
}

func storedCardFields(t *testing.T, st *store.Store, project string) string {
	t.Helper()
	v, err := st.CardFields(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// fieldItems are ids as shown items.
func fieldItems(ids ...string) []string {
	out := []string{}
	for _, id := range ids {
		out = append(out, cardItemField+id)
	}
	return out
}

// withWords are the three words, then ids as shown items.
func withWords(ids ...string) []string {
	return append(slices.Clone(cardItemWords), fieldItems(ids...)...)
}

// storedChoice is items as the store keeps them.
func storedChoice(items ...string) string { return formatCardFields(cardChoice{items: items}) }

// choiceFields are c's fields' ids (nil: not chosen).
func choiceFields(c cardChoice) []string {
	if c.items == nil {
		return nil
	}
	out := []string{}
	for _, it := range c.items {
		if id, ok := strings.CutPrefix(it, cardItemField); ok {
			out = append(out, id)
		}
	}
	return out
}

// shiftKey presses shift and the arrow (up or down).
func (h *harness) shiftKey(up bool) {
	code := tea.KeyDown
	if up {
		code = tea.KeyUp
	}
	h.send(tea.KeyPressMsg{Code: code, Mod: tea.ModShift})
}

// Not chosen: the three words and the important single select (not the important number),
// in that order. Choosing adds a field last; taking all off leaves none; the default comes
// back with "最初の表示に戻す", which forgets the choice.
func TestCardFieldsChooseAndReset(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	t1 := h.taskByGID("t1")
	if got := t1.fields(); got != "[高]" {
		t.Fatalf("not chosen: %q, want [高]", got)
	}
	h.key("v", "p")
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %v", h.m.status)
	}
	if got := h.checkedCardFields(); !slices.Equal(got, withWords("101")) {
		t.Fatalf("checked %v, want the cards' %v", got, withWords("101"))
	}
	if got := h.uncheckedCardFields(); !slices.Equal(got, fieldItems("102", "103")) {
		t.Fatalf("unchecked %v", got)
	}
	if !strings.Contains(h.m.picker.title, "最初の表示") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.cursorToCardField("field:103")
	h.key("enter")
	h.cursorToCardField("field:102")
	h.key("space")
	if h.m.picker == nil {
		t.Fatal("the chooser closed")
	}
	if got := t1.fields(); got != "[高] メモ:急ぎ 見積:3" {
		t.Fatalf("chosen: %q", got)
	}
	want := `{"columns":["assignee","due","tags","field:101","field:103","field:102"],"fields":["101","103","102"]}`
	if got := storedCardFields(t, st, "p1"); got != want {
		t.Fatalf("stored %s", got)
	}
	if !strings.Contains(h.m.picker.title, "選んだ項目 6") {
		t.Errorf("title %q", h.m.picker.title)
	}
	for _, it := range withWords("101", "103", "102") {
		h.cursorToCardField(it)
		h.key("enter")
	}
	if got := t1.fields(); got != "" {
		t.Fatalf("none chosen: %q", got)
	}
	if got := storedCardFields(t, st, "p1"); got != `{"columns":[],"fields":[]}` {
		t.Fatalf("stored %s", got)
	}
	if !strings.Contains(h.m.picker.title, "選んだ項目 0") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.m.board.lines = true
	if s := h.screen(); strings.Contains(s, "[高]") {
		t.Errorf("one-line card shows a field with none chosen:\n%s", s)
	}
	h.cursorToCardField(cardFieldsReset)
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != "" {
		t.Fatalf("reset left %q", got)
	}
	if got := t1.fields(); got != "[高]" {
		t.Fatalf("after reset: %q", got)
	}
	if slices.ContainsFunc(h.m.picker.items, func(it pickerItem) bool { return it.value == cardFieldsReset }) {
		t.Error("the reset item stays after reset")
	}
	// read again from the store
	h.key("esc")
	h.m.cardFields = cardChoice{items: []string{"due"}}
	h.run(h.m.loadTasks())
	if h.m.cardFields.items != nil {
		t.Errorf("read again: %v, want not chosen", h.m.cardFields)
	}
}

// A field no longer of the project is not shown, and is dropped from the next choice.
func TestCardFieldsGoneField(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["999","102"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if got := h.taskByGID("t1").fields(); got != "見積:3" {
		t.Fatalf("got %q", got)
	}
	h.key("v", "p")
	h.cursorToCardField("field:103")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != storedChoice(withWords("102", "103")...) {
		t.Fatalf("stored %s", got)
	}
}

// The stored form (design.md 3 章): columns in their order, [] for none, an older asagao's
// fields as the three words and the fields, what is unknown or of another form dropped.
func TestParseCardFields(t *testing.T) {
	t.Parallel()
	many := make([]string, 31)
	for i := range many {
		many[i] = fmt.Sprintf(`"%d"`, 100+i)
	}
	for _, c := range []struct {
		project, raw string
		want         []string
	}{
		{"p1", "", nil},
		{"p1", "{", nil},
		{"p1", `{"fields":null}`, nil},
		{"p1", `[]`, nil},
		{"p1", `{"fields":[]}`, withWords()},
		{"p1", `{"fields":["1","1","","a1","2"]}`, withWords("1", "2")},
		{"p1", `{"fields":["` + strings.Repeat("1", 101) + `","3"]}`, withWords("3")},
		{"gh:PVT_1", `{"fields":["F_S","F-1","F S","F\u001b[31m"]}`, withWords("F_S", "F-1")},
		{"p1", `{"fields":["1"],"x":"` + strings.Repeat("a", 8<<10) + `"}`, nil},
		// columns
		{"p1", `{"columns":["due","field:1","assignee"],"fields":["1"]}`, []string{"due", "field:1", "assignee"}},
		{"p1", `{"columns":[],"fields":["1"]}`, []string{}},
		{"p1", `{"columns":["due","due","x","field:a1","field:","Due",1,null,"field:2"]}`, []string{"due", "field:2"}},
		{"p1", `{"columns":["later"],"fields":["7"]}`, withWords("7")}, // all dropped: fields
		{"p1", `{"columns":["later"]}`, nil},
		{"p1", `{"columns":"x","fields":["7"]}`, withWords("7")}, // not an array: fields
		{"p1", `{"columns":null,"fields":["7"]}`, withWords("7")},
		{"gh:PVT_1", `{"columns":["field:F_S","tags"]}`, []string{"field:F_S", "tags"}},
		{"p1", `{"columns":["field:F_S","tags"]}`, []string{"tags"}},
	} {
		got := parseCardFields(c.project, c.raw)
		if (got.items == nil) != (c.want == nil) || !slices.Equal(got.items, c.want) {
			t.Errorf("parse(%s, %.60q) = %#v, want %#v", c.project, c.raw, got.items, c.want)
		}
	}
	got := choiceFields(parseCardFields("p1", `{"fields":[`+strings.Join(many, ",")+`]}`))
	if len(got) != 30 || got[29] != "129" {
		t.Errorf("31 ids: %d kept", len(got))
	}
	// columns: at most 30 fields, 33 items
	cols := []string{`"assignee"`, `"due"`, `"tags"`}
	for i := range 31 {
		cols = append(cols, fmt.Sprintf(`"field:%d"`, 100+i))
	}
	c := parseCardFields("p1", `{"columns":[`+strings.Join(cols, ",")+`]}`)
	if len(c.items) != 33 || countCardFields(c.items) != 30 || c.items[32] != "field:129" {
		t.Errorf("34 columns: %d kept %v", len(c.items), c.items)
	}
}

// formatCardFields writes the fields' ids too, in the items' order.
func TestFormatCardFields(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		items []string
		want  string
	}{
		{[]string{"due", "field:1201", "assignee", "field:3"}, `{"columns":["due","field:1201","assignee","field:3"],"fields":["1201","3"]}`},
		{[]string{}, `{"columns":[],"fields":[]}`},
		{nil, `{"columns":[],"fields":[]}`},
	} {
		if got := formatCardFields(cardChoice{items: c.items}); got != c.want {
			t.Errorf("format(%v) = %s", c.items, got)
		}
		if c.items != nil {
			if back := parseCardFields("p1", c.want); !slices.Equal(back.items, c.items) {
				t.Errorf("read back %v", back.items)
			}
		}
	}
}

// What is shown (design.md 2 章): the project's choice, else the default; a field the
// project no longer has is left out.
func TestShownItems(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	if got := h.m.shownItems(); !slices.Equal(got, withWords("101")) {
		t.Fatalf("default %v", got)
	}
	if err := st.SetCardFields(context.Background(), "p1", `{"columns":["field:999","field:103","due"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if got := h.m.shownItems(); !slices.Equal(got, []string{"field:103", "due"}) {
		t.Fatalf("chosen %v", got)
	}
	// another project's choice is not this one's
	h.m.cardFieldsProject = "p2"
	if got := h.m.shownItems(); !slices.Equal(got, withWords("101")) {
		t.Fatalf("with p2's choice %v", got)
	}
}

// A read of the tasks started before a change (or during its write) does not bring the
// older choice back; three quick changes write the third last.
func TestCardFieldsStaleReadAndQueuedWrites(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	m := h.m
	w1 := m.setCardFields("p1", cardChoice{items: fieldItems("102")})
	if w1 == nil {
		t.Fatal("no write")
	}
	third := cardChoice{items: fieldItems("101", "103")}
	if m.setCardFields("p1", cardChoice{items: fieldItems("103")}) != nil || m.setCardFields("p1", third) != nil {
		t.Fatal("a second write started while one runs")
	}
	readDuring := m.loadList() // started during the write: reads the store before it
	h.send(readDuring().(tasksLoadedMsg))
	if !slices.Equal(m.cardFields.items, third.items) {
		t.Fatalf("a read during the writes brought back %v", m.cardFields)
	}
	h.run(w1) // the first write ends; the queued (third) one is written next
	if got := storedCardFields(t, st, "p1"); got != storedChoice(third.items...) {
		t.Fatalf("stored %s, want the third choice", got)
	}
	if m.cardFieldsSaving != nil || m.cardFieldsQueued != nil {
		t.Fatal("writes left running")
	}
	// a read started during the write, arriving after it ended, is dropped
	m.cardFieldsSaving = &cardFieldsWrite{project: "p1", choice: third}
	late := m.loadList()
	h.send(cardFieldsSavedMsg{w: m.cardFieldsSaving})
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["102"]}`); err != nil {
		t.Fatal(err)
	}
	h.send(late().(tasksLoadedMsg))
	if !slices.Equal(m.cardFields.items, third.items) {
		t.Fatalf("a read from before the write ended brought back %v", m.cardFields)
	}
}

// A GitHub Project's fields can be chosen (none shown before; tags are "ラベル"); a choice
// is [値], another 名前:値, on the framed card and after the one-line card's name.
func TestCardFieldsGitHub(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarness(t, 160, 40)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	h.m.board.lines = false
	item := h.taskByGID("gh:PVTI_1")
	if got := item.fields(); got != "" {
		t.Fatalf("not chosen: %q", got)
	}
	h.key("v", "p")
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %s", h.m.status)
	}
	if got := h.checkedCardFields(); !slices.Equal(got, cardItemWords) {
		t.Fatalf("checked %v", got)
	}
	if got := h.uncheckedCardFields(); !slices.Equal(got, fieldItems("F_S", "F_I", "F_E")) {
		t.Fatalf("choices %v", got)
	}
	if labels := strings.Join(h.pickerLabels(), "\n"); !strings.Contains(labels, "ラベル") || strings.Contains(labels, "タグ") {
		t.Errorf("labels:\n%s", labels)
	}
	h.cursorToCardField("field:F_E")
	h.key("enter")
	h.cursorToCardField("field:F_S")
	h.key("enter")
	if got := item.fields(); got != "見積もり:3 [Todo]" {
		t.Fatalf("chosen: %q", got)
	}
	if got := storedCardFields(t, st, "gh:PVT_1"); got != storedChoice(withWords("F_E", "F_S")...) {
		t.Fatalf("stored %s", got)
	}
	h.key("q")
	if s := h.screen(); !strings.Contains(s, "見積もり:3 Todo") {
		t.Errorf("framed card lacks the field:\n%s", s)
	}
	h.m.board.lines = true
	if s := h.screen(); !strings.Contains(s, "設計を書く [Todo]") {
		t.Errorf("one-line card lacks the field:\n%s", s)
	}
	task := func() string {
		for _, r := range h.m.list.rows {
			if r.task != nil && r.task.GID == "gh:PVTI_1" {
				s, _ := h.m.cardLineName(r.task)
				return s
			}
		}
		return ""
	}
	if s := task(); !strings.Contains(s, "@me") {
		t.Errorf("one-line card lacks the assignee: %q", s)
	}
	// the assignee taken off: no @login on the one-line card
	h.run(h.m.setCardFields("gh:PVT_1", cardChoice{items: []string{"due", "tags"}}))
	if s := task(); strings.Contains(s, "@me") || !strings.Contains(s, "Projects") {
		t.Errorf("one-line card keeps the assignee: %q", s)
	}
}

// The fields read for another project (moved meanwhile) are not shown.
func TestCardFieldsOtherProjectDropped(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.m.showCardFields(cardFieldsMsg{project: "p2"})
	if h.m.picker != nil {
		t.Fatal("chooser of another project shown")
	}
}

// A project without fields has the three words to choose and says why there are no
// fields; the automatic width item is shown on the board when a width is chosen (not on
// the list), and choosing it goes back to automatic.
func TestCardFieldsLocalProjectAndWidth(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.m.board.colW = boardColumnWidths[1]
	h.m.showCardFields(cardFieldsMsg{project: "p1", state: app.CardFieldsNone})
	labels := strings.Join(h.pickerLabels(), "\n")
	for _, want := range []string{"選べるフィールドがありません", fmt.Sprintf("今: %d", boardColumnWidths[1]), "担当者", "期日", "タグ"} {
		if !strings.Contains(labels, want) {
			t.Fatalf("labels lack %q:\n%s", want, labels)
		}
	}
	h.m.mode = viewList
	h.m.refreshCardFields(h.m.picker)
	if labels := strings.Join(h.pickerLabels(), "\n"); strings.Contains(labels, "今: ") {
		t.Fatalf("the width item on the list:\n%s", labels)
	}
	h.m.mode = viewBoard
	h.m.refreshCardFields(h.m.picker)
	h.cursorToCardField(cardFieldsAutoWidth)
	h.key("enter")
	if !h.m.boardColumnAuto() {
		t.Error("width not automatic")
	}
}

// The list opens the chooser too; My Tasks does not (nor its menu).
func TestCardFieldsOnTheList(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.key("v", "v") // back to the list
	if h.m.boardActive() {
		t.Fatal("board still active")
	}
	h.key("v", "p")
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser on the list: %q", h.m.status)
	}
	h.key("esc", "esc")
	h.key("h", "g") // My Tasks
	if h.m.currentProject() != "" {
		t.Fatalf("at %q", h.m.currentProject())
	}
	h.key("l", "v", "p")
	if h.m.picker != nil && h.m.picker.kind == pickCardFields {
		t.Fatal("chooser on My Tasks")
	}
	for _, a := range h.m.available() {
		if a.id == "card_fields" {
			t.Fatal("card_fields in My Tasks' menu")
		}
	}
}

// Showing a field that is not shown puts it last; taking off one puts it back among the
// others in the fixed order; taking one off the default writes the rest in the default's
// order.
func TestCardFieldsToggleOrder(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	h.key("v", "p")
	h.cursorToCardField("due")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != storedChoice("assignee", "tags", "field:101") {
		t.Fatalf("stored %s", got)
	}
	if got := h.uncheckedCardFields(); !slices.Equal(got, []string{"due", "field:102", "field:103"}) {
		t.Fatalf("unchecked %v", got)
	}
	if p := h.m.picker; p.items[p.cursor].value != "due" {
		t.Fatalf("cursor on %q", p.items[p.cursor].value)
	}
	h.key("enter") // back: last
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"assignee", "tags", "field:101", "due"}) {
		t.Fatalf("checked %v", got)
	}
}

// J・K・shift+↑↓ move the shown item under the cursor, the cursor with it, not past the
// ends, not an item not shown, not while searched; each move is written, the last one
// stays.
func TestCardFieldsOrderKeys(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	h.key("v", "p")
	h.cursorToCardField("field:101")
	h.key("K")
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"assignee", "due", "field:101", "tags"}) {
		t.Fatalf("K: %v", got)
	}
	if p := h.m.picker; p.items[p.cursor].value != "field:101" {
		t.Fatalf("cursor on %q", p.items[p.cursor].value)
	}
	h.shiftKey(true)
	h.shiftKey(true)
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"field:101", "assignee", "due", "tags"}) {
		t.Fatalf("shift+up: %v", got)
	}
	h.key("K") // at the top: stays
	if got := h.checkedCardFields(); got[0] != "field:101" {
		t.Fatalf("past the top: %v", got)
	}
	h.cursorToCardField("assignee")
	h.key("J")
	h.shiftKey(false)
	if got := storedCardFields(t, st, "p1"); got != storedChoice("field:101", "due", "tags", "assignee") {
		t.Fatalf("stored %s", got)
	}
	h.key("J") // at the bottom
	if got := h.checkedCardFields(); got[3] != "assignee" {
		t.Fatalf("past the bottom: %v", got)
	}
	if got := h.m.shownItems(); !slices.Equal(got, []string{"field:101", "due", "tags", "assignee"}) {
		t.Fatalf("shown %v", got)
	}
	// an item not shown
	h.cursorToCardField("field:103")
	h.key("K")
	if !strings.Contains(h.m.status, "出している項目だけ") {
		t.Fatalf("status %q", h.m.status)
	}
	// searched
	h.key("/", "期", "enter")
	h.cursorToCardField("due")
	h.key("K")
	if !strings.Contains(h.m.status, "絞り込みを消して") {
		t.Fatalf("status %q", h.m.status)
	}
	if got := h.m.shownItems(); !slices.Equal(got, []string{"field:101", "due", "tags", "assignee"}) {
		t.Fatalf("moved while searched: %v", got)
	}
	// typing: J is a letter
	h.key("esc", "/", "J")
	if h.m.picker.search.query != "J" {
		t.Fatalf("query %q", h.m.picker.search.query)
	}
	if got := h.m.shownItems(); !slices.Equal(got, []string{"field:101", "due", "tags", "assignee"}) {
		t.Fatalf("moved while typing: %v", got)
	}
}

// A shown field the chooser does not list (its fields not fetched) is passed over: K moves
// past the next row seen.
func TestCardFieldsOrderKeysPastUnlisted(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	stored := cardChoice{items: []string{"due", "field:999", "tags"}}
	h.run(h.m.setCardFields("p1", stored))
	h.m.showCardFields(cardFieldsMsg{project: "p1", state: app.CardFieldsNotFetched, stored: stored, gen: h.m.cardFieldsGen})
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"due", "tags"}) {
		t.Fatalf("checked %v", got)
	}
	h.cursorToCardField("tags")
	h.key("K")
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"tags", "due"}) {
		t.Fatalf("K: %v", got)
	}
	if got := storedCardFields(t, st, "p1"); got != storedChoice("tags", "due", "field:999") {
		t.Fatalf("stored %s", got)
	}
	h.key("K") // at the top of what is seen
	if got := storedCardFields(t, st, "p1"); got != storedChoice("tags", "due", "field:999") {
		t.Fatalf("moved past the top: %s", got)
	}
}

// J・K do nothing in another chooser.
func TestCardFieldsOrderKeysOtherChooser(t *testing.T) {
	t.Parallel()
	h, st := cardFieldHarness(t)
	h.m.picker = &picker{kind: pickTags, items: []pickerItem{{label: "a", value: "a", checked: true}, {label: "b", value: "b", checked: true}}, cursor: 1}
	h.key("K")
	if h.m.picker == nil || h.m.picker.items[0].value != "a" || storedCardFields(t, st, "p1") != "" {
		t.Fatal("K acted in another chooser")
	}
}

// The board's cards follow what is shown: the assignee, the due date and the tags left
// out when not shown (on the one-line card the due date too), the fields in their order.
func TestCardFieldsBoardShows(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h := viewsHarness(t, st, viewsFile(t))
	h.key("v", "v")
	h.m.board.lines = false
	card := func() string {
		for _, r := range h.m.list.rows {
			if r.task != nil && r.task.GID == "501" {
				var lines []string
				for _, row := range h.m.cardRows(r.task, 40, 20) {
					lines = append(lines, row.text+"|"+row.due)
				}
				return strings.Join(lines, "\n")
			}
		}
		t.Fatal("no 501")
		return ""
	}
	if c := card(); !strings.Contains(c, "· Me") || !strings.Contains(c, "11/20") || !strings.Contains(c, "急ぎ") {
		t.Fatalf("default card:\n%s", c)
	}
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"due", "tags"}}))
	if c := card(); strings.Contains(c, "Me") || !strings.Contains(c, "11/20") {
		t.Fatalf("without the assignee:\n%s", c)
	}
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "due"}}))
	if c := card(); strings.Contains(c, "急ぎ") {
		t.Fatalf("without the tags:\n%s", c)
	}
	h.run(h.m.setCardFields("1001", cardChoice{items: []string{"assignee", "field:3001"}}))
	if c := card(); strings.Contains(c, "11/20") || !strings.Contains(c, "高") {
		t.Fatalf("without the due date:\n%s", c)
	}
	h.m.board.lines = true
	if s := h.screen(); strings.Contains(s, "11/20") || !strings.Contains(s, "ソファを買う") {
		t.Fatalf("one-line card with the due date:\n%s", s)
	}
}

// The fields of the card's field line are in the items' order.
func TestCardFieldsFieldOrder(t *testing.T) {
	t.Parallel()
	h, _ := cardFieldHarness(t)
	h.run(h.m.setCardFields("p1", cardChoice{items: fieldItems("103", "101", "102")}))
	if got := h.taskByGID("t1").fields(); got != "メモ:急ぎ [高] 見積:3" {
		t.Fatalf("got %q", got)
	}
}
