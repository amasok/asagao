package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
)

// A create's custom fields, one changed and one added by a person: u on one puts back only
// that one (the agent's value, or none for the one added), not the other.
func TestApprovalEditRevertOneCreateField(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P1", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	enum := func(gid, name string, opts ...string) asana.CustomFieldSetting {
		f := asana.CustomFieldSetting{CustomField: asana.CustomField{GID: gid, Name: name, ResourceSubtype: "enum", Type: "enum"}}
		for _, o := range opts {
			f.CustomField.EnumOptions = append(f.CustomField.EnumOptions, asana.EnumOption{GID: o, Name: o})
		}
		return f
	}
	if err := e.st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{enum("cf1", "優先度", "o1", "o2"), enum("cf2", "大きさ", "s1", "s2")}); err != nil {
		t.Fatal(err)
	}
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1",
			Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}}}, e.now)
		return err
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1,
		After: app.EditDoc{"custom_fields.cf1": "o2", "custom_fields.cf2": "s1"}}); err != nil {
		t.Fatal(err)
	}
	cf := func() map[string]any {
		rec, _ := e.st.GetApprovalRecord(ctx, apvID)
		m, _ := rec.Ops[0].Payload["custom_fields"].(map[string]any)
		return m
	}
	if m := cf(); m["cf1"] != "o2" || m["cf2"] != "s1" {
		t.Fatalf("custom_fields = %v", m)
	}
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, Revert: []string{"custom_fields.cf2"}}); err != nil {
		t.Fatal(err)
	}
	if m := cf(); m["cf1"] != "o2" || m["cf2"] != nil {
		t.Fatalf("after u on cf2: %v", m)
	}
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, Revert: []string{"custom_fields.cf1"}}); err != nil {
		t.Fatal(err)
	}
	if m := cf(); m["cf1"] != "o1" || len(m) != 1 {
		t.Fatalf("after u on cf1: %v", m)
	}
	if rec, _ := e.st.GetApprovalRecord(ctx, apvID); rec.Edits.ChangedEntry(1) {
		t.Errorf("edits = %+v", rec.Edits.Entries)
	}
}

// Stage 4a of Issue #294 (design-fields.md 6 章): fields removed, put back at the agent's
// value and added, as the read path shows them.

func fieldOf(t *testing.T, d readmodel.ApprovalDetail, seq int, name string) (readmodel.ApprovalFieldView, bool) {
	t.Helper()
	for _, op := range d.Ops {
		if op.Seq != seq {
			continue
		}
		for _, f := range op.Fields {
			if f.Name == name {
				return f, true
			}
		}
	}
	return readmodel.ApprovalFieldView{}, false
}

// 12d: a due date removed is shown removed with the agent's value; put back at the agent's
// value (u), the approval shows what the agent wrote and its fingerprint is as before.
func TestApprovalEditRemoveAndRevert(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24", "name": "AI の名前"}, e.now)
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	fp := sc.Approval.Fingerprint
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, Remove: []string{"due_on"}}); err != nil {
		t.Fatal(err)
	}
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := fieldOf(t, d, 1, "due_on"); !ok || !f.RemovedByHuman || f.AgentAfter != "2026-12-24" {
		t.Errorf("due_on = %+v %v", f, ok)
	}
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, Revert: []string{"due_on"}}); err != nil {
		t.Fatal(err)
	}
	d, _ = e.apv.Show(e.ctx, apvID)
	if f, ok := fieldOf(t, d, 1, "due_on"); !ok || f.RemovedByHuman || f.AgentAfter != nil || f.After != "2026-12-24" {
		t.Errorf("due_on = %+v %v", f, ok)
	}
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	if sc.Approval.Fingerprint != fp {
		t.Error("fingerprint not as before")
	}
}

// 12a: a description added to an update is written as rich text and shown as added by a
// person, without an agent's value.
func TestApprovalEditAddNotes(t *testing.T) {
	e := newApvEnv(t)
	e.apv.Text = richtext.Converter{}
	e.queueDue("2026-12-24")
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, After: app.EditDoc{"notes": "人が **足した**"}}); err != nil {
		t.Fatal(err)
	}
	d, _ := e.apv.Show(e.ctx, apvID)
	f, ok := fieldOf(t, d, 1, "html_notes")
	if !ok || !f.AddedByHuman || f.AgentAfter != nil || f.After != "<body>人が <strong>足した</strong></body>" {
		t.Errorf("html_notes = %+v %v", f, ok)
	}
	if !d.Edited {
		t.Error("not edited")
	}
}
