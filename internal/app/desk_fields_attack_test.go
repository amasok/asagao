package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on Issue #151 stage 3a: local values of Asana's custom fields on local-only tasks.

func (e *deskEnv) placedTask(name string) string {
	e.t.Helper()
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: name, LocalOnly: true, Project: "新居"})
	e.must(err)
	return r.GID()
}

// bigFields adds to p1 a multi_enum with n options (cfm), and people users u0..u(n-1).
func (e *deskEnv) bigFields(n int) {
	e.t.Helper()
	opts := make([]model.EnumOption, n)
	for i := range opts {
		opts[i] = model.EnumOption{GID: fmt.Sprintf("mo%d", i), Name: fmt.Sprintf("選択%d", i)}
	}
	s := fieldSettings(true)
	s = append(s, model.CustomFieldSetting{CustomField: model.CustomField{GID: "cfm", Name: "複数", ResourceSubtype: "multi_enum", EnumOptions: opts}})
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", s))
	for i := 0; i < n; i++ {
		e.must(e.st.UpsertUser(e.ctx, asana.User{GID: fmt.Sprintf("u%d", i), Name: fmt.Sprintf("人%d", i)}))
	}
}

func TestDeskFieldsAttackLimitsExact(t *testing.T) {
	e := deskFieldsEnv(t)
	e.bigFields(desk.MaxFieldItems + 1)
	g := e.placedTask("棚")
	pick := func(prefix string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("%s%d", prefix, i)
		}
		return out
	}
	for _, tc := range []struct{ field, prefix string }{{"cfm", "mo"}, {"cf4", "u"}} {
		if _, err := e.relations().SetFieldHere(e.ctx, g, tc.field, pick(tc.prefix, desk.MaxFieldItems)); err != nil {
			t.Errorf("%s: exactly %d refused: %v", tc.field, desk.MaxFieldItems, err)
		}
		if _, err := e.relations().SetFieldHere(e.ctx, g, tc.field, pick(tc.prefix, desk.MaxFieldItems+1)); err == nil {
			t.Errorf("%s: %d taken", tc.field, desk.MaxFieldItems+1)
		}
		// 50 distinct, repeated: still 50 without repeats.
		rep := append(pick(tc.prefix, desk.MaxFieldItems), pick(tc.prefix, desk.MaxFieldItems)...)
		if _, err := e.relations().SetFieldHere(e.ctx, g, tc.field, rep); err != nil {
			t.Errorf("%s: 50 distinct with repeats refused: %v", tc.field, err)
		}
	}
	// Text: counted in characters, not bytes; 4-byte characters too.
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf3", strings.Repeat("😀", desk.MaxFieldText)); err != nil {
		t.Errorf("exact text of 4-byte chars: %v", err)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf3", strings.Repeat("😀", desk.MaxFieldText+1)); err == nil {
		t.Error("text one over taken")
	}
	// The JSON limit: people with long gids (each in the cache).
	long := strings.Repeat("x", 600)
	var ids []string
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("%s%d", long, i)
		e.must(e.st.UpsertUser(e.ctx, asana.User{GID: id, Name: "長"}))
		ids = append(ids, id)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf4", ids); err == nil || !strings.Contains(err.Error(), "大きすぎます") {
		t.Errorf("over 16 KiB of JSON: %v", err)
	}
	// Whatever was refused wrote nothing but the last good one.
	e.noOutbox()
}

// A bad second field rolls back the first, whatever the order, and a clear too.
func TestDeskFieldsAttackAtomic(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"メモ欄": "元"}, false))
	err := e.desk().SetFields(e.ctx, g, []app.FieldValue{
		{Field: readmodel.CustomFieldView{GID: "cf3"}, Value: nil}, // clear
		{Field: readmodel.CustomFieldView{GID: "cf2"}, Value: "not a number"},
	})
	if err == nil {
		t.Fatal("bad value taken")
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "メモ欄"); f.Display != "元" {
		t.Errorf("clear was not rolled back: %+v", f)
	}
	err = e.desk().SetFields(e.ctx, g, []app.FieldValue{
		{Field: readmodel.CustomFieldView{GID: "cf2"}, Value: 7.0},
		{Field: readmodel.CustomFieldView{GID: "cf-nowhere"}, Value: "x"},
	})
	if !errors.Is(err, store.ErrFieldNotHere) {
		t.Errorf("a field of elsewhere: %v", err)
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Value != nil {
		t.Errorf("half written: %+v", f)
	}
	if rec := e.record(g); rec.ChangedBy != deskBy {
		t.Errorf("by %q", rec.ChangedBy)
	}
}

// Control characters in the field and option names, in a text value and in a person's name
// never reach the views.
func TestDeskFieldsAttackTermsafe(t *testing.T) {
	e := newDeskEnv(t)
	esc := "\x1b[31m"
	e.must(e.st.UpsertUser(e.ctx, asana.User{GID: "ux", Name: "人" + esc + "赤\x07"}))
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cfa", Name: "名前" + esc + "X\u009b", ResourceSubtype: "enum",
			EnumOptions: []model.EnumOption{{GID: "oa", Name: "選" + esc + "択‮"}}}},
		{CustomField: model.CustomField{GID: "cfb", Name: "文", ResourceSubtype: "text"}},
		{CustomField: model.CustomField{GID: "cfc", Name: "人", ResourceSubtype: "people"}},
	}))
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"文": "a" + esc + "b\x00c\u009d"}, false))
	_, err := e.relations().SetFieldHere(e.ctx, g, "cfa", "oa")
	e.must(err)
	_, err = e.relations().SetFieldHere(e.ctx, g, "cfc", []string{"ux"})
	e.must(err)
	bad := func(s string) bool { return strings.ContainsAny(s, "\x1b\x07\x00\u009b\u009d‮") }
	check := func(fs []readmodel.CustomFieldView) {
		for _, f := range fs {
			if bad(f.Name) || bad(f.Display) {
				t.Errorf("control chars in %q / %q", f.Name, f.Display)
			}
			for _, o := range f.Options {
				if bad(o.Name) {
					t.Errorf("control chars in option %q", o.Name)
				}
			}
		}
	}
	check(e.detail(g).CustomFields)
	// Detached too: the field leaves the project.
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", nil))
	d := e.detail(g)
	if len(d.DetachedFields) != 3 {
		t.Fatalf("detached: %+v", d.DetachedFields)
	}
	check(d.DetachedFields)
	// The export is a file for a person: the stored display is clean as well.
	exp, err := e.desk().Export(e.ctx)
	e.must(err)
	for _, p := range exp.Placed {
		for _, f := range p.Fields {
			if bad(f.Display) {
				t.Errorf("export display %q", f.Display)
			}
		}
	}
}

// Delete, restore, export: the values come and go with the task, whoever wrote them.
func TestDeskFieldsAttackRoundTrip(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	sub := e.task(desk.NewTask{ParentGID: g, Name: "幅"})
	e.must(e.setFields(g, map[string]any{"優先度": "高", "メモ欄": "x"}, false))
	e.must(e.setFields(sub, map[string]any{"見積もり": 4}, false))
	before := e.detail(g).CustomFields
	subBefore := e.detail(sub).CustomFields

	if _, err := e.desk().DeleteTask(e.ctx, g); err != nil {
		t.Fatal(err)
	}
	var n int
	for _, tbl := range []string{"desk_field_values"} {
		_ = tbl
	}
	exp, err := e.desk().Export(e.ctx)
	e.must(err)
	for _, p := range exp.Placed {
		if len(p.Fields) != 0 {
			t.Errorf("deleted task's values still in the export: %+v", p.Fields)
		}
		n += len(p.Tasks)
	}
	if n != 0 {
		t.Errorf("deleted tasks in export: %d", n)
	}
	// A new task with the deleted one's name does not take its values.
	other := e.placedTask("棚")
	if len(e.detail(other).CustomFields) == 0 {
		t.Fatal("no fields offered")
	}
	for _, f := range e.detail(other).CustomFields {
		if f.Value != nil {
			t.Errorf("a new task has a value: %+v", f)
		}
	}
	if _, err := e.desk().Restore(e.ctx, g); err != nil {
		t.Fatal(err)
	}
	after := e.detail(g).CustomFields
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("round trip:\n%+v\n%+v", before, after)
	}
	if fmt.Sprint(subBefore) != fmt.Sprint(e.detail(sub).CustomFields) {
		t.Errorf("subtask round trip:\n%+v\n%+v", subBefore, e.detail(sub).CustomFields)
	}
	exp, err = e.desk().Export(e.ctx)
	e.must(err)
	var fields []readmodel.DeskFieldRow
	for _, p := range exp.Placed {
		fields = append(fields, p.Fields...)
	}
	if len(fields) != 3 {
		t.Fatalf("export fields: %+v", fields)
	}
	for _, f := range fields {
		if f.ChangedBy != deskBy {
			t.Errorf("changed_by %q", f.ChangedBy)
		}
	}
	e.noOutbox()
}

// A detached value: by name, by gid (also when the definition itself is gone) and when the
// type changed; only clearing works.
func TestDeskFieldsAttackDetached(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"見積もり": 2, "メモ欄": "x", "優先度": "高"}, false))

	// 見積もり: field removed from the project; メモ欄: definition deleted; 優先度: changed type.
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "number"}},
		{CustomField: model.CustomField{GID: "cf4", Name: "担当者", ResourceSubtype: "people"}},
	}))
	e.sql("DELETE FROM custom_fields WHERE gid = 'cf3'")
	d := e.detail(g)
	if len(d.DetachedFields) != 3 {
		t.Fatalf("detached: %+v / %+v", d.CustomFields, d.DetachedFields)
	}
	for _, f := range d.DetachedFields {
		if f.Editable {
			t.Errorf("detached editable: %+v", f)
		}
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf3", "y"); !errors.Is(err, store.ErrFieldNotHere) {
		t.Errorf("a gone definition took a value: %v", err)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, g, "cf1", "y"); err == nil {
		t.Error("a changed-type field took a wrong-typed value")
	}
	// By name (a left field), by gid (a gone definition), by name (changed type).
	e.must(e.setFields(g, map[string]any{"見積もり": nil}, false))
	e.must(e.setFields(g, map[string]any{"cf3": nil}, false))
	e.must(e.setFields(g, map[string]any{"優先度": nil}, false))
	if d := e.detail(g); len(d.DetachedFields) != 0 {
		t.Errorf("not all cleared: %+v", d.DetachedFields)
	}
	e.noOutbox()
}

// A detached value comes back when the field comes back; a disabled option stays as written.
func TestDeskFieldsAttackReattach(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"見積もり": 2}, false))
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(false)))
	if len(e.detail(g).DetachedFields) != 1 {
		t.Fatal("not detached")
	}
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(true)))
	d := e.detail(g)
	if len(d.DetachedFields) != 0 {
		t.Errorf("still detached: %+v", d.DetachedFields)
	}
	if f, _ := fieldShown(d.CustomFields, "見積もり"); f.Display != "2.0" {
		t.Errorf("not back: %+v", f)
	}
}

// Fields of the Asana task a subtask hangs on: the task's own and its projects', and only
// those; a sub-subtask takes the same.
func TestDeskFieldsAttackUnderAsanaTask(t *testing.T) {
	e := deskFieldsEnv(t)
	txt := "元"
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "t9", Name: "独立", Workspace: &asana.Ref{GID: "w1"},
		CustomFields: []model.CustomField{{GID: "cf9", Name: "個別", ResourceSubtype: "text", TextValue: &txt}}}}))
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "寸法", LocalOnly: true, Parent: "t9"})
	e.must(err)
	g := r.GID()
	sub := e.task(desk.NewTask{ParentGID: g, Name: "さらに"})
	for _, x := range []string{g, sub} {
		if _, err := e.relations().SetFieldHere(e.ctx, x, "cf9", "ローカル"); err != nil {
			t.Fatalf("own field of the Asana task on %s: %v", x, err)
		}
		if _, err := e.relations().SetFieldHere(e.ctx, x, "cf1", "o1"); !errors.Is(err, store.ErrFieldNotHere) {
			t.Errorf("a field of a project t9 is not in (%s): %v", x, err)
		}
	}
	// The Asana task's own value is untouched, and nothing queued.
	e.noOutbox()
	// Under t1 (in p1): p1's fields, not t9's.
	r, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "寸法", LocalOnly: true, Parent: "t1"})
	e.must(err)
	if _, err := e.relations().SetFieldHere(e.ctx, r.GID(), "cf9", "x"); !errors.Is(err, store.ErrFieldNotHere) {
		t.Errorf("t9's field under t1: %v", err)
	}
	// A name given resolves among the fields of the task only.
	if err := e.setFields(g, map[string]any{"個別": "名前で"}, false); err != nil {
		t.Errorf("by name: %v", err)
	}
	if err := e.setFields(g, map[string]any{"優先度": "高"}, false); err == nil {
		t.Error("a field of another place resolved by name")
	}
}

// Desk.SetFields itself refuses an option to add (whoever calls it), writing nothing.
func TestDeskFieldsAttackSetFieldsNewOption(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	err := e.desk().SetFields(e.ctx, g, []app.FieldValue{
		{Field: readmodel.CustomFieldView{GID: "cf2"}, Value: 1.0},
		{Field: readmodel.CustomFieldView{GID: "cf1"}, Value: "o1", NewOptions: []string{"新"}},
	})
	var u *app.DeskUnsupportedError
	if !errors.As(err, &u) {
		t.Fatalf("new option: %v", err)
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Value != nil {
		t.Errorf("written: %+v", f)
	}
}

// A read-only field and a formula are refused; a person must be in the cache.
func TestDeskFieldsAttackReadOnly(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", []model.CustomFieldSetting{
		{CustomField: model.CustomField{GID: "cfr", Name: "計算", ResourceSubtype: "number", IsValueReadOnly: true}},
		{CustomField: model.CustomField{GID: "cff", Name: "式", ResourceSubtype: "number", IsFormulaField: true}},
		{CustomField: model.CustomField{GID: "cfi", Name: "ID", ResourceSubtype: "custom_id", RepresentationType: "custom_id", IDPrefix: "RC"}},
	}))
	g := e.placedTask("棚")
	for _, f := range []string{"cfr", "cff", "cfi"} {
		if _, err := e.relations().SetFieldHere(e.ctx, g, f, 1.0); err == nil {
			t.Errorf("%s took a value", f)
		}
	}
	e.noOutbox()
}

// Asana tasks keep going through the outbox, including from a project that has local-only
// tasks with values, and a desk task's gid never takes the Asana path.
func TestDeskFieldsAttackAsanaStillQueued(t *testing.T) {
	e := deskFieldsEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"見積もり": 1}, false))
	e.noOutbox()
	if err := e.setFields("t1", map[string]any{"見積もり": 5}, false); err != nil {
		t.Fatal(err)
	}
	if e.unsent() != 1 {
		t.Errorf("outbox: %d", e.unsent())
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Display != "1.0" {
		t.Errorf("the local value was changed by the Asana task's: %+v", f)
	}
	// And the other way: adding an option is still allowed for Asana tasks.
	if _, err := e.relations().ResolveFieldsAdding(e.ctx, "t1", map[string]any{"優先度": "新しい"}, true); err != nil {
		t.Errorf("add option on an Asana task: %v", err)
	}
}

// A local-only task not placed (a local project) refuses custom fields in words, and a
// local project's subtask of a placed one is placed too.
func TestDeskFieldsAttackNotPlaced(t *testing.T) {
	e := deskFieldsEnv(t)
	local := e.task(desk.NewTask{ProjectGID: e.project("ブログ"), Name: "下書き"})
	for _, in := range []map[string]any{{"優先度": "高"}, {"優先度": nil}, {"x": ""}} {
		err := e.setFields(local, in, false)
		var u *app.DeskUnsupportedError
		if !errors.As(err, &u) || !errors.Is(err, app.ErrDeskUnsupported) {
			t.Errorf("%v: %v", in, err)
		}
	}
	if err := e.setFields(local, map[string]any{}, false); err != nil {
		t.Errorf("empty: %v", err)
	}
	if _, err := e.relations().SetFieldHere(e.ctx, local, "cf1", "o1"); err == nil {
		t.Error("a local project's task took a value")
	}
	e.noOutbox()
}
