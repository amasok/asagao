package app_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// deskFieldsEnv is newDeskEnv with custom fields on Asana project 新居 (p1): 優先度 (enum,
// 停止 disabled), 見積もり (number), メモ欄 (text) and 担当者 (people).
func deskFieldsEnv(t *testing.T) *deskEnv {
	e := newDeskEnv(t)
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(true)))
	return e
}

func fieldSettings(withEstimate bool) []model.CustomFieldSetting {
	off := false
	out := []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []model.EnumOption{
			{GID: "o1", Name: "高"}, {GID: "o2", Name: "低"}, {GID: "o3", Name: "停止", Enabled: &off}}}},
		{CustomField: model.CustomField{GID: "cf3", Name: "メモ欄", ResourceSubtype: "text"}},
		{CustomField: model.CustomField{GID: "cf4", Name: "担当者", ResourceSubtype: "people"}},
	}
	if withEstimate {
		out = append(out, model.CustomFieldSetting{CustomField: model.CustomField{GID: "cf2", Name: "見積もり", ResourceSubtype: "number", Precision: 1}})
	}
	return out
}

// setFields sets fields of task g as MCP's update_task does (resolved first, then applied).
func (e *deskEnv) setFields(g string, in map[string]any, addOptions bool) error {
	e.t.Helper()
	rel := e.relations()
	fields, err := rel.ResolveFieldsAdding(e.ctx, g, in, addOptions)
	if err != nil {
		return err
	}
	return rel.Apply(e.ctx, g, app.RelationEdit{}, fields)
}

func (e *deskEnv) detail(g string) *readmodel.TaskDetail {
	e.t.Helper()
	r, err := e.uc.Query().ReadTask(e.ctx, g)
	e.must(err)
	return r.Task
}

func fieldShown(fs []readmodel.CustomFieldView, name string) (readmodel.CustomFieldView, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f, true
		}
	}
	return readmodel.CustomFieldView{}, false
}

// Issue #151 段 3: a local-only task placed in an Asana project takes the project's fields,
// its subtasks too; the values stay on this computer.
func TestDeskFieldsPlacedInProject(t *testing.T) {
	e := deskFieldsEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "棚を測る", LocalOnly: true, Project: "新居"})
	e.must(err)
	g := r.GID()
	sub := e.task(desk.NewTask{ParentGID: g, Name: "幅"})

	e.must(e.setFields(g, map[string]any{"優先度": "高", "見積もり": 2.5, "メモ欄": "壁ぎわ", "担当者": []any{"me"}}, false))
	e.must(e.setFields(sub, map[string]any{"見積もり": "1"}, false))
	e.noOutbox()

	d := e.detail(g)
	if len(d.CustomFields) != 4 {
		t.Fatalf("fields: %+v", d.CustomFields)
	}
	for name, want := range map[string]string{"優先度": "高", "見積もり": "2.5", "メモ欄": "壁ぎわ", "担当者": "Me"} {
		if f, ok := fieldShown(d.CustomFields, name); !ok || f.Display != want || !f.Editable {
			t.Errorf("%s: %+v (want %q)", name, f, want)
		}
	}
	if f, _ := fieldShown(d.CustomFields, "優先度"); len(f.Options) != 2 { // 停止 is not offered
		t.Errorf("options: %+v", f.Options)
	}
	if f, ok := fieldShown(e.detail(sub).CustomFields, "見積もり"); !ok || f.Display != "1.0" {
		t.Errorf("subtask: %+v", e.detail(sub).CustomFields)
	}
	// The list shows the values set only.
	list, err := e.uc.Query().ListTasksWhere(e.ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: "p1"}, Where: app.WhereLocal})
	e.must(err)
	for _, s := range list {
		if s.GID == g && len(s.CustomFields) != 4 {
			t.Errorf("summary: %+v", s.CustomFields)
		}
	}
	if rec := e.record(g); rec.ChangedBy != deskBy {
		t.Errorf("changed by %q", rec.ChangedBy)
	}

	// Cleared by null and by an empty string.
	e.must(e.setFields(g, map[string]any{"メモ欄": nil, "見積もり": ""}, false))
	if f, _ := fieldShown(e.detail(g).CustomFields, "メモ欄"); f.Value != nil {
		t.Errorf("not cleared: %+v", f)
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Value != nil {
		t.Errorf("not cleared: %+v", f)
	}
}

// What a local-only task's value is refused: a field it cannot have, a disabled option, an
// option to add, too long a text, too many people, a user not in the cache. Nothing is
// written by a refused update, even its other fields.
func TestDeskFieldsRefused(t *testing.T) {
	e := deskFieldsEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "棚を測る", LocalOnly: true, Project: "新居"})
	e.must(err)
	g := r.GID()
	local := e.task(desk.NewTask{ProjectGID: e.project("ブログ"), Name: "下書き"})

	if err := e.setFields(local, map[string]any{"優先度": "高"}, false); !errors.Is(err, app.ErrDeskUnsupported) ||
		!strings.Contains(err.Error(), "custom_fields") {
		t.Errorf("in a local project: %v", err)
	}
	if err := e.setFields(g, map[string]any{"優先度": "停止"}, false); err == nil {
		t.Error("a disabled option was taken")
	}
	var unsupported *app.DeskUnsupportedError
	if err := e.setFields(g, map[string]any{"優先度": "中"}, true); !errors.As(err, &unsupported) {
		t.Errorf("an option to add: %v", err)
	}
	if err := e.setFields(g, map[string]any{"メモ欄": strings.Repeat("あ", desk.MaxFieldText+1)}, false); err == nil ||
		!strings.Contains(err.Error(), "長すぎます") {
		t.Errorf("a long text: %v", err)
	}
	e.must(e.setFields(g, map[string]any{"メモ欄": strings.Repeat("あ", desk.MaxFieldText)}, false))
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf4", []string{"nobody"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a user not cached: %v", err)
	}
	many := make([]string, desk.MaxFieldItems+1)
	for i := range many {
		many[i] = "u" + strings.Repeat("x", i)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf4", many); err == nil || !strings.Contains(err.Error(), "多すぎます") {
		t.Errorf("too many people: %v", err)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf-other", "x"); !errors.Is(err, store.ErrFieldNotHere) {
		t.Errorf("a field of elsewhere: %v", err)
	}
	// One bad value: none of the update is written.
	if err := e.desk().SetFields(e.ctx, g, []app.FieldValue{
		{Field: readmodel.CustomFieldView{GID: "cf2"}, Value: 3.0},
		{Field: readmodel.CustomFieldView{GID: "cf1"}, Value: "o3"},
	}); err == nil {
		t.Fatal("a disabled option was taken")
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Value != nil {
		t.Errorf("half written: %+v", f)
	}
	// The Asana task of the project is not touched: its fields still go through the outbox.
	if _, err := e.relations().SetFieldHere(e.ctx, "t1", "cf2", 1.0); err != nil {
		t.Fatal(err)
	}
	if e.unsent() == 0 {
		t.Error("the Asana task's value was not queued")
	}
}

// A field that leaves the project: its value is kept apart (detached), can only be
// cleared; deleting the task keeps the values, restoring puts them back, the export has them.
func TestDeskFieldsDetachedDeleteRestore(t *testing.T) {
	e := deskFieldsEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "棚を測る", LocalOnly: true, Project: "新居"})
	e.must(err)
	g := r.GID()
	e.must(e.setFields(g, map[string]any{"優先度": "高", "見積もり": 2.0}, false))

	exp, err := e.desk().Export(e.ctx)
	e.must(err)
	if len(exp.Placed) != 1 || len(exp.Placed[0].Fields) != 2 {
		t.Errorf("export: %+v", exp.Placed)
	}

	del, err := e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	_ = del
	if _, err := e.desk().Restore(e.ctx, g); err != nil {
		t.Fatal(err)
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Display != "2.0" {
		t.Fatalf("not restored: %+v", e.detail(g).CustomFields)
	}

	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(false))) // 見積もり leaves 新居
	d := e.detail(g)
	if _, ok := fieldShown(d.CustomFields, "見積もり"); ok || len(d.DetachedFields) != 1 || d.DetachedFields[0].Name != "見積もり" ||
		d.DetachedFields[0].Display != "2.0" || d.DetachedFields[0].Editable {
		t.Fatalf("detached: %+v / %+v", d.CustomFields, d.DetachedFields)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf2", 5.0); !errors.Is(err, store.ErrFieldNotHere) {
		t.Errorf("a detached field took a value: %v", err)
	}
	e.must(e.setFields(g, map[string]any{"見積もり": nil}, false))
	if d := e.detail(g); len(d.DetachedFields) != 0 {
		t.Errorf("not cleared: %+v", d.DetachedFields)
	}

	// An option disabled after it was set: shown as written, marked.
	off := false
	settings := fieldSettings(false)
	settings[0].CustomField.EnumOptions[0].Enabled = &off
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", settings))
	if f, _ := fieldShown(e.detail(g).CustomFields, "優先度"); !strings.HasPrefix(f.Display, "高") || !strings.Contains(f.Display, store.OptionNotUsable(i18n.Ja)) {
		t.Errorf("a disabled option: %+v", f)
	}
	e.noOutbox()
}

// A field that changes type (enum to text): the option's gid is no text, the value is
// detached. (Reported by the tester.)
func TestDeskFieldsEnumBecomesText(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "text"}},
	}))
	d := e.detail(g)
	if len(d.DetachedFields) != 1 || d.DetachedFields[0].GID != "cf1" {
		t.Errorf("enum->text not detached: %+v / %+v", d.CustomFields, d.DetachedFields)
	}
	if f, _ := fieldShown(d.CustomFields, "優先度"); f.Value != nil {
		t.Errorf("the text field shows the option: %+v", f)
	}
}

// Moved between Asana projects that both have a field 優先度 (other gids): the name is the
// one of where it is now, to set and to clear; the one it left is cleared by gid. Moved to
// a local project, the values it keeps are in the export of that project.
func TestDeskFieldsSameNameAfterMove(t *testing.T) {
	e := deskFieldsEnv(t)
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p2", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf9", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []model.EnumOption{{GID: "o9", Name: "急ぎ"}}}},
	}))
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	e.must(e.sections().MoveHere(e.ctx, g, "p2", ""))

	e.must(e.setFields(g, map[string]any{"優先度": "急ぎ"}, false))
	d := e.detail(g)
	if f, _ := fieldShown(d.CustomFields, "優先度"); f.GID != "cf9" || f.Display != "急ぎ" {
		t.Fatalf("set by name: %+v", d.CustomFields)
	}
	if len(d.DetachedFields) != 1 || d.DetachedFields[0].GID != "cf1" {
		t.Fatalf("detached: %+v", d.DetachedFields)
	}
	e.must(e.setFields(g, map[string]any{"優先度": nil}, false)) // the one here
	d = e.detail(g)
	if f, _ := fieldShown(d.CustomFields, "優先度"); f.Value != nil || len(d.DetachedFields) != 1 {
		t.Fatalf("cleared the wrong one: %+v / %+v", d.CustomFields, d.DetachedFields)
	}
	e.must(e.setFields(g, map[string]any{"cf1": nil}, false)) // the one it left, by gid
	if d = e.detail(g); len(d.DetachedFields) != 0 {
		t.Fatalf("not cleared by gid: %+v", d.DetachedFields)
	}

	// Kept in a local project: in its export.
	e.must(e.setFields(g, map[string]any{"優先度": "急ぎ"}, false))
	local := e.project("ブログ")
	e.must(e.sections().MoveHere(e.ctx, g, local, ""))
	exp, err := e.desk().Export(e.ctx)
	e.must(err)
	found := false
	for _, p := range exp.Projects {
		if p.Project.GID == local {
			found = len(p.Fields) == 1 && p.Fields[0].FieldGID == "cf9" && p.Fields[0].FieldType == "enum"
		}
	}
	if !found {
		t.Errorf("export of the local project: %+v", exp.Projects)
	}
}

// Deleting a task removes its values (they are in the deleted record only).
func TestDeskFieldsGoneWithTheTask(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"見積もり": 1.0}, false))
	_, err := e.desk().DeleteTask(e.ctx, g)
	e.must(err)
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	var n int
	e.must(db.QueryRowContext(e.ctx, "SELECT count(*) FROM desk_field_values WHERE task_gid = ?", g).Scan(&n))
	if n != 0 {
		t.Errorf("%d values left after the delete", n)
	}
}

// A local-only subtask right under an Asana task takes the fields of that task's projects.
func TestDeskFieldsUnderAsanaTask(t *testing.T) {
	e := deskFieldsEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "寸法", LocalOnly: true, Parent: "t1"})
	e.must(err)
	g := r.GID()
	e.must(e.setFields(g, map[string]any{"優先度": "低"}, false))
	if f, _ := fieldShown(e.detail(g).CustomFields, "優先度"); f.Display != "低" {
		t.Errorf("under t1: %+v", e.detail(g).CustomFields)
	}
	e.noOutbox()
}
