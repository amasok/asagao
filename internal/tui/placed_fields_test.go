package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Issue #151 段 3b (design 4 章): local values of custom fields on local-only tasks placed
// in Asana project p1 (優先度: 高 / 低, 見積), in the TUI.

func placedFieldSettings(disabled bool, withEstimate bool) []asana.CustomFieldSetting {
	off := !disabled
	out := []asana.CustomFieldSetting{{CustomField: asana.CustomField{GID: "pf1", Name: "優先度", ResourceSubtype: store.CFEnum,
		EnumOptions: []asana.EnumOption{{GID: "hi", Name: "高", Enabled: &off}, {GID: "lo", Name: "低"}}}}}
	if withEstimate {
		out = append(out, asana.CustomFieldSetting{CustomField: asana.CustomField{GID: "pf2", Name: "見積", ResourceSubtype: store.CFNumber}})
	}
	return out
}

// placedFieldsHarness has the agent's local-only task 計測の手順を決める in 家具 of p1 with
// 優先度 高 (a local value).
func placedFieldsHarness(t *testing.T) (*harness, *store.Store, string) {
	t.Helper()
	st, ctx := fixtureStore(t), context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測の手順を決める", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow.Add(-4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.openScopeOf("p1")
	return h, st, plan
}

func deskValue(t *testing.T, st *store.Store, task, field string) any {
	t.Helper()
	d, err := st.DeskTask(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range d.CustomFields {
		if f.GID == field {
			return f.Value
		}
	}
	return nil
}

// openPlacedDetail opens task g's detail, the cursor on the item of kind whose name is name.
func (h *harness) openPlacedDetail(g string, kind itemKind, name string) {
	h.t.Helper()
	h.m.selectInList(g)
	h.run(h.m.loadDetail(g))
	h.key("enter")
	d := h.m.detail.task
	if d == nil || d.GID != g {
		h.t.Fatalf("detail = %+v (%s)", d, h.m.status)
	}
	h.m.renderDetail(160)
	for i, it := range h.m.detail.items {
		if it.kind == kind && ((kind == itemCustomField && d.CustomFields[it.sub].Name == name) ||
			(kind == itemDetachedField && d.DetachedFields[it.sub].Name == name)) {
			h.m.detail.cursor = i
			return
		}
	}
	h.t.Fatalf("no %s in the detail:\n%s", name, ansi.Strip(h.m.renderDetail(160)))
}

// The detail shows the fields of the project with the local value; space $ offers them
// (not assignee nor tags) and changes the local value, never queued.
func TestPlacedFieldsDetailAndEdit(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	h.openPlacedDetail(plan, itemCustomField, "見積")
	s := ansi.Strip(h.m.renderDetail(160))
	if !strings.Contains(s, "優先度") || !strings.Contains(s, "高") {
		t.Errorf("the detail:\n%s", s)
	}
	h.key("enter")
	h.typeText("3")
	h.key("enter")
	if v := deskValue(t, st, plan, "pf2"); v != 3.0 {
		t.Fatalf("見積 = %v (%s)", v, h.m.status)
	}
	if !strings.Contains(h.m.status, "Asana には送りません") || len(h.ops()) != 0 {
		t.Errorf("status %q ops %+v", h.m.status, h.ops())
	}

	h.key("esc")
	h.m.selectInList(plan)
	h.byName("edit_fields")
	if h.m.picker == nil || h.m.picker.kind != pickEditFields {
		t.Fatalf("the fields of a placed local task: %q", h.m.status)
	}
	labels := strings.Join(h.pickerLabels(), "|")
	// (担当者 is its own assignee, Issue #296; Asana's tags are not offered)
	if strings.Contains(labels, "タグ") || !strings.Contains(labels, "優先度") {
		t.Errorf("the field list: %s", labels)
	}
	h.pickLabel("優先度")
	h.pickLabel("低")
	if v := deskValue(t, st, plan, "pf1"); v != "lo" || len(h.ops()) != 0 {
		t.Errorf("優先度 = %v ops %+v", v, h.ops())
	}
}

// Marked Asana and local tasks: the confirmation says which are sent; Asana's goes to the
// outbox, the local one is changed here.
func TestPlacedFieldsBulkMixed(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	h.markRows("t1", plan)
	h.editFields("優先度")
	h.pickLabel("低")
	h.wantAsk("「優先度」を 低 に変えますか", 2, 0)
	if s := norm(h.screen()); !strings.Contains(s, "Asana 1 件 (送ります)・⌂ 1 件 (送りません)") {
		t.Fatalf("the question:\n%s", h.screen())
	}
	h.key("y")
	if v := deskValue(t, st, plan, "pf1"); v != "lo" {
		t.Errorf("local value %v (%s)", v, h.m.status)
	}
	if got := h.fieldOps(); !slices.Equal(got, []string{"t1 pf1"}) {
		t.Errorf("ops %v", got)
	}
}

// Grouped by 優先度: the local task is in its option's group and column; L on the board
// changes its local value. An option Asana disabled since: in （使えない選択肢）.
func TestPlacedFieldsGroupsAndBoard(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	h.chooseGroup("優先度")
	h.key("v", "v")
	h.m.selectInBoard(plan)
	if c := h.m.boardColumns()[h.m.board.col]; c.Name != "高" {
		t.Fatalf("column %q: %v", c.Name, h.columns())
	}
	h.moveCardTo("低")
	if v := deskValue(t, st, plan, "pf1"); v != "lo" || len(h.ops()) != 0 {
		t.Fatalf("優先度 = %v ops %+v (%s)", v, h.ops(), h.m.status)
	}
	if !strings.Contains(h.m.status, "Asana には送りません") {
		t.Errorf("status %q", h.m.status)
	}

	ctx := context.Background()
	h.moveCardTo("高")
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(true, true)); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if cols := h.columns(); !slices.Contains(cols, app.UnusableOptionGroup(i18n.Ja)+" *") {
		t.Errorf("columns %v", cols)
	}
}

// A field that left the project: shown apart in the detail, enter clears it.
func TestPlacedFieldsDetachedCleared(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	if err := st.ReplaceProjectCustomFields(context.Background(), "p1", placedFieldSettings(false, false)[:0]); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.openPlacedDetail(plan, itemDetachedField, "優先度")
	if s := ansi.Strip(h.m.renderDetail(160)); !strings.Contains(s, "外れたフィールド") {
		t.Errorf("the detail:\n%s", s)
	}
	h.key("enter")
	if h.m.picker == nil || h.m.picker.kind != pickConfirmDel {
		t.Fatalf("enter should ask first: %+v", h.m.picker)
	}
	h.pickLabel("消す")
	d, err := st.DeskTask(context.Background(), plan)
	if err != nil || len(d.DetachedFields) != 0 {
		t.Errorf("not cleared: %+v %v (%s)", d.DetachedFields, err, h.m.status)
	}
}

// The field filter keeps the local task with the value.
func TestPlacedFieldsFilter(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Minute))
	plan := ai.task(desk.NewTask{Name: "計測", ProjectGID: "p1", SectionGID: "s1"})
	other := ai.task(desk.NewTask{Name: "ほか", ProjectGID: "p1", SectionGID: "s1"})
	if _, err := st.DeskSetField(ctx, plan, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	list, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", Fields: fieldFilter{field: "優先度", value: "高"}.matches()})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].GID != plan || other == plan {
		t.Errorf("filtered: %+v", list)
	}
	// The filter's list of values counts it (only a local task has 高).
	opts, err := st.ListFieldOptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(opts, func(o readmodel.FieldOption) bool { return o.FieldGID == "pf1" && o.Option == "高" && o.Tasks == 1 }) {
		t.Errorf("options: %+v", opts)
	}

	// 高 renamed 最高 in Asana: shown and matched by the name now.
	renamed := placedFieldSettings(false, true)
	renamed[0].CustomField.EnumOptions[0].Name = "最高"
	if err := st.ReplaceProjectCustomFields(ctx, "p1", renamed); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", Fields: fieldFilter{field: "優先度", value: "最高"}.matches()}); len(list) != 1 {
		t.Errorf("by the new name: %+v", list)
	}
	if list, _ := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1", Fields: fieldFilter{field: "優先度", value: "高"}.matches()}); len(list) != 0 {
		t.Errorf("by the old name: %+v", list)
	}
	if v := deskDisplay(t, st, plan, "pf1"); v != "最高" {
		t.Errorf("shown %q", v)
	}

	// Moved to a local project: the value is detached, the filter (anywhere) does not match it.
	p := ai.project("ブログ")
	if err := st.DeskMoveTask(ctx, plan, p, "", store.Position{}, "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.DeskTasks(ctx, readmodel.TaskFilter{Fields: fieldFilter{field: "優先度"}.matches()}); len(list) != 0 {
		t.Errorf("a detached value matched: %+v", list)
	}
}

func deskDisplay(t *testing.T, st *store.Store, task, field string) string {
	t.Helper()
	d, err := st.DeskTask(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range d.CustomFields {
		if f.GID == field {
			return f.Display
		}
	}
	return ""
}
