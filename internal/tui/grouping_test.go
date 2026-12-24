package tui

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/store"
)

// groupingStore is the fixture with two enum fields on 新居プロジェクト: 作業ステータス
// (未着手 red, 進行中 blue, 完了 disabled, 保留 disabled) and a read-only 承認. The tasks
// have: t1 未着手, t2 進行中, t3 完了 (a disabled option), t4 nothing.
func groupingStore(t *testing.T) *store.Store {
	t.Helper()
	st, ctx := fixtureStore(t), context.Background()
	off := false
	status := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{
		{GID: "a", Name: "未着手", Color: "red"}, {GID: "b", Name: "進行中", Color: "blue"},
		{GID: "c", Name: "完了", Color: "green", Enabled: &off}, {GID: "d", Name: "保留", Enabled: &off},
	}}
	approval := asana.CustomField{GID: "ro", Name: "承認", ResourceSubtype: store.CFEnum, IsValueReadOnly: true,
		EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: status}, {CustomField: approval}}); err != nil {
		t.Fatal(err)
	}
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("p1", ""), Section: ref(sec, "")}}
	}
	value := func(o string) []asana.CustomField {
		f := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum}
		if o != "" {
			f.EnumValue = &asana.EnumOption{GID: o}
		}
		return []asana.CustomField{f}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", Notes: "リビング用", DueOn: "2026-11-20", Assignee: ref("me", "Me"), Memberships: in("s1"), CustomFields: value("a")},
		{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10", Assignee: ref("me", "Me"), Memberships: in("s2"), CustomFields: value("b")},
		{GID: "t3", Name: "電気の契約", DueOn: "2026-11-13", Assignee: ref("me", "Me"), Memberships: in("s2"), CustomFields: value("c")},
		{GID: "t4", Name: "ガスの契約", Assignee: ref("u2", "Partner"), Memberships: in("s2"), CustomFields: value("")},
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

// headers lists the group headers of the list, without the color dots.
func (h *harness) headers() []string {
	var out []string
	for _, r := range h.m.list.all {
		if r.isHeader() && !r.note {
			out = append(out, strings.TrimPrefix(ansi.Strip(r.header), "● "))
		}
	}
	return out
}

// columns lists the board's columns as "name (count)".
func (h *harness) columns() []string {
	var out []string
	for _, c := range h.m.boardColumns() {
		out = append(out, c.Name+" "+strings.Repeat("*", len(c.tasks)))
	}
	return out
}

// chooseGroup opens the grouping chooser (|) and picks label.
func (h *harness) chooseGroup(label string) {
	h.t.Helper()
	h.key("v", "g")
	if !h.titled(tGroupByTitle1) && !h.titled(tGroupByTitle) {
		h.t.Fatalf("v g should open the grouping chooser, status %q", h.m.status)
	}
	h.pickLabel(label)
	if h.titled(tGroupByTitle2) { // one axis: 分けない
		h.pickLabel("分けない")
	}
}

// chooseGroups opens the grouping chooser (|) and picks first, then second (#241).
func (h *harness) chooseGroups(first, second string) {
	h.t.Helper()
	h.key("v", "g")
	if !h.titled(tGroupByTitle1) {
		h.t.Fatalf("v g should open the grouping chooser, status %q", h.m.status)
	}
	h.pickLabel(first)
	if !h.titled(tGroupByTitle2) {
		h.t.Fatalf("the first step should open the second, status %q", h.m.status)
	}
	h.pickLabel(second)
}

func (h *harness) fieldValue(task, field string) any {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), task)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, f := range d.CustomFields {
		if f.GID == field {
			return f.Value
		}
	}
	return nil
}

// Grouping by an enum field: the list's headers and the board's columns are its options in
// Asana's order, a disabled option only while a task has it, and 未設定 last.
func TestGroupByFieldListAndBoard(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	if got := h.headers(); !slices.Equal(got, []string{"家具", "手続き"}) {
		t.Fatalf("by default the list is grouped by section: %v", got)
	}
	h.key("v", "g")
	var labels []string
	for _, it := range h.m.picker.items {
		labels = append(labels, it.label+"|"+it.hint)
	}
	want := []string{"セクション|現在", "フィールド: 作業ステータス|", "フィールド: 承認|読み取り専用のため選べません", "担当者|"}
	if !slices.Equal(labels, want) {
		t.Fatalf("chooser = %q, want %q", labels, want)
	}
	h.key("esc", "esc") // the chooser, then the window it is in

	h.chooseGroup("作業ステータス")
	if got := h.headers(); !slices.Equal(got, []string{"未着手", "進行中", "完了", "未設定"}) {
		t.Fatalf("headers = %v", got)
	}
	s := h.screen()
	for _, w := range []string{"作業ステータスで分ける", "▾ 未着手", "▾ 進行中", "▾ 未設定"} {
		if !strings.Contains(s, w) {
			t.Fatalf("list missing %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, "保留") {
		t.Fatalf("a disabled option without tasks should not be shown:\n%s", s)
	}

	h.key("v", "v")
	if got := h.columns(); !slices.Equal(got, []string{"未着手 *", "進行中 *", "完了 *", "未設定 *"}) {
		t.Fatalf("columns = %v", got)
	}
	if s := h.screen(); !regexp.MustCompile(`│ 未着手 +1 │.*│ 未設定 +1 │`).MatchString(s) {
		t.Fatalf("board titles:\n%s", s)
	}
}

// The choice is per project and kept in the store: a new TUI on the same store groups the
// project the same way.
func TestGroupByIsRemembered(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	if raw, err := st.GroupBy(context.Background(), "p1"); err != nil || raw != "assignee" {
		t.Fatalf("stored = %q, %v", raw, err)
	}
	h2 := projectHarness(t, st, nil)
	if got := h2.headers(); !slices.Equal(got, []string{"Me", "Partner"}) {
		t.Fatalf("after a restart headers = %v", got)
	}
	h2.chooseGroup("セクション")
	if got := h2.headers(); !slices.Equal(got, []string{"家具", "手続き"}) {
		t.Fatalf("back to sections: %v", got)
	}
}

// H / L on the board grouped by a field change the value through the outbox; a disabled
// option is skipped, and 未設定 clears it.
func TestBoardMovesChangeFieldValue(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("作業ステータス")
	h.key("v", "v")
	h.m.selectInBoard("t1")
	h.moveCardTo("進行中")
	if v := h.fieldValue("t1", "cf"); v != "b" {
		t.Fatalf("value = %v, want b", v)
	}
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != outbox.KindSetCustomField || ops[0].TaskGID != "t1" {
		t.Fatalf("ops = %+v", ops)
	}
	if h.selected() != "t1" || h.m.board.col != 1 {
		t.Fatalf("cursor should follow the card: %q col %d", h.selected(), h.m.board.col)
	}
	h.key("m", "m")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"未着手", "進行中", "未設定"}) { // (完了 is disabled)
		t.Fatalf("the values offered = %q", got)
	}
	h.pickLabel("未設定")
	if v := h.fieldValue("t1", "cf"); v != nil {
		t.Fatalf("value = %v, want cleared", v)
	}
	if h.selected() != "t1" || h.m.boardColumns()[h.m.board.col].Name != "未設定" {
		t.Fatalf("cursor should be on 未設定 with t1: %q col %d", h.selected(), h.m.board.col)
	}
	h.moveCardTo("進行中") // back
	if v := h.fieldValue("t1", "cf"); v != "b" {
		t.Fatalf("value = %v, want b", v)
	}
	// the section is untouched
	d, _ := st.GetTask(context.Background(), "t1")
	if d.Memberships[0].SectionGID != "s1" {
		t.Fatalf("section changed: %+v", d.Memberships)
	}
}

// H / L on the board grouped by assignee change the assignee.
func TestBoardMovesChangeAssignee(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	h.key("v", "v")
	if got := h.columns(); !slices.Equal(got, []string{"Me ***", "Partner *", "未割り当て "}) {
		t.Fatalf("columns = %v", got)
	}
	h.m.selectInBoard("t4")
	h.moveCardTo("未割り当て") // Partner -> 未割り当て
	d, _ := st.GetTask(context.Background(), "t4")
	if d.Assignee != nil {
		t.Fatalf("assignee = %+v, want none", d.Assignee)
	}
	if ops := h.ops(); len(ops) != 1 || ops[0].Kind != outbox.KindUpdateTask {
		t.Fatalf("ops = %+v", ops)
	}
	h.m.selectInBoard("t1")
	h.moveCardTo("未割り当て") // Me -> 未割り当て (Partner has no card left, so it is gone)
	d, _ = st.GetTask(context.Background(), "t1")
	if d.Assignee != nil {
		t.Fatalf("assignee = %+v, want none", d.Assignee)
	}
}

// A read-only field cannot be chosen; a field removed from the project falls back to
// sections; renaming a section has nothing to rename in a field's group.
func TestGroupByRefusesAndFallsBack(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("承認")
	if !strings.Contains(h.m.status, "読み取り専用") || h.m.list.grouping.First().Kind != groupSection {
		t.Fatalf("status %q, grouping %+v", h.m.status, h.m.list.grouping)
	}
	if raw, _ := st.GroupBy(context.Background(), "p1"); raw != "" {
		t.Fatalf("stored %q", raw)
	}

	h.chooseGroup("作業ステータス")
	for _, k := range []string{"rename_section", "new_section", "section_up", "section_down", "delete_section"} {
		h.m.status = ""
		h.byName(k)
		if h.m.prompt.mode != promptNone || h.m.picker != nil || h.m.status != tSectionsOnlyBySection.In(i18n.Ja) {
			t.Fatalf("%s: prompt %v picker %v status %q: section keys should say they need the section grouping", k, h.m.prompt.mode, h.m.picker, h.m.status)
		}
	}
	if err := st.ReplaceProjectCustomFields(context.Background(), "p1", nil); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if h.m.list.grouping.First().Kind != groupSection || !slices.Equal(h.headers(), []string{"家具", "手続き"}) {
		t.Fatalf("a field no longer on the project should fall back to sections: %v", h.headers())
	}
}

// My Tasks is not grouped by what a project chose, and offers no chooser.
func TestGroupByOnlyInProjects(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, groupingStore(t))
	h.key("v", "g")
	if h.m.picker != nil {
		t.Fatal("| should do nothing outside a project")
	}
}

// In the detail of a task, E renames the task's section in the project, whatever the list
// is grouped by (as before).
func TestGroupByDetailRenamesTaskSection(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	h.chooseGroup("作業ステータス")
	h.m.selectInList("t2")
	h.run(h.m.loadDetail("t2"))
	h.key("enter")
	h.byName("rename_section")
	if h.m.prompt.mode != promptRenameSection || h.m.prompt.input.Value() != "手続き" {
		t.Fatalf("prompt %q value %q, status %q", h.m.prompt.mode, h.m.prompt.input.Value(), h.m.status)
	}
	h.typeOver("届け出")
	h.key("enter")
	if got := h.opsOf(outbox.KindRenameSection); !slices.Equal(got, []string{"s2"}) {
		t.Fatalf("renamed %v, status %q", got, h.m.status)
	}
}

// While searching, the grouping cannot be chosen (it would not be seen); a choice saved
// after the user moved to another project says nothing there.
func TestGroupByNotWhileSearching(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	h.m.search.query = "契約"
	h.key("v", "g")
	if h.m.picker != nil || !strings.Contains(h.m.status, "検索中") {
		t.Fatalf("picker %v status %q", h.m.picker, h.m.status)
	}
	h.m.search.query = ""
	h.m.status = ""
	h.send(groupBySetMsg{project: "other", label: "担当者"})
	if h.m.status != "" {
		t.Fatalf("status %q for another project's choice", h.m.status)
	}
}

// The color dot is styled on its own: the text after it keeps the header's style.
func TestWithDotKeepsStyle(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	style := h.m.st.sectionHeader.Bold(true)
	out := withDot(style, "▾ ● 未着手", "red")
	if ansi.Strip(out) != "▾ ● 未着手" {
		t.Fatalf("text = %q", ansi.Strip(out))
	}
	after := out[strings.Index(out, "●")+len("●"):]
	if !strings.HasPrefix(after, "\x1b[") || strings.Index(after, "未着手") < 0 {
		t.Fatalf("the name after the dot should be styled again: %q", after)
	}
	if withDot(style, "▾ 家具", "") != style.Render("▾ 家具") {
		t.Fatal("no color: the text is styled as a whole")
	}
}

// Issue #231: after a 402 to the project's field settings, the chooser says why it offers
// no field; without one it says nothing of the plan.
func TestGroupByChooserPlanRefused(t *testing.T) {
	t.Parallel()
	for _, refused := range []bool{true, false} {
		st, ctx := fixtureStore(t), context.Background()
		if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
			t.Fatal(err)
		}
		if err := st.SetProjectCustomFieldsRefused(ctx, "p1", refused); err != nil {
			t.Fatal(err)
		}
		h := projectHarness(t, st, nil)
		h.key("v", "g")
		if !h.titled(tGroupByTitle1) {
			t.Fatalf("| should open the chooser, status %q", h.m.status)
		}
		if got := strings.Contains(h.m.status, "無料プラン"); got != refused {
			t.Fatalf("refused %v: status %q", refused, h.m.status)
		}
	}
}
