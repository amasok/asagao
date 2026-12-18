package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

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
