package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on Issue #151 段 4b: the values sent with a placed task.

func (e *sendEnv) createCF(name string) map[string]any {
	e.t.Helper()
	c := e.created()[name]
	if c == nil {
		e.t.Fatalf("Asana got no %q: %+v", name, e.created())
	}
	cf, _ := c["custom_fields"].(map[string]any)
	return cf
}

// The type of a field changed (enum → text) after the value was set: not sent.
func TestSendPlacedAttackFieldTypeChanged(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "メモ欄": "壁際"}, false))
	s := fieldSettings(true)
	s[0].CustomField.ResourceSubtype = "text"
	s[0].CustomField.EnumOptions = nil
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", s))
	e.send(app.DeskSendInput{GID: g})
	e.push(true)
	cf := e.createCF("棚")
	if _, ok := cf["cf1"]; ok || cf["cf3"] != "壁際" {
		t.Errorf("custom_fields %+v", cf)
	}
}

// A read-only field and a field removed from the project: dropped, with their reasons.
func TestSendPlacedAttackReadOnlyAndRemoved(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "メモ欄": "壁際", "見積もり": 3.0}, false))
	s := fieldSettings(true)
	s[1].CustomField.IsValueReadOnly = true
	s = slices.DeleteFunc(s, func(x model.CustomFieldSetting) bool { return x.CustomField.GID == "cf2" })
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", s))
	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, nil)
	e.must(err)
	got := map[string]string{}
	for _, f := range pv.DryRun.DroppedFields {
		got[f.FieldGID] = f.Reason
	}
	if got["cf3"] != desk.DroppedReadOnly || len(got) != 2 || got["cf2"] == "" {
		t.Fatalf("dropped %+v", pv.DryRun.DroppedFields)
	}
	e.send(app.DeskSendInput{GID: g})
	e.push(true)
	cf := e.createCF("棚")
	if len(cf) != 1 || cf["cf1"] != "o1" {
		t.Errorf("custom_fields %+v", cf)
	}
	n := e.memoNotes("棚")
	if !strings.Contains(n, "メモ欄: 壁際 (変えられないフィールド)") {
		t.Errorf("memo %q", n)
	}
}

// people and multi_enum go as lists of gids.
func TestSendPlacedAttackPeopleMultiEnum(t *testing.T) {
	e := newSendEnv(t)
	e.bigFields(3)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"複数": []any{"選択0", "選択2"}, "担当者": []any{"人1"}}, false))
	e.send(app.DeskSendInput{GID: g})
	e.push(true)
	cf := e.createCF("棚")
	if m, _ := cf["cfm"].([]any); !slices.Equal(anyStrings(m), []string{"mo0", "mo2"}) {
		t.Errorf("multi_enum %+v", cf)
	}
	if m, _ := cf["cf4"].([]any); !slices.Equal(anyStrings(m), []string{"u1"}) {
		t.Errorf("people %+v", cf)
	}
}

// A multi_enum option gone: the whole field is dropped, not half of it.
func TestSendPlacedAttackMultiEnumOptionGone(t *testing.T) {
	e := newSendEnv(t)
	e.bigFields(3)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"複数": []any{"選択0", "選択2"}}, false))
	s := fieldSettings(true)
	off := false
	opts := []model.EnumOption{{GID: "mo0", Name: "選択0"}, {GID: "mo1", Name: "選択1"}, {GID: "mo2", Name: "選択2", Enabled: &off}}
	s = append(s, model.CustomFieldSetting{CustomField: model.CustomField{GID: "cfm", Name: "複数", ResourceSubtype: "multi_enum", EnumOptions: opts}})
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", s))
	e.send(app.DeskSendInput{GID: g})
	e.push(true)
	if cf := e.createCF("棚"); cf["cfm"] != nil {
		t.Errorf("custom_fields %+v", cf)
	}
}

// Sending twice makes one create, with the values once.
func TestSendPlacedAttackTwiceOnce(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	sub := e.task(desk.NewTask{Name: "幅", ParentGID: g})
	e.must(e.setFields(sub, map[string]any{"優先度": "低"}, false))
	e.send(app.DeskSendInput{GID: g})
	second := e.send(app.DeskSendInput{GID: g})
	if !second.Already {
		t.Errorf("second send %+v", second)
	}
	e.push(true)
	e.send(app.DeskSendInput{GID: g, WithSubtaskFields: true})
	e.push(true)
	n := 0
	for _, r := range e.srv.Requests() {
		if r.Method == "POST" && (r.Path == "/tasks" || strings.HasSuffix(r.Path, "/subtasks")) {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d creates", n)
	}
	if k := strings.Count(e.memoNotes("幅"), "ローカルの値"); k != 1 {
		t.Errorf("memo kept the values %d times: %q", k, e.memoNotes("幅"))
	}
}

// A sub-subtask with with_subtask_fields goes in the project of its values too.
func TestSendPlacedAttackDeepSubtaskWithFields(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	sub := e.task(desk.NewTask{Name: "幅", ParentGID: g})
	deep := e.task(desk.NewTask{Name: "上段", ParentGID: sub})
	e.must(e.setFields(deep, map[string]any{"優先度": "高"}, false))
	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true, WithSubtaskFields: true}, nil)
	e.must(err)
	if p := pv.DryRun; len(p.SubtaskProjects) != 1 || p.SubtaskProjects[0].TaskGID != deep || len(p.DroppedFields) != 0 {
		t.Fatalf("dry run %+v", p)
	}
	if e.opsOf("create_task") != 0 {
		t.Fatal("dry run queued")
	}
	e.send(app.DeskSendInput{GID: g, WithSubtaskFields: true})
	e.push(true)
	c := e.created()["上段"]
	if c == nil || !slices.Equal(anyStrings(c["projects"]), []string{"p1"}) {
		t.Fatalf("Asana got %+v", c)
	}
	if cf := e.createCF("上段"); cf["cf1"] != "o1" {
		t.Errorf("custom_fields %+v", cf)
	}
}

// Asana's error names another field whose gid contains this one's (cf1 in cf10), and a
// text value that is a word of the message: neither is named.
func TestSendPlacedAttackRefusedNamesOnlyTheField(t *testing.T) {
	e := newSendEnv(t)
	s := fieldSettings(true)
	s = append(s, model.CustomFieldSetting{CustomField: model.CustomField{GID: "cf10", Name: "番号", ResourceSubtype: "number"}})
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", s))
	g := e.placedTask("机")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "番号": 1.0, "メモ欄": "invalid"}, false))
	e.fake.refuse["机"] = 400
	e.fake.refuseMsg["机"] = "custom_fields: cf10 is not a valid value"
	e.send(app.DeskSendInput{GID: g})
	rep := e.push(true)
	said := ""
	if rep.Result != nil {
		for _, d := range rep.Result.Discarded {
			said += d.Summary
		}
	}
	ds, err := e.st.PendingDiscards(e.ctx)
	e.must(err)
	for _, d := range ds {
		said += d.Summary
	}
	if !strings.Contains(said, "番号") {
		t.Fatalf("discard says %q", said)
	}
	if strings.Contains(said, "優先度") || strings.Contains(said, "メモ欄") {
		t.Errorf("discard names the wrong fields: %q", said)
	}
}

// A text value that happens to be a word of Asana's message does not make the field the cause.
func TestSendPlacedAttackRefusedTextValueInMessage(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("机")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "メモ欄": "enum option"}, false))
	e.fake.refuse["机"] = 400
	e.fake.refuseMsg["机"] = "enum_value: o1 is not a valid enum option for custom field cf1"
	e.send(app.DeskSendInput{GID: g})
	rep := e.push(true)
	said := ""
	if rep.Result != nil {
		for _, d := range rep.Result.Discarded {
			said += d.Summary
		}
	}
	if strings.Contains(said, "メモ欄") {
		t.Errorf("discard names the text field: %q", said)
	}
}

// A 400 that names no field: the generic words, and the task is back on the desk with no
// memo of kept values made.
func TestSendPlacedAttackRefusedUnnamed(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("机")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	sub := e.task(desk.NewTask{Name: "脚", ParentGID: g})
	e.must(e.setFields(sub, map[string]any{"優先度": "低"}, false))
	e.fake.refuse["机"] = 400
	e.fake.refuseMsg["机"] = "something else"
	e.send(app.DeskSendInput{GID: g})
	rep := e.push(true)
	said := ""
	if rep.Result != nil {
		for _, d := range rep.Result.Discarded {
			said += d.Summary
		}
	}
	ds, err := e.st.PendingDiscards(e.ctx)
	e.must(err)
	for _, d := range ds {
		said += d.Summary
	}
	if !strings.Contains(said, "ローカルの値のどれかを") {
		t.Errorf("discard says %q", said)
	}
	if r := e.record(g); r.SentTo != "" {
		t.Errorf("not back: %+v", r)
	}
	if n := e.memoNotes("机"); strings.Contains(n, "ローカルの値 (Asana") {
		t.Errorf("a memo for a task never sent: %q", n)
	}
}

// The Asana task a subtask hangs on is gone from the cache: it needs a destination.
func TestSendAnchoredSubtaskParentGone(t *testing.T) {
	e := fieldSendEnv(t)
	sub := e.task(desk.NewTask{Name: "再現する", ParentGID: "t1"})
	_, err0 := e.st.DeleteGoneTasks(e.ctx, []string{"t1"})
	e.must(err0)
	_, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: sub, DryRun: true}, nil)
	if !errors.Is(err, app.ErrSendPlaceGone) {
		t.Errorf("parent gone: %v", err)
	}
	if e.opsOf("create_task") != 0 {
		t.Error("queued")
	}
}

// Control characters in names and values do not reach the dry run or the memo.
func TestSendPlacedAttackTermsafe(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚\x1b[31m")
	sub := e.task(desk.NewTask{Name: "幅\x1b]0;x\x07", ParentGID: g})
	e.must(e.setFields(sub, map[string]any{"メモ欄": "赤\x1b[2J"}, false))
	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, nil)
	e.must(err)
	for _, f := range pv.DryRun.DroppedFields {
		for _, s := range []string{f.TaskName, f.Display, f.Field} {
			if strings.ContainsAny(s, "\x1b\x07") {
				t.Errorf("control character in %+v", f)
			}
		}
	}
	e.send(app.DeskSendInput{GID: g})
	e.push(true)
	for _, name := range []string{"幅", "幅]0;x"} {
		if n := e.memoNotes(name); strings.ContainsAny(n, "\x1b\x07") {
			t.Errorf("memo %q", n)
		}
	}
}

// Without a destination and with the sections list gone for the project (project not in
// cache), the dry run and the send both refuse and queue nothing.
func TestSendPlacedAttackNoDestinationWithProjectGiven(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	// an explicit destination wins over where it is placed
	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, Project: "p2", DryRun: true}, nil)
	e.must(err)
	if len(pv.DryRun.DroppedFields) != 1 {
		t.Errorf("to p2 %+v", pv.DryRun)
	}
	if e.opsOf("create_task") != 0 {
		t.Error("queued")
	}
}
