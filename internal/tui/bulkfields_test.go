package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// bulkFieldStore is groupingStore (作業ステータス: t1 未着手, t2 進行中, t3 完了 (disabled),
// t4 nothing; 承認 read-only) with a multi_enum ラベル (A, B, C; t1 has A) and a number 見積
// on 新居プロジェクト.
func bulkFieldStore(t *testing.T) *store.Store {
	t.Helper()
	st, ctx := groupingStore(t), context.Background()
	off := false
	status := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{
		{GID: "a", Name: "未着手", Color: "red"}, {GID: "b", Name: "進行中", Color: "blue"},
		{GID: "c", Name: "完了", Color: "green", Enabled: &off}, {GID: "d", Name: "保留", Enabled: &off},
	}}
	approval := asana.CustomField{GID: "ro", Name: "承認", ResourceSubtype: store.CFEnum, IsValueReadOnly: true,
		EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
	labels := asana.CustomField{GID: "lb", Name: "ラベル", ResourceSubtype: store.CFMultiEnum, EnumOptions: []asana.EnumOption{
		{GID: "la", Name: "A"}, {GID: "lb2", Name: "B"}, {GID: "lc", Name: "C"}}}
	estimate := asana.CustomField{GID: "est", Name: "見積", ResourceSubtype: store.CFNumber}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: status}, {CustomField: approval},
		{CustomField: labels}, {CustomField: estimate}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Notes: "リビング用", DueOn: "2026-11-20", Assignee: ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}},
		CustomFields: []asana.CustomField{
			{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum, EnumValue: &asana.EnumOption{GID: "a"}},
			{GID: "lb", Name: "ラベル", ResourceSubtype: store.CFMultiEnum, MultiEnumValues: []asana.EnumOption{{GID: "la"}}},
		}}}); err != nil {
		t.Fatal(err)
	}
	return st
}

func (h *harness) pickerLabels() []string {
	var out []string
	for _, it := range h.m.picker.items {
		out = append(out, it.label)
	}
	return out
}

// fieldOps are the set_custom_field entries of the outbox, as "task field".
func (h *harness) fieldOps() []string {
	var out []string
	for _, op := range h.ops() {
		if op.Kind == outbox.KindSetCustomField {
			p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
			out = append(out, op.TaskGID+" "+p.Field)
		}
	}
	slices.Sort(out)
	return out
}

// space $ on marked tasks: the writable fields of the project, then an option; it asks
// first, leaves out the tasks that already have it, and queues one entry per task.
func TestBulkChangeEnumField(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2", "t3")
	h.menu("$")
	if h.m.picker == nil || h.m.picker.kind != pickChangeField {
		t.Fatalf("$ should choose a field, status %q", h.m.status)
	}
	if got := h.pickerLabels(); !slices.Equal(got, []string{"作業ステータス", "ラベル", "見積"}) {
		t.Fatalf("fields = %q (a read-only one must not be offered)", got)
	}
	h.pickLabel("作業ステータス")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"未着手", "進行中", "（未設定にする）"}) {
		t.Fatalf("values = %q", got)
	}
	h.pickLabel("進行中")
	if f := h.footer(); !strings.Contains(f, "2 件の「作業ステータス」を「進行中」にします (y/n)") {
		t.Fatalf("should ask, leaving out t2 (already 進行中): %q", f)
	}
	if ops := h.fieldOps(); len(ops) != 0 {
		t.Fatalf("nothing before y: %v", ops)
	}
	h.key("y")
	if ops := h.fieldOps(); !slices.Equal(ops, []string{"t1 cf", "t3 cf"}) {
		t.Fatalf("ops = %v", ops)
	}
	for _, gid := range []string{"t1", "t2", "t3"} {
		if v := h.fieldValue(gid, "cf"); v != "b" {
			t.Errorf("%s = %v, want b", gid, v)
		}
	}
	if v := h.fieldValue("t4", "cf"); v != nil {
		t.Errorf("an unmarked task changed: %v", v)
	}
	if !strings.Contains(h.footer(), "2 件を「作業ステータス」を「進行中」にしました") || len(h.m.list.marked) != 0 {
		t.Fatalf("result %q, marks %v", h.footer(), h.m.list.marked)
	}
}

// Clearing leaves out the tasks with no value; when all have the value, nothing is asked.
func TestBulkClearEnumFieldAndNothingToDo(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t4")
	h.menu("$")
	h.pickLabel("作業ステータス")
	h.pickLabel("（未設定にする）")
	if f := h.footer(); !strings.Contains(f, "1 件の「作業ステータス」を未設定にします (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if v := h.fieldValue("t1", "cf"); v != nil {
		t.Fatalf("t1 = %v, want cleared", v)
	}
	h.markRows("t1", "t4")
	h.menu("$")
	h.pickLabel("作業ステータス")
	h.pickLabel("（未設定にする）")
	if h.m.bulkAsk != nil || !strings.Contains(h.m.status, "すべてすでに「作業ステータス」が未設定です") {
		t.Fatalf("nothing to do: ask %v, status %q", h.m.bulkAsk, h.m.status)
	}
}

// A multi-choice field is set to the options chosen (the others are removed), and the
// confirmation says so.
func TestBulkReplaceMultiEnumField(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.menu("$")
	h.pickLabel("ラベル")
	if h.m.picker == nil || h.m.picker.kind != pickBulkFieldMulti || !strings.Contains(h.m.picker.title, "置き換える") {
		t.Fatalf("picker = %+v", h.m.picker)
	}
	h.pickLabel("→ 選んだ値に置き換える") // nothing chosen yet
	if h.m.picker == nil || h.m.bulkAsk != nil || !strings.Contains(h.m.status, "選択肢を選んでから") {
		t.Fatalf("an empty choice must not be applied: status %q", h.m.status)
	}
	h.pickLabel("B")
	h.pickLabel("C")
	h.pickLabel("C") // toggled off again
	if got := h.pickerLabels(); !slices.Equal(got[:3], []string{"[ ] A", "[✓] B", "[ ] C"}) {
		t.Fatalf("toggles = %q", got)
	}
	h.pickLabel("→ 選んだ値に置き換える")
	if f := h.footer(); !strings.Contains(f, "2 件の「ラベル」を「B」に置き換えます（ほかの値は外れます） (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	for _, gid := range []string{"t1", "t2"} {
		if v, ok := h.fieldValue(gid, "lb").([]string); !ok || !slices.Equal(v, []string{"lb2"}) {
			t.Errorf("%s = %v, want [lb2] (A removed from t1)", gid, h.fieldValue(gid, "lb"))
		}
	}
	if ops := h.fieldOps(); !slices.Equal(ops, []string{"t1 lb", "t2 lb"}) {
		t.Fatalf("ops = %v", ops)
	}
	// the same again: nothing to do
	h.markRows("t1", "t2")
	h.menu("$")
	h.pickLabel("ラベル")
	h.pickLabel("B")
	h.pickLabel("→ 選んだ値に置き換える")
	if h.m.bulkAsk != nil {
		t.Fatalf("all have it already: %+v", h.m.bulkAsk)
	}
}

// Other types are typed as in the detail view, then confirmed.
func TestBulkNumberField(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.menu("$")
	h.pickLabel("見積")
	if h.m.prompt.mode != promptBulkField {
		t.Fatalf("a number is typed: mode %v", h.m.prompt.mode)
	}
	h.typeText("3")
	h.key("enter")
	if f := h.footer(); !strings.Contains(f, "2 件の「見積」を「3」にします (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	for _, gid := range []string{"t1", "t2"} {
		if v := h.fieldValue(gid, "est"); v != 3.0 {
			t.Errorf("%s = %v, want 3", gid, v)
		}
	}
	// a wrong number: an error, nothing asked or written
	h.markRows("t1")
	h.menu("$")
	h.pickLabel("見積")
	h.typeText("abc")
	h.key("enter")
	if h.m.bulkAsk != nil || len(h.fieldOps()) != 2 {
		t.Fatalf("a wrong value must not be asked: %+v", h.m.bulkAsk)
	}
}

// With no marks, $ changes the selected task as its detail view does: no confirmation.
func TestChangeFieldOfSelectedTask(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.m.selectInList("t4")
	h.menu("$")
	if h.m.picker == nil || h.m.picker.kind != pickChangeField || h.m.picker.bulk != nil {
		t.Fatalf("picker = %+v", h.m.picker)
	}
	h.pickLabel("作業ステータス")
	if h.m.picker == nil || h.m.picker.kind != pickField {
		t.Fatalf("the detail view's chooser: %+v", h.m.picker)
	}
	h.pickLabel("未着手")
	if h.m.bulkAsk != nil {
		t.Fatal("one task is not confirmed")
	}
	if v := h.fieldValue("t4", "cf"); v != "a" {
		t.Fatalf("t4 = %v", v)
	}
}

// While grouped by a field, m (and its menu entry) changes the field's value: the board's
// columns that H / L move to; with marks, after the confirmation.
func TestMoveWhileGroupedByField(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.chooseGroup("作業ステータス")
	if a, ok := mustAvailable(h.m, "m"); !ok || a.label != "「作業ステータス」の値を変更（グループ分け中）" {
		t.Fatalf("menu entry = %+v", a)
	}
	h.m.selectInList("t1")
	h.key("m")
	if h.m.picker == nil || h.m.picker.kind != pickGroupValue {
		t.Fatalf("m should choose a value: %+v, status %q", h.m.picker, h.m.status)
	}
	if got := h.pickerLabels(); !slices.Equal(got, []string{"未着手", "進行中", "未設定"}) {
		t.Fatalf("values = %q (no disabled option)", got)
	}
	if h.m.picker.items[0].hint != "現在" || h.m.picker.cursor != 0 {
		t.Fatalf("current = %+v", h.m.picker.items[0])
	}
	h.pickLabel("進行中")
	if v := h.fieldValue("t1", "cf"); v != "b" || h.m.bulkAsk != nil {
		t.Fatalf("t1 = %v (one task: at once)", v)
	}
	if h.selected() != "t1" {
		t.Fatalf("the cursor follows the task: %q", h.selected())
	}

	h.markRows("t1", "t4")
	h.key("m")
	h.pickLabel("未着手")
	if f := h.footer(); !strings.Contains(f, "2 件の「作業ステータス」を「未着手」にします (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if h.fieldValue("t1", "cf") != "a" || h.fieldValue("t4", "cf") != "a" {
		t.Fatalf("t1 %v t4 %v", h.fieldValue("t1", "cf"), h.fieldValue("t4", "cf"))
	}
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t4"); d.Memberships[0].SectionGID != "s2" {
		t.Fatalf("the section must not change: %+v", d.Memberships)
	}
}

// While grouped by assignee, m changes the assignee; by sections, it moves as before.
func TestMoveWhileGroupedByAssigneeOrSection(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	if a, _ := mustAvailable(h.m, "m"); a.label != "セクションを移動" {
		t.Fatalf("label = %q", a.label)
	}
	h.key("m")
	if h.m.picker == nil || h.m.picker.kind != pickSection {
		t.Fatalf("by sections m moves: %+v", h.m.picker)
	}
	h.key("esc")
	h.chooseGroup("担当者")
	if a, _ := mustAvailable(h.m, "m"); a.label != "担当者を変更（グループ分け中）" {
		t.Fatalf("label = %q", a.label)
	}
	h.key("m")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee {
		t.Fatalf("by assignee m assigns: %+v", h.m.picker)
	}
}

func shiftKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: tea.ModShift} }

// J / K (shift+↓ / shift+↑) mark the selected task and move on; a marked task stays marked.
func TestMarkRange(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil) // 家具: t1; 手続き: t2 t3 t4
	h.m.selectInList("t1")
	h.key("J", "J")
	if !reflectKeys(h.m.list.marked, "t1", "t2") || h.selected() != "t3" {
		t.Fatalf("marked %v, at %q", h.m.list.marked, h.selected())
	}
	h.key("K") // marks t3, back to t2
	h.key("K") // t2 stays marked
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3") || h.selected() != "t1" {
		t.Fatalf("marked %v, at %q", h.m.list.marked, h.selected())
	}
	h.key("esc")
	h.m.selectInList("t2")
	h.send(shiftKey(tea.KeyDown))
	h.send(shiftKey(tea.KeyDown))
	h.send(shiftKey(tea.KeyUp))
	if !reflectKeys(h.m.list.marked, "t2", "t3", "t4") || h.selected() != "t3" {
		t.Fatalf("shift: marked %v, at %q", h.m.list.marked, h.selected())
	}
	if f := h.footer(); !strings.Contains(f, "V/J/K") {
		t.Fatalf("footer = %q", f)
	}
}

// ctrl+v marks every shown task of the selected task's group, or unmarks them all.
func TestMarkGroup(t *testing.T) {
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.m.selectInList("t3")
	ctrlV := tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
	h.send(ctrlV)
	if !reflectKeys(h.m.list.marked, "t2", "t3", "t4") {
		t.Fatalf("手続き: %v", h.m.list.marked)
	}
	h.m.selectInList("t1")
	h.send(ctrlV)
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3", "t4") {
		t.Fatalf("家具 too: %v", h.m.list.marked)
	}
	h.m.selectInList("t4")
	h.send(ctrlV) // all of 手続き marked: unmark them
	if !reflectKeys(h.m.list.marked, "t1") {
		t.Fatalf("手続き unmarked: %v", h.m.list.marked)
	}
	// V on a collapsed header: no task is shown in it
	h.m.selectInList("t1")
	h.key("-")
	if h.m.list.cursor < 0 || !groupHeader(h.m.list.rows[h.m.list.cursor]) {
		t.Fatalf("cursor should be on the collapsed header")
	}
	h.key("V")
	if !strings.Contains(h.m.status, "見えているタスクがありません") {
		t.Fatalf("status = %q", h.m.status)
	}
}

func TestGroupRows(t *testing.T) {
	task := func() row { return row{task: &store.TaskSummary{}} }
	rows := []row{{note: true, header: "説明"}, task(), {header: "A"}, task(), task(), {header: "B"}, {header: "C"}, task()}
	for _, c := range []struct{ i, start, end int }{
		{1, 0, 2}, {0, 0, 2}, {2, 3, 5}, {4, 3, 5}, {5, 6, 6}, {6, 7, 8}, {7, 7, 8}, {-1, 0, 0}, {8, 0, 0},
	} {
		if s, e := groupRows(rows, c.i); s != c.start || e != c.end {
			t.Errorf("groupRows(%d) = %d, %d; want %d, %d", c.i, s, e, c.start, c.end)
		}
	}
}
