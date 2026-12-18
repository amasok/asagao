package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/richtext"
)

// A person changes an approval before approving it (Issue #294 段 3, design-edit.md 3 章):
// app.Approvals.Edit and Exclude with the TUI's context, a real store and a fake Asana.

// 6a: the due date changed is what Asana gets once approved.
func TestApprovalEditSendsThePersonsValue(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"})
	if err != nil || changed {
		t.Fatalf("edit = %v %v", changed, err)
	}
	// the screen shown before the change no longer approves
	res, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)})
	if err != nil || len(res.Changed) != 1 {
		t.Fatalf("approve the old screen = %+v %v", res, err)
	}
	e.approve()
	e.push()
	if e.fake.due != "2026-12-26" {
		t.Errorf("Asana's due = %q", e.fake.due)
	}
}

// Relative dates are made absolute; a bad one, an empty name or completed that is not a
// truth value is refused and nothing changes.
func TestApprovalEditChecksValues(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24", "name": "AI の名前", "completed": true}, e.now)
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	shown := app.EditDoc{"due_on": "2026-12-24", "name": "AI の名前", "completed": "true"}
	for name, after := range map[string]app.EditDoc{
		"date":      {"due_on": "12/24"},
		"name":      {"name": "  "},
		"completed": {"completed": "maybe"},
	} {
		if _, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, shown, after); err == nil {
			t.Errorf("%s taken", name)
		}
	}
	if _, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, shown, app.EditDoc{"due_on": "tomorrow"}); err != nil {
		t.Fatal(err)
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if got := rec.Ops[0].Payload["due_on"]; got != "2026-12-15" {
		t.Errorf("due = %v", got)
	}
	if rec.Ops[0].Payload["name"] != "AI の名前" || rec.Ops[0].Payload["completed"] != true {
		t.Errorf("other fields changed: %+v", rec.Ops[0].Payload)
	}
}

// A description changed is written as rich text again; the agent's stays as it was.
func TestApprovalEditNotes(t *testing.T) {
	e := newApvEnv(t)
	e.apv.Text = richtext.Converter{}
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"html_notes": "<body>AI</body>", "notes": "AI"}, e.now)
	})
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, app.EditDoc{"notes": "AI"}, app.EditDoc{"notes": "人の **説明**"}); err != nil {
		t.Fatal(err)
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	p := rec.Ops[0].Payload
	if h, _ := p["html_notes"].(string); h != "<body>人の <strong>説明</strong></body>" || p["notes"] != "人の 説明" {
		t.Errorf("payload = %+v", p)
	}
	if a := rec.Edits.Entries["1"].AgentAfter; a["html_notes"] != "<body>AI</body>" || a["notes"] != "AI" {
		t.Errorf("agent = %+v", a)
	}
}

// 9: an agent's entry point changes nothing, nor takes out.
func TestApprovalEditRefusesAgents(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	agent := audit.WithWho(context.Background(), audit.Who{By: "mcp:x"})
	if _, err := e.apv.Edit(agent, app.ShownOf(sc), 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"}); !errors.Is(err, approval.ErrNotHuman) {
		t.Errorf("edit = %v", err)
	}
	if _, err := e.apv.ExcludeClosure(agent, apvID, []int{1}); !errors.Is(err, approval.ErrNotHuman) {
		t.Errorf("closure = %v", err)
	}
	rng, err := e.apv.ExcludeClosure(e.ctx, apvID, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Exclude(agent, app.ShownOf(sc), rng); !errors.Is(err, approval.ErrNotHuman) {
		t.Errorf("exclude = %v", err)
	}
}
