package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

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
		},
		Tags: []asana.Ref{{GID: "g1", Name: "買い物"}}},
		// in no project: its fields cannot be changed with the others'
		{GID: "t6", Name: "粗大ごみの予約", Assignee: ref("me", "Me")},
	}); err != nil {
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

// opsOf are the tasks of the outbox entries of kind, sorted.
func (h *harness) opsOf(kind outbox.Kind) []string {
	var out []string
	for _, op := range h.ops() {
		if op.Kind == kind {
			out = append(out, op.TaskGID)
		}
	}
	slices.Sort(out)
	return out
}

// editFields opens space $ (フィールドを編集) and picks the item label.
func (h *harness) editFields(label string) {
	h.t.Helper()
	h.menu("$")
	if h.m.picker == nil || h.m.picker.kind != pickEditFields {
		h.t.Fatalf("space $ should open the field list, status %q", h.m.status)
	}
	h.pickLabel(label)
}

// The field list: the task's own fields and the project's writable custom fields, under
// headings the cursor does not stop on; each with the marked tasks' value.
func TestEditFieldsList(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.menu("$")
	p := h.m.picker
	if p == nil || p.kind != pickEditFields || p.title != "2 件のフィールドを編集" {
		t.Fatalf("picker = %+v", p)
	}
	var got []string
	for _, it := range p.items {
		s := strings.TrimSpace(it.label)
		if it.header {
			s = "# " + s
		}
		if it.hint != "" {
			s += " | " + it.hint
		}
		got = append(got, s)
	}
	want := []string{"# タスクの項目", "担当者 | すべてMe", "期日 | ばらばら", "開始日 | すべてなし", "セクション | ばらばら",
		"完了 / 未完了 | すべて未完了", "タグ", "# カスタムフィールド（新居プロジェクト）",
		"作業ステータス | 単一選択  ばらばら", "ラベル | 複数選択  ばらばら", "見積 | 数値  すべてなし"}
	if !slices.Equal(got, want) {
		t.Fatalf("items =\n%q\nwant\n%q", got, want)
	}
	if !p.items[p.cursor].choosable() || p.items[p.cursor].value != editSection {
		t.Fatalf("by sections the cursor starts on セクション: %+v", p.items[p.cursor])
	}
	h.key("g")
	if p.cursor != 1 {
		t.Fatalf("g should skip the heading: %d", p.cursor)
	}
	h.key("k")
	if p.cursor != 1 {
		t.Fatalf("k at the top stays on the first item: %d", p.cursor)
	}
	h.key("G", "k", "k", "k")
	if strings.TrimSpace(p.items[p.cursor].label) != "タグ" {
		t.Fatalf("k should skip the heading: %+v", p.items[p.cursor])
	}
}

// space $ on marked tasks: an option of a single-choice field; it asks first, leaves out
// the tasks that already have it (and says how many), queues one entry per task, and the
// marks stay.
func TestBulkChangeEnumField(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2", "t3")
	h.editFields("作業ステータス")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"● 未着手", "● 進行中", "（未設定にする）"}) {
		t.Fatalf("values = %q (no disabled option)", got)
	}
	h.pickLabel("進行中")
	if f := h.footer(); !strings.Contains(f, "2 件の「作業ステータス」を「進行中」にします（1 件はすでに「進行中」） (y/n)") {
		t.Fatalf("should ask, leaving out t2: %q", f)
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
	if !strings.Contains(h.footer(), "2 件の「作業ステータス」を「進行中」にしました") {
		t.Fatalf("result %q", h.footer())
	}
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3") {
		t.Fatalf("the marks stay after the change: %v", h.m.list.marked)
	}
	// all have it now: nothing is asked
	h.editFields("作業ステータス")
	if it := h.m.picker.items[h.m.picker.cursor]; it.hint != "現在" || !strings.Contains(it.label, "進行中") {
		t.Fatalf("the shared value is chosen at first: %+v", it)
	}
	h.key("enter")
	if h.m.bulkAsk != nil || !strings.Contains(h.m.status, "すべてすでに「作業ステータス」が「進行中」です") {
		t.Fatalf("ask %v, status %q", h.m.bulkAsk, h.m.status)
	}
}

// Clearing leaves out the tasks with no value.
func TestBulkClearEnumField(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t4")
	h.editFields("作業ステータス")
	h.pickLabel("（未設定にする）")
	if f := h.footer(); !strings.Contains(f, "1 件の「作業ステータス」を未設定にします（1 件はすでに未設定） (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if v := h.fieldValue("t1", "cf"); v != nil {
		t.Fatalf("t1 = %v, want cleared", v)
	}
}

// A multi-choice field is set to the options chosen (the others are removed), and the
// confirmation says so.
func TestBulkReplaceMultiEnumField(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.editFields("ラベル")
	if h.m.picker == nil || h.m.picker.kind != pickBulkFieldMulti || !strings.Contains(h.m.picker.note, "置き換え") {
		t.Fatalf("picker = %+v", h.m.picker)
	}
	h.pickLabel("→ 選んだ値に置き換える") // nothing chosen (the values differ)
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
	// the shared value is ticked at first; the same again is nothing to do
	h.editFields("ラベル")
	if got := h.pickerLabels(); !slices.Equal(got[:3], []string{"[ ] A", "[✓] B", "[ ] C"}) {
		t.Fatalf("shared value = %q", got)
	}
	h.pickLabel("→ 選んだ値に置き換える")
	if h.m.bulkAsk != nil {
		t.Fatalf("all have it already: %+v", h.m.bulkAsk)
	}
}

// Other types are typed as in the detail view, then confirmed.
func TestBulkNumberField(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.editFields("見積")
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
	h.editFields("見積")
	h.typeText("abc")
	h.key("enter")
	if h.m.bulkAsk != nil || len(h.fieldOps()) != 2 {
		t.Fatalf("a wrong value must not be asked: %+v", h.m.bulkAsk)
	}
}

// The start date has its own chooser and prompt: a typed date sets start_on only (the due
// date is not touched), and a task without a due date is counted with its reason.
func TestBulkStartDate(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2", "t4")              // t4 has no due date
	h.key(" ", "d", "G", "k", "enter", "esc") // a due date prompt for them, left: its words must not stay
	h.editFields("開始日")
	if h.m.picker == nil || h.m.picker.kind != pickBulkStart {
		t.Fatalf("picker = %+v", h.m.picker)
	}
	h.pickLabel("日付を入力")
	if h.m.prompt.mode != promptBulkStart || h.m.prompt.input.Prompt != "3 件の開始日: " || !strings.Contains(h.m.prompt.input.Placeholder, "開始日なし") {
		t.Fatalf("prompt = %v %q %q", h.m.prompt.mode, h.m.prompt.input.Prompt, h.m.prompt.input.Placeholder)
	}
	h.typeText("2026-11-05")
	h.key("enter")
	if f := h.footer(); !strings.Contains(f, "3 件の開始日を") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	for gid, due := range map[string]string{"t1": "2026-11-20", "t2": "2026-11-10"} {
		d, _ := storeOf(h.m).GetTask(context.Background(), gid)
		if d.StartOn != "2026-11-05" || d.DueOn != due {
			t.Errorf("%s: start %q due %q", gid, d.StartOn, d.DueOn)
		}
	}
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t4"); d.StartOn != "" || d.DueOn != "" {
		t.Errorf("t4: start %q due %q", d.StartOn, d.DueOn)
	}
	if f := h.footer(); !strings.Contains(f, "2 件の開始日を") || !strings.Contains(f, "1 件は変更できませんでした") || !strings.Contains(f, "期日") {
		t.Fatalf("result = %q", f)
	}
}

// 完了 / 未完了 from the list: the open ones are completed.
func TestBulkDoneFromFieldList(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.editFields("完了 / 未完了")
	h.pickLabel("完了にする")
	if f := h.footer(); !strings.Contains(f, "2 件を完了にします (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if !h.completed("t1") || !h.completed("t2") || h.completed("t3") {
		t.Fatal("t1 and t2 should be completed")
	}
}

// Tags: whether a task has the tag is read by gid; only the tasks it changes are asked
// and written, and the choice for no task is not offered.
func TestBulkTags(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil) // t1 has 買い物
	h.markRows("t1", "t2")
	h.editFields("タグ")
	if h.m.picker == nil || h.m.picker.kind != pickBulkTag {
		t.Fatalf("picker = %+v, status %q", h.m.picker, h.m.status)
	}
	if it := h.m.picker.items[0]; it.label != "買い物" || it.hint != "1 件に付いている" {
		t.Fatalf("tag = %+v", it)
	}
	h.pickLabel("買い物")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"付ける（1 件に）", "外す（1 件から）"}) {
		t.Fatalf("actions = %q", got)
	}
	h.pickLabel("付ける")
	if f := h.footer(); !strings.Contains(f, "1 件に「買い物」を付けます（1 件はすでに付いている） (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if got := h.opsOf(outbox.KindAddTag); !slices.Equal(got, []string{"t2"}) {
		t.Fatalf("add_tag = %v", got)
	}
	// both have it now: only 外す is offered
	h.editFields("タグ")
	h.pickLabel("買い物")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"外す（2 件から）"}) {
		t.Fatalf("actions = %q", got)
	}
}

// The result counts as in conflict only the tasks whose entry this change joined: a task
// with a conflict of another entry is not counted (Issue #102).
func TestBulkResultCountsOnlyJoinedConflicts(t *testing.T) {
	t.Parallel()
	st, ctx := bulkFieldStore(t), context.Background()
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ローカル"}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	if err := st.MarkOpConflict(ctx, ops[0].ID, map[string]any{"name": "サーバー"}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t3")
	// a custom field is its own entry: t1's conflict of its name is not this change's
	h.editFields("作業ステータス")
	h.pickLabel("進行中")
	h.key("y")
	if f := h.footer(); !strings.Contains(f, "2 件の「作業ステータス」を「進行中」にしました") || strings.Contains(f, "競合中") {
		t.Fatalf("result = %q", f)
	}
	// completing joins t1's update_task entry, which is in conflict
	h.editFields("完了 / 未完了")
	h.pickLabel("完了にする")
	h.key("y")
	if f := h.footer(); !strings.Contains(f, "（1 件は競合中のため、解決するまで送られません）") {
		t.Fatalf("result = %q", f)
	}
}

// A reload (a sync, say) while the field list or the tag list of the marked tasks is open
// shows their values as they are now, the cursor staying where it was (Issue #102).
func TestEditFieldsValuesAfterReload(t *testing.T) {
	t.Parallel()
	st, ctx := bulkFieldStore(t), context.Background()
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t2")
	h.menu("$")
	hint := func(label string) string {
		for _, it := range h.m.picker.items {
			if strings.TrimSpace(it.label) == label {
				return it.hint
			}
		}
		t.Fatalf("no %q in %q", label, h.pickerLabels())
		return ""
	}
	if got := hint("期日"); got != "ばらばら" {
		t.Fatalf("期日 = %q", got)
	}
	h.key("G") // on the last field
	cursor := h.m.picker.items[h.m.picker.cursor].value
	if err := st.UpdateTaskLocal(ctx, "t2", map[string]any{"due_on": "2026-11-20"}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetCustomFieldLocal(ctx, "t2", "cf", "a", testNow); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if h.m.picker == nil || h.m.picker.kind != pickEditFields {
		t.Fatalf("the list should stay open: %+v", h.m.picker)
	}
	if got := hint("期日"); !strings.HasPrefix(got, "すべて") {
		t.Fatalf("期日 after the reload = %q, want すべて…", got)
	}
	if got := hint("作業ステータス"); got != "単一選択  すべて未着手" {
		t.Fatalf("作業ステータス after the reload = %q", got)
	}
	if got := h.m.picker.items[h.m.picker.cursor].value; got != cursor {
		t.Fatalf("cursor on %q, want %q", got, cursor)
	}
	h.key("esc")

	// the tag list: t1 has 買い物
	h.editFields("タグ")
	if got := hint("買い物"); got != "1 件に付いている" {
		t.Fatalf("買い物 = %q", got)
	}
	if _, err := st.AddTagLocal(ctx, "t2", "g1", "買い物", testNow); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if h.m.picker == nil || h.m.picker.kind != pickBulkTag {
		t.Fatalf("the tag list should stay open: %+v", h.m.picker)
	}
	if got := hint("買い物"); got != "2 件に付いている" {
		t.Fatalf("買い物 after the reload = %q", got)
	}
	// and the choice of what to do with it
	if err := st.RemoveTagLocal(ctx, "t1", "g1", testNow); err != nil {
		t.Fatal(err)
	}
	h.pickLabel("買い物")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"外す（2 件から）"}) {
		t.Fatalf("actions = %q", got)
	}
	h.run(h.m.loadTasks())
	if got := h.pickerLabels(); !slices.Equal(got, []string{"付ける（1 件に）", "外す（1 件から）"}) {
		t.Fatalf("actions after the reload = %q", got)
	}
}

// Marked tasks of several projects (My Tasks): the sections and custom fields cannot be
// chosen, and the list says why instead of hiding them.
func TestEditFieldsNotOneProject(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), onStore(bulkFieldStore(t), Deps{Now: func() time.Time { return testNow }}))
	h := &harness{t: t, m: m} // My Tasks
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.markRows("t1", "t6")
	h.menu("$")
	var disabled []string
	for _, it := range h.m.picker.items {
		if it.disabled {
			disabled = append(disabled, it.label+"|"+it.hint)
		}
	}
	if len(disabled) != 2 || !strings.HasPrefix(disabled[0], "セクション|対象が 1 つのプロジェクトにそろっていない") ||
		!strings.HasPrefix(disabled[1], "対象が 1 つのプロジェクトにそろっていない") {
		t.Fatalf("disabled = %q", disabled)
	}
	i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return strings.TrimSpace(it.label) == "セクション" })
	h.m.picker.cursor = i
	h.key("enter")
	if h.m.picker == nil || h.m.picker.kind != pickEditFields {
		t.Fatal("a disabled item must not be chosen")
	}
}

// With no marks, $ changes the selected task as its detail view does: no confirmation.
func TestEditFieldsOfSelectedTask(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.m.selectInList("t4")
	h.editFields("作業ステータス")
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
	// a multi-choice field: the detail view's toggles, written at once
	h.m.selectInList("t4")
	h.editFields("ラベル")
	if h.m.picker == nil || h.m.picker.kind != pickFieldMulti {
		t.Fatalf("the detail view's multi chooser: %+v", h.m.picker)
	}
}

// While grouped by a field, m (and its menu entry) changes the field's value: the board's
// columns that H / L move to; with marks, after the confirmation.
func TestMoveWhileGroupedByField(t *testing.T) {
	t.Parallel()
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
	h.m.selectInList("t4")
	h.key("m")
	h.pickLabel("未着手")
	if f := h.footer(); !strings.Contains(f, "2 件の「作業ステータス」を「未着手」にします (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	if h.fieldValue("t1", "cf") != "a" || h.fieldValue("t4", "cf") != "a" {
		t.Fatalf("t1 %v t4 %v", h.fieldValue("t1", "cf"), h.fieldValue("t4", "cf"))
	}
	if h.selected() != "t4" {
		t.Fatalf("the cursor follows its task to its group: %q", h.selected())
	}
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t4"); d.Memberships[0].SectionGID != "s2" {
		t.Fatalf("the section must not change: %+v", d.Memberships)
	}
	// the field list starts on what the list is grouped by
	h.menu("$")
	if it := h.m.picker.items[h.m.picker.cursor]; strings.TrimSpace(it.label) != "作業ステータス" || !strings.Contains(it.hint, "グループ分けの基準") {
		t.Fatalf("cursor on %+v", it)
	}
}

// While grouped by assignee, m changes the assignee; by sections, it moves as before.
func TestMoveWhileGroupedByAssigneeOrSection(t *testing.T) {
	t.Parallel()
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

// J / K (shift+↓ / shift+↑) mark the selected task and the one moved to; a marked task
// stays marked.
func TestMarkRange(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil) // 家具: t1; 手続き: t2 t3 t4
	h.m.selectInList("t1")
	h.key("J", "J")
	if !reflectKeys(h.m.list.marked, "t1", "t2", "t3") || h.selected() != "t3" {
		t.Fatalf("marked %v, at %q", h.m.list.marked, h.selected())
	}
	h.key("K", "K") // back up: nothing is unmarked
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
	if f := h.footer(); !strings.Contains(f, "V/J/K") || !strings.Contains(f, "space $ 編集") {
		t.Fatalf("footer = %q", f)
	}
}

// ctrl+v (space &) marks every shown task of the selected task's group, or unmarks them all.
func TestMarkGroup(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.m.selectInList("t3")
	ctrlV := tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
	h.send(ctrlV)
	if !reflectKeys(h.m.list.marked, "t2", "t3", "t4") {
		t.Fatalf("手続き: %v", h.m.list.marked)
	}
	h.m.selectInList("t1")
	h.menu("&")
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
	t.Parallel()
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

func TestReasonKind(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"タスク 123 はこのプロジェクトに入っていません":               "タスクはこのプロジェクトに入っていません",
		"開始日 (2026-11-20) が期日 (2026-11-10) より後です": "開始日が期日より後です",
		"開始日を付けるには期日も必要です":                        "開始日を付けるには期日も必要です",
	} {
		if got := reasonKind(in); got != want {
			t.Errorf("reasonKind(%q) = %q, want %q", in, got, want)
		}
	}
}
