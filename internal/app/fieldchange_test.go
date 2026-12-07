package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// Issue #165 (design 2 章): the changes a dry run shows, their confirm token, and the
// write with it.

// confirmEnv is deskFieldsEnv with t1 and a1 at 優先度 高 (o1) and メモ欄 "A".
func confirmEnv(t *testing.T) *deskEnv {
	e := deskFieldsEnv(t)
	ref := func(g string) *model.Ref { return &model.Ref{GID: g} }
	a := "A"
	var tasks []model.Task
	for _, g := range []string{"t1", "a1"} {
		tasks = append(tasks, model.Task{GID: g, Name: "タスク " + g, Workspace: ref("w1"),
			Memberships: []model.Membership{{Project: ref("p1"), Section: ref("s1")}},
			CustomFields: []model.CustomField{
				{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumValue: &model.EnumOption{GID: "o1", Name: "高"}, DisplayValue: strPtr("高")},
				{GID: "cf3", Name: "メモ欄", ResourceSubtype: "text", TextValue: &a, DisplayValue: &a},
			}})
	}
	e.must(e.st.UpsertTasks(e.ctx, tasks))
	return e
}

func strPtr(s string) *string { return &s }

func floatPtr(f float64) *float64 { return &f }

// fields resolves sets and appends of task g as MCP's update_task does.
func (e *deskEnv) fields(g string, sets map[string]any, appends map[string]string, addOptions bool) []app.FieldValue {
	e.t.Helper()
	rel := e.relations()
	out, err := rel.ResolveFieldsAdding(e.ctx, g, sets, addOptions)
	e.must(err)
	more, err := rel.ResolveAppends(e.ctx, g, "", appends)
	e.must(err)
	return append(out, more...)
}

func (e *deskEnv) plan(g string, sets map[string]any, appends map[string]string) app.FieldPlan {
	e.t.Helper()
	p, err := e.relations().PlanFields(e.ctx, g, e.fields(g, sets, appends, false))
	e.must(err)
	return p
}

func TestFieldPlanShowsBeforeAndAfter(t *testing.T) {
	e := confirmEnv(t)
	p := e.plan("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"})
	if len(p.Changes) != 2 || len(p.Confirm) != 20 {
		t.Fatalf("plan = %+v", p)
	}
	pri, memo := p.Changes[0], p.Changes[1] // in the order of the field gids: cf1, cf3
	if pri.FieldName != "優先度" || pri.Op != app.FieldOpSet || pri.Before != "高" || pri.After != "低" || pri.Unchanged {
		t.Fatalf("優先度 = %+v", pri)
	}
	if memo.FieldName != "メモ欄" || memo.Op != app.FieldOpAppend || memo.Before != "A" || memo.After != "A B" || memo.Unchanged {
		t.Fatalf("メモ欄 = %+v", memo)
	}
	e.noOutbox() // a dry run writes nothing
	if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A" {
		t.Fatalf("メモ欄 written: %+v", f)
	}
}

func TestFieldConfirmTokenChangesWithWhatItCovers(t *testing.T) {
	e := confirmEnv(t)
	base := e.plan("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}).Confirm
	if again := e.plan("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}).Confirm; again != base {
		t.Fatalf("the same changes: %q, then %q", base, again)
	}
	other := map[string]string{
		"after":   e.plan("t1", map[string]any{"優先度": "高"}, map[string]string{"メモ欄": "C"}).Confirm,
		"field":   e.plan("t1", nil, map[string]string{"メモ欄": "B"}).Confirm,
		"task":    e.plan("a1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}).Confirm,
		"op":      e.plan("t1", map[string]any{"優先度": "低", "メモ欄": "A B"}, nil).Confirm, // the same before and after, set
		"unknown": "",
	}
	delete(other, "unknown")
	// before: メモ欄 changed in Asana (a pull)
	a2 := "A2"
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{{GID: "t1", Name: "タスク t1", Workspace: &model.Ref{GID: "w1"},
		Memberships: []model.Membership{{Project: &model.Ref{GID: "p1"}, Section: &model.Ref{GID: "s1"}}},
		CustomFields: []model.CustomField{
			{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumValue: &model.EnumOption{GID: "o1", Name: "高"}, DisplayValue: strPtr("高")},
			{GID: "cf3", Name: "メモ欄", ResourceSubtype: "text", TextValue: &a2, DisplayValue: &a2}}}}))
	other["before"] = e.plan("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}).Confirm
	// before alone: the same set of 見積もり, from empty and from 2
	empty := e.plan("t1", map[string]any{"見積もり": 3}, nil).Confirm
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{{GID: "t1", Name: "タスク t1", Workspace: &model.Ref{GID: "w1"},
		Memberships:  []model.Membership{{Project: &model.Ref{GID: "p1"}, Section: &model.Ref{GID: "s1"}}},
		CustomFields: []model.CustomField{{GID: "cf2", Name: "見積もり", ResourceSubtype: "number", NumberValue: floatPtr(2), DisplayValue: strPtr("2.0")}}}}))
	if two := e.plan("t1", map[string]any{"見積もり": 3}, nil).Confirm; two == empty || two == "" {
		t.Errorf("before alone: %q and %q", empty, two)
	}
	// account: another login
	e.must(e.st.SetMeGID(e.ctx, "someone"))
	other["account"] = e.plan("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}).Confirm
	e.must(e.st.SetMeGID(e.ctx, "me"))
	for what, tok := range other {
		if tok == base || tok == "" {
			t.Errorf("%s: token %q (base %q)", what, tok, base)
		}
	}
}

func TestFieldPlanUnchangedHasNoToken(t *testing.T) {
	e := confirmEnv(t)
	p := e.plan("t1", map[string]any{"優先度": "高"}, map[string]string{"メモ欄": "A"})
	if p.Confirm != "" || len(p.Changes) != 2 || !p.Changes[0].Unchanged || !p.Changes[1].Unchanged {
		t.Fatalf("plan = %+v", p)
	}
	// One unchanged among changes: the token covers both.
	if p := e.plan("t1", map[string]any{"優先度": "高"}, map[string]string{"メモ欄": "B"}); p.Confirm == "" || !p.Changes[0].Unchanged {
		t.Fatalf("plan = %+v", p)
	}
}

func TestFieldPlanUnsentHasNoToken(t *testing.T) {
	for _, state := range []string{"pending", "sending", "conflict"} {
		t.Run(state, func(t *testing.T) {
			e := confirmEnv(t)
			e.must(e.setFields("t1", map[string]any{"優先度": "低"}, false))
			if state != "pending" {
				ops, err := e.st.ListOps(e.ctx)
				e.must(err)
				if state == "sending" {
					ok, err := e.st.BeginSend(e.ctx, ops[0].ID, e.now)
					e.must(err)
					if !ok {
						t.Fatal("not begun")
					}
				} else {
					e.must(e.st.MarkOpConflict(e.ctx, ops[0].ID, map[string]any{"value": "o2", "display": "低"}))
				}
			}
			p := e.plan("t1", map[string]any{"優先度": "高"}, map[string]string{"メモ欄": "B"})
			if p.Confirm != "" || !p.Changes[0].Unsent || p.Changes[1].Unsent {
				t.Fatalf("plan = %+v", p)
			}
		})
	}
}

func TestFieldWriteWithConfirm(t *testing.T) {
	e := confirmEnv(t)
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	rel := e.relations()
	for name, bad := range map[string]string{"other": strings.Repeat("0", 20), "shorter": tok[:19], "longer": tok + "0", "empty": "", "blank": "  "} {
		if err := rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &bad); !errors.Is(err, app.ErrFieldConfirm) {
			t.Fatalf("%s token: %v", name, err)
		}
	}
	e.noOutbox()
	e.must(rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &tok))
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	for _, op := range ops {
		p, err := outbox.PayloadOf[outbox.SetCustomField](op)
		e.must(err)
		if !p.Confirmed {
			t.Fatalf("not confirmed: %+v", p)
		}
		if p.Field == "cf3" && (p.Value != "A B" || len(p.Append) != 1) {
			t.Fatalf("append = %+v", p)
		}
	}
	// Written: the same token again finds the fields unsent.
	if err := rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &tok); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("again: %v", err)
	}
}

func TestFieldWriteWithConfirmRefusedWhenChangedMeanwhile(t *testing.T) {
	e := confirmEnv(t)
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	fields := e.fields("t1", sets, appends, false) // resolved before the TUI changes メモ欄
	e.must(e.setFields("t1", map[string]any{"メモ欄": "TUI"}, false))
	before, err := e.st.ListOps(e.ctx)
	e.must(err)
	if err := e.relations().WriteFields(e.ctx, "t1", fields, &tok); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	after, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(after) != len(before) {
		t.Fatalf("ops %d -> %d", len(before), len(after))
	}
	d := e.detail("t1")
	if f, _ := fieldShown(d.CustomFields, "優先度"); f.Value != "o1" {
		t.Fatalf("優先度 = %+v", f)
	}
	if f, _ := fieldShown(d.CustomFields, "メモ欄"); f.Value != "TUI" {
		t.Fatalf("メモ欄 = %+v", f)
	}
}

func TestFieldConfirmWithNewOption(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	p, err := rel.PlanFields(e.ctx, "t1", e.fields("t1", map[string]any{"優先度": "最優先"}, nil, true))
	e.must(err)
	if len(p.Changes) != 1 || !p.Changes[0].NewOption || p.Changes[0].After != "最優先" || p.Confirm == "" {
		t.Fatalf("plan = %+v", p)
	}
	e.noOutbox()
	e.must(rel.WriteFields(e.ctx, "t1", e.fields("t1", map[string]any{"優先度": "最優先"}, nil, true), &p.Confirm))
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) != 2 || ops[0].Kind != store.OpCreateEnumOption || ops[1].Kind != store.OpSetCustomField {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestFieldPlanRefusesTheSameFieldTwice(t *testing.T) {
	e := confirmEnv(t)
	fields := e.fields("t1", map[string]any{"メモ欄": "X"}, map[string]string{"メモ欄": "B"}, false)
	if _, err := e.relations().PlanFields(e.ctx, "t1", fields); err == nil {
		t.Fatal("no error")
	}
	// Written without a token, too: nothing is written.
	if err := e.relations().WriteFields(e.ctx, "t1", fields, nil); err == nil {
		t.Fatal("write: no error")
	}
	e.noOutbox()
}

func TestResolveAppendsRefusals(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	for name, in := range map[string]map[string]string{
		"not text": {"優先度": "高"},
		"newline":  {"メモ欄": "a\nb"},
		"empty":    {"メモ欄": " "},
		"too long": {"メモ欄": strings.Repeat("x", outbox.MaxAppendBytes+1)},
	} {
		if _, err := rel.ResolveAppends(e.ctx, "t1", "", in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := rel.ResolveAppends(e.ctx, "gh:PVTI_x", "", map[string]string{"メモ欄": "B"}); err == nil {
		t.Error("a GitHub item: no error")
	}
}

func TestFieldAppendWithoutConfirm(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	e.must(rel.WriteFields(e.ctx, "t1", e.fields("t1", nil, map[string]string{"メモ欄": "B"}, false), nil))
	if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A B" {
		t.Fatalf("メモ欄 = %+v", f)
	}
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if p, _ := outbox.PayloadOf[outbox.SetCustomField](ops[0]); len(ops) != 1 || p.Confirmed || len(p.Append) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
}

// A local-only task's local values: the same plan and checks, nothing in the outbox.
func TestFieldConfirmOnDeskTask(t *testing.T) {
	e := confirmEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "棚を測る", LocalOnly: true, Project: "新居"})
	e.must(err)
	g := r.GID()
	e.must(e.setFields(g, map[string]any{"メモ欄": "A"}, false))
	rel := e.relations()
	appends := map[string]string{"メモ欄": "B"}
	p := e.plan(g, map[string]any{"見積もり": 3}, appends)
	if p.Confirm == "" || len(p.Changes) != 2 {
		t.Fatalf("plan = %+v", p)
	}
	fields := e.fields(g, map[string]any{"見積もり": 3}, appends, false)
	e.must(e.setFields(g, map[string]any{"メモ欄": "C"}, false)) // changed meanwhile
	if err := rel.WriteFields(e.ctx, g, fields, &p.Confirm); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	if f, _ := fieldShown(e.detail(g).CustomFields, "見積もり"); f.Value != nil {
		t.Fatalf("見積もり written: %+v", f)
	}
	p = e.plan(g, map[string]any{"見積もり": 3}, appends)
	e.must(rel.WriteFields(e.ctx, g, e.fields(g, map[string]any{"見積もり": 3}, appends, false), &p.Confirm))
	d := e.detail(g)
	if f, _ := fieldShown(d.CustomFields, "メモ欄"); f.Value != "C B" {
		t.Fatalf("メモ欄 = %+v", f)
	}
	if f, _ := fieldShown(d.CustomFields, "見積もり"); f.Value != 3.0 {
		t.Fatalf("見積もり = %+v", f)
	}
	e.noOutbox()
	if _, err := rel.ResolveAppends(e.ctx, g, "", map[string]string{"優先度": "高"}); err == nil {
		t.Fatal("append to an enum: no error")
	}
}
