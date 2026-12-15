package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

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
	h.key("v")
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

// Not chosen: the important single select only, and the chooser checks just what the cards
// show (not the important number). Choosing shows the number and the text as 名前:値; none
// leaves no field line; going back to the important fields forgets the choice.
func TestCardFieldsChooseAndReset(t *testing.T) {
	h, st := cardFieldHarness(t)
	t1 := h.taskByGID("t1")
	if got := t1.fields(); got != "[高]" {
		t.Fatalf("not chosen: %q, want [高]", got)
	}
	h.key(`"`)
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %v", h.m.status)
	}
	if got := h.checkedCardFields(); !slices.Equal(got, []string{"101"}) {
		t.Fatalf("checked %v, want the cards' [101]", got)
	}
	if !strings.Contains(h.m.picker.title, "重要なフィールド") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.cursorToCardField("102")
	h.key("enter")
	h.cursorToCardField("103")
	h.key("space")
	if h.m.picker == nil {
		t.Fatal("the chooser closed")
	}
	if got := t1.fields(); got != "[高] 見積:3 メモ:急ぎ" {
		t.Fatalf("chosen: %q", got)
	}
	if got := storedCardFields(t, st, "p1"); got != `{"fields":["101","102","103"]}` {
		t.Fatalf("stored %s", got)
	}
	if !strings.Contains(h.m.picker.title, "選んだフィールド 3") {
		t.Errorf("title %q", h.m.picker.title)
	}
	for _, id := range []string{"101", "102", "103"} {
		h.cursorToCardField(id)
		h.key("enter")
	}
	if got := t1.fields(); got != "" {
		t.Fatalf("none chosen: %q", got)
	}
	if got := storedCardFields(t, st, "p1"); got != `{"fields":[]}` {
		t.Fatalf("stored %s", got)
	}
	// the one-line card follows the choice; the list's row does not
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
	h.m.cardFields = []string{"x"}
	h.run(h.m.loadTasks())
	if h.m.cardFields != nil {
		t.Errorf("read again: %v, want not chosen", h.m.cardFields)
	}
}

// A field no longer of the project is not shown, and is dropped from the next choice.
func TestCardFieldsGoneField(t *testing.T) {
	h, st := cardFieldHarness(t)
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["999","102"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if got := h.taskByGID("t1").fields(); got != "見積:3" {
		t.Fatalf("got %q", got)
	}
	h.key(`"`)
	h.cursorToCardField("103")
	h.key("enter")
	if got := storedCardFields(t, st, "p1"); got != `{"fields":["102","103"]}` {
		t.Fatalf("stored %s", got)
	}
}

func TestParseCardFields(t *testing.T) {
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
		{"p1", `{"fields":[]}`, []string{}},
		{"p1", `{"fields":["1","1","","a1","2"]}`, []string{"1", "2"}},
		{"p1", `{"fields":["` + strings.Repeat("1", 101) + `","3"]}`, []string{"3"}},
		{"gh:PVT_1", `{"fields":["F_S","F-1","F S","F\u001b[31m"]}`, []string{"F_S", "F-1"}},
		{"p1", `{"fields":["1"],"x":"` + strings.Repeat("a", 8<<10) + `"}`, nil},
	} {
		got := parseCardFields(c.project, c.raw)
		if (got == nil) != (c.want == nil) || !slices.Equal(got, c.want) {
			t.Errorf("parse(%s, %.40q) = %#v, want %#v", c.project, c.raw, got, c.want)
		}
	}
	got := parseCardFields("p1", `{"fields":[`+strings.Join(many, ",")+`]}`)
	if len(got) != 30 || got[29] != "129" {
		t.Errorf("31 ids: %d kept", len(got))
	}
}

// A read of the tasks started before a change (or during its write) does not bring the
// older choice back; three quick changes write the third last.
func TestCardFieldsStaleReadAndQueuedWrites(t *testing.T) {
	h, st := cardFieldHarness(t)
	m := h.m
	w1 := m.setCardFields("p1", []string{"102"})
	if w1 == nil {
		t.Fatal("no write")
	}
	if m.setCardFields("p1", []string{"103"}) != nil || m.setCardFields("p1", []string{"101", "103"}) != nil {
		t.Fatal("a second write started while one runs")
	}
	readDuring := m.loadList() // started during the write: reads the store before it
	h.send(readDuring().(tasksLoadedMsg))
	if !slices.Equal(m.cardFields, []string{"101", "103"}) {
		t.Fatalf("a read during the writes brought back %v", m.cardFields)
	}
	h.run(w1) // the first write ends; the queued (third) one is written next
	if got := storedCardFields(t, st, "p1"); got != `{"fields":["101","103"]}` {
		t.Fatalf("stored %s, want the third choice", got)
	}
	if m.cardFieldsSaving != nil || m.cardFieldsQueued != nil {
		t.Fatal("writes left running")
	}
	// a read started during the write, arriving after it ended, is dropped
	m.cardFieldsSaving = &cardFieldsWrite{project: "p1", fields: []string{"101", "103"}}
	late := m.loadList()
	h.send(cardFieldsSavedMsg{w: m.cardFieldsSaving})
	if err := st.SetCardFields(context.Background(), "p1", `{"fields":["102"]}`); err != nil {
		t.Fatal(err)
	}
	h.send(late().(tasksLoadedMsg))
	if !slices.Equal(m.cardFields, []string{"101", "103"}) {
		t.Fatalf("a read from before the write ended brought back %v", m.cardFields)
	}
}

// A GitHub Project's fields can be chosen (none shown before); a choice is [値], another
// 名前:値, on the framed card and after the one-line card's name.
func TestCardFieldsGitHub(t *testing.T) {
	h, st, _ := newGitHubHarness(t, 160, 40)
	h.openGitHubProject("amasok/1")
	h.key("v")
	h.m.board.lines = false
	item := h.taskByGID("gh:PVTI_1")
	if got := item.fields(); got != "" {
		t.Fatalf("not chosen: %q", got)
	}
	h.key(`"`)
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %s", h.m.status)
	}
	var ids []string
	for _, it := range h.m.picker.items {
		ids = append(ids, it.value)
	}
	if !slices.Equal(ids, []string{"F_S", "F_I", "F_E"}) {
		t.Fatalf("choices %v", ids)
	}
	h.cursorToCardField("F_E")
	h.key("enter")
	h.cursorToCardField("F_S")
	h.key("enter")
	if got := item.fields(); got != "[Todo] 見積もり:3" {
		t.Fatalf("chosen: %q", got)
	}
	if got := storedCardFields(t, st, "gh:PVT_1"); got != `{"fields":["F_S","F_E"]}` {
		t.Fatalf("stored %s", got)
	}
	h.m.picker = nil
	if s := h.screen(); !strings.Contains(s, "見積もり:3") {
		t.Errorf("framed card lacks the field:\n%s", s)
	}
	h.m.board.lines = true
	if s := h.screen(); !strings.Contains(s, "設計を書く [Todo]") {
		t.Errorf("one-line card lacks the field:\n%s", s)
	}
}

// The fields read for another project (moved meanwhile) are not shown.
func TestCardFieldsOtherProjectDropped(t *testing.T) {
	h, _ := cardFieldHarness(t)
	h.m.showCardFields(cardFieldsMsg{project: "p2"})
	if h.m.picker != nil {
		t.Fatal("chooser of another project shown")
	}
}

// A local project has no fields to choose; the automatic width item is shown when a width
// is chosen, and choosing it goes back to automatic.
func TestCardFieldsLocalProjectAndWidth(t *testing.T) {
	h, _ := cardFieldHarness(t)
	h.m.board.colW = boardColumnWidths[1]
	h.m.showCardFields(cardFieldsMsg{project: "p1", state: app.CardFieldsNone})
	labels := strings.Join(h.pickerLabels(), "\n")
	if !strings.Contains(labels, "選べるフィールドがありません") || !strings.Contains(labels, fmt.Sprintf("今: %d", boardColumnWidths[1])) {
		t.Fatalf("labels:\n%s", labels)
	}
	h.cursorToCardField(cardFieldsAutoWidth)
	h.key("enter")
	if !h.m.boardColumnAuto() {
		t.Error("width not automatic")
	}
}
