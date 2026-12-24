package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/termsafe"
)

// Attack tests for Issue #151 段 3b (local values of custom fields on placed local-only
// tasks, TUI).

// A local value whose option Asana disabled sits in （使えない選択肢）: H and L from there
// go nowhere, and an Asana task's card cannot be moved into it.
func TestPlacedFieldsAttackUnusableColumnNotATarget(t *testing.T) {
	t.Parallel()
	h, st, plan := placedFieldsHarness(t)
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(true, true)); err != nil {
		t.Fatal(err)
	}
	h.chooseGroup("優先度")
	h.key("v", "v")
	h.run(h.m.loadTasks())
	h.m.selectInBoard(plan)
	cols := h.m.boardColumns()
	if c := cols[h.m.board.col]; c.Name != app.UnusableOptionGroup(i18n.Ja) {
		t.Fatalf("column %q: %v", c.Name, h.columns())
	}
	// leaving to a usable option is fine; coming back into the unusable one is not
	for _, k := range []string{"H", "L", "H", "L", "L", "H", "H", "L"} {
		h.key(k)
		h.m.selectInBoard(plan)
		v := deskValue(t, st, plan, "pf1")
		if v != "hi" && v != "lo" && v != nil {
			t.Fatalf("after %s the value is %v (%s)", k, v, h.m.status)
		}
		if v == "lo" {
			for _, k2 := range []string{"H", "L", "H", "L"} {
				h.key(k2)
				if c := h.m.boardColumns()[h.m.board.col]; c.Name == app.UnusableOptionGroup(i18n.Ja) {
					t.Fatalf("%s put the cursor in the column that is not a target (%s)", k2, h.m.status)
				}
				h.m.selectInBoard(plan)
				if v2 := deskValue(t, st, plan, "pf1"); v2 == "hi" {
					t.Fatalf("%s moved the card into the disabled option (%s)", k2, h.m.status)
				}
			}
			break
		}
	}
	// an Asana task: L must not land in the unusable column
	h.m.selectInBoard("t1")
	for i := 0; i < 4; i++ {
		h.key("L")
	}
	for _, op := range h.ops() {
		if strings.Contains(fmt.Sprint(op.Payload), "hi") {
			t.Errorf("op to the disabled option: %+v", op)
		}
	}
}

// A local value of a removed option (not just disabled) is also unusable.
func TestPlacedFieldsAttackRemovedOptionIsUnusable(t *testing.T) {
	t.Parallel()
	h, st, _ := placedFieldsHarness(t)
	s := placedFieldSettings(false, true)
	s[0].CustomField.EnumOptions = s[0].CustomField.EnumOptions[1:] // 高 is gone
	if err := st.ReplaceProjectCustomFields(context.Background(), "p1", s); err != nil {
		t.Fatal(err)
	}
	h.chooseGroup("優先度")
	h.run(h.m.loadTasks())
	found := false
	for _, hd := range h.headers() {
		if strings.Contains(hd, app.UnusableOptionGroup(i18n.Ja)) {
			found = true
		}
	}
	if !found {
		t.Errorf("headers %v, columns %v", h.headers(), h.columns())
	}
}

// space $ on a local-only task of a local project: still refused.
func TestPlacedFieldsAttackDollarOnLocalProject(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	me.task(desk.NewTask{ProjectGID: memo, Name: "下書き"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("下書き")
	h.byName("edit_fields")
	if h.m.picker != nil && h.m.picker.kind == pickEditFields {
		t.Fatalf("$ opened the field list on a local project's task")
	}
	if len(h.ops()) != 0 {
		t.Errorf("ops %+v", h.ops())
	}
}

// Detached values: enter clears just the one under the cursor, queues nothing, and the
// attached field stays.
func TestPlacedFieldsAttackDetachedClearsOnlyThat(t *testing.T) {
	t.Parallel()
	h, st, plan := placedFieldsHarness(t)
	ctx := context.Background()
	if _, err := st.DeskSetField(ctx, plan, "pf2", 5.0, "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	// 優先度 leaves the project; 見積 stays
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)[1:]); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.openPlacedDetail(plan, itemDetachedField, "優先度")
	h.key("enter")
	h.pickLabel("消す") // (asked first: it cannot be written again)
	d, err := st.DeskTask(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.DetachedFields) != 0 {
		t.Errorf("detached left: %+v", d.DetachedFields)
	}
	if v := deskValue(t, st, plan, "pf2"); v != 5.0 {
		t.Errorf("見積 = %v", v)
	}
	if len(h.ops()) != 0 {
		t.Errorf("ops %+v", h.ops())
	}
}

// The field filter: a detached field, a value of a changed type, and an unknown field do
// not match; % and _ are not wildcards.
func TestPlacedFieldsAttackFilterNoStaleMatch(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	count := func(f, v string) int {
		list, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", Fields: fieldFilter{field: f, value: v}.matches()})
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if count("優先度", "高") != 1 || count("pf1", "") != 1 || count("優先度", "低") != 0 {
		t.Fatalf("baseline: %d %d %d", count("優先度", "高"), count("pf1", ""), count("優先度", "低"))
	}
	if count("存在しない", "") != 0 || count("存在しない", "高") != 0 {
		t.Errorf("unknown field matched")
	}
	if count("優先度", "%") != 0 || count("優先度", "_") != 0 {
		t.Errorf("wildcard matched")
	}
	num := []asana.CustomFieldSetting{{CustomField: asana.CustomField{GID: "pf1", Name: "優先度", ResourceSubtype: store.CFNumber}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", num); err != nil {
		t.Fatal(err)
	}
	if count("優先度", "高") != 0 || count("pf1", "") != 0 {
		t.Errorf("a value of the old type matched: %d %d", count("優先度", "高"), count("pf1", ""))
	}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if count("優先度", "高") != 0 || count("pf1", "") != 0 {
		t.Errorf("a detached value matched")
	}
}

// The filter does not leak to another project, and with a tag it still gives no local task.
func TestPlacedFieldsAttackFilterScope(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	list, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p2", Fields: fieldFilter{field: "優先度", value: "高"}.matches()})
	if err != nil || len(list) != 0 {
		t.Errorf("other project: %+v %v", list, err)
	}
	list, err = st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", Fields: fieldFilter{field: "優先度", value: "高"}.matches(), Tags: []string{"x"}})
	if err != nil || len(list) != 0 {
		t.Errorf("with a tag: %+v %v", list, err)
	}
}

// Field and option names with terminal controls are harmless in the detail, the field
// list, the groups and the board.
func TestPlacedFieldsAttackControlCharsInNames(t *testing.T) {
	t.Parallel()
	st, ctx := fixtureStore(t), context.Background()
	bad := "優先\x1b[2J\x07度\n偽"
	badOpt := "高\x1b]0;x\x07\r偽"
	off := false
	settings := []asana.CustomFieldSetting{{CustomField: asana.CustomField{GID: "pf1", Name: bad, ResourceSubtype: store.CFEnum,
		EnumOptions: []asana.EnumOption{{GID: "hi", Name: badOpt}, {GID: "lo", Name: "低"}, {GID: "x", Name: "旧\x1b[31m", Enabled: &off}}}}}
	enabledAll := []asana.CustomFieldSetting{settings[0]}
	enabledAll[0].CustomField.EnumOptions = []asana.EnumOption{{GID: "hi", Name: badOpt}, {GID: "lo", Name: "低"}, {GID: "x", Name: "旧\x1b[31m"}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", enabledAll); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	other := ai.task(desk.NewTask{Name: "旧", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, other, "pf1", "x", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", settings); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.openScopeOf("p1")
	check := func(where string) {
		t.Helper()
		raw := h.m.render()
		for _, b := range []string{"\x1b[2J", "\x07", "\x1b]0;", "\x1b[31m"} {
			if strings.Contains(raw, b) {
				t.Errorf("%s: control %q in the screen", where, b)
			}
		}
	}
	name := lineName(termsafe.String(bad))
	h.openPlacedDetail(plan, itemCustomField, name)
	check("detail")
	h.key("esc")
	h.m.selectInList(plan)
	h.byName("edit_fields")
	check("field list")
	for _, l := range h.pickerLabels() {
		// (termsafe keeps a newline: the same for Asana's tasks, not new in 3b)
		if strings.ContainsAny(l, "\x1b\x07\r") {
			t.Errorf("label %q", l)
		}
	}
	h.key("q")
	h.m.picker = nil
	h.chooseGroup(termsafe.String(bad))
	check("list groups")
	for _, hd := range h.headers() {
		if strings.ContainsAny(hd, "\x1b\x07\n\r") {
			t.Errorf("header %q", hd)
		}
	}
	h.key("v", "v")
	check("board")
	for _, c := range h.m.boardColumns() {
		if strings.ContainsAny(c.Name, "\x1b\x07\n\r") {
			t.Errorf("column %q", c.Name)
		}
	}
}

// A local-only task being sent: H/L and $ are refused, and nothing changes.
func TestPlacedFieldsAttackSendingRefusesFieldKeys(t *testing.T) {
	t.Parallel()
	st, ctx := fixtureStore(t), context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	// Sent where it is placed (段 4), not pushed yet: it is being sent.
	if _, err := ai.d.Send(ctx, app.DeskSendInput{GID: plan}, nil); err != nil {
		t.Fatalf("send of a placed task: %v", err)
	}
	h := deskHarness(t, st, 160, 40)
	h.openScopeOf("p1")
	h.chooseGroup("優先度")
	h.key("v", "v")
	h.m.selectInBoard(plan)
	if tk := h.m.boardSelected(); tk == nil || tk.SendingTo == "" {
		t.Fatalf("the task is not shown as sending: %+v", tk)
	}
	before := len(h.ops())
	h.key("m", "m")
	if h.m.picker != nil {
		t.Errorf("m m offers the values: %v", h.pickerLabels())
	}
	h.key("q")
	if v := deskValue(t, st, plan, "pf1"); v != "hi" {
		t.Errorf("m m changed the value: %v", v)
	}
	h.byName("edit_fields")
	if h.m.picker != nil && h.m.picker.kind == pickEditFields {
		t.Errorf("$ opened on a task being sent")
	}
	if len(h.ops()) != before {
		t.Errorf("ops grew: %+v", h.ops())
	}
}

// Mixed marks: assignee goes to Asana's only, nothing queued for the local one.
func TestPlacedFieldsAttackMixedAssigneeOnlyAsana(t *testing.T) {
	t.Parallel()
	h, _, plan := placedFieldsHarness(t)
	h.markRows("t1", plan)
	h.byName("edit_fields")
	if h.m.picker == nil {
		t.Fatalf("no picker: %s", h.m.status)
	}
	h.pickLabel("担当者")
	h.key("esc")
	h.key("esc")
	for _, op := range h.ops() {
		if op.TaskGID == plan || strings.Contains(fmt.Sprint(op.Payload), plan) {
			t.Errorf("an op for the local task: %+v", op)
		}
	}
}

// Marked local tasks only: the change is local, nothing queued, no mixed note, n cancels.
func TestPlacedFieldsAttackBulkLocalOnly(t *testing.T) {
	t.Parallel()
	h, st, plan := placedFieldsHarness(t)
	h.markRows(plan)
	h.editFields("優先度")
	h.pickLabel("低")
	if f := norm(h.footer()); strings.Contains(f, "送ります") {
		t.Errorf("footer %q", f)
	}
	h.key("y")
	if v := deskValue(t, st, plan, "pf1"); v != "lo" {
		t.Errorf("value %v (%s)", v, h.m.status)
	}
	if len(h.ops()) != 0 {
		t.Errorf("ops %+v", h.ops())
	}
}
