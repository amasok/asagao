package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4a attacks: the new entry points refuse everyone but the TUI, and refused input
// writes nothing.

func TestAttackFieldEditsRefuseEveryoneButTUI(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	shown := app.ShownOf(sc)
	ctxs := map[string]context.Context{
		"mcp":      audit.WithWho(context.Background(), audit.Who{By: "mcp:x"}),
		"cli":      audit.WithWho(context.Background(), audit.Who{By: "cli:agent"}),
		"web":      audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb}),
		"internal": audit.Internal(e.ctx),
		"managing": approval.Managing(e.ctx),
		"decided":  approval.WithDecision(e.ctx, approval.Queue(apvID, "mcp:x", "write_batch")),
		"nobody":   context.Background(),
		"desk tui": audit.WithWho(context.Background(), audit.Who{By: desk.ByTUI + "x"}),
	}
	for name, ctx := range ctxs {
		if _, err := e.apv.EditEntry(ctx, shown, app.EntryChange{Seq: 1, Remove: []string{"due_on"}}); err == nil {
			t.Errorf("%s: EditEntry went through", name)
		}
		if _, err := e.apv.AddRows(ctx, shown, []app.RowInput{{Kind: outbox.KindAddFollower, Target: "t1", Doc: app.EditDoc{"user": "me"}}}); err == nil {
			t.Errorf("%s: AddRows went through", name)
		}
		if _, err := e.apv.Restore(ctx, shown, 1); err == nil {
			t.Errorf("%s: Restore went through", name)
		}
		if _, err := e.apv.EditOptions(ctx, readmodel.EditOptionsQuery{ID: apvID, Target: "t1", Type: string(approval.TypePerson)}); err == nil && name != "managing" {
			t.Errorf("%s: EditOptions went through", name)
		}
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if rec.EditedBy != "" || len(rec.Ops) != 1 || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Errorf("something changed: %+v", rec.Ops)
	}
}

func TestAttackAddRowsBadKindsAndTargets(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	shown := app.ShownOf(sc)
	var rk *approval.RowKindError
	for _, k := range []outbox.Kind{outbox.KindAddComment, outbox.KindCreateTask, outbox.KindUpdateTask, "", "delete_task", "x\x1b[2J"} {
		if _, err := e.apv.AddRows(e.ctx, shown, []app.RowInput{{Kind: k, Target: "t1", Doc: app.EditDoc{}}}); !errors.As(err, &rk) {
			t.Errorf("kind %q: %v", k, err)
		}
	}
	var na *approval.NotOfApprovalError
	if _, err := e.apv.AddRows(e.ctx, shown, []app.RowInput{{Kind: outbox.KindAddFollower, Target: "t404", Doc: app.EditDoc{"user": "me"}}}); err == nil {
		t.Error("a task out of the approval taken")
	} else if !errors.As(err, &na) {
		t.Logf("err = %v", err)
	}
	if _, err := e.apv.AddRows(e.ctx, shown, nil); err != nil {
		t.Errorf("no rows: %v", err)
	}
	// nothing written
	sc2, _ := e.apv.Prepare(e.ctx, apvID)
	if sc2.Approval.Fingerprint != sc.Approval.Fingerprint {
		t.Error("fingerprint changed")
	}
}

func TestAttackEditEntryUnknownFieldsAndSeq(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	shown := app.ShownOf(sc)
	for name, ch := range map[string]app.EntryChange{
		"seq 0":          {Seq: 0, After: app.EditDoc{"due_on": "2026-12-30"}},
		"seq 9":          {Seq: 9, After: app.EditDoc{"due_on": "2026-12-30"}},
		"seq -1":         {Seq: -1, After: app.EditDoc{"due_on": "2026-12-30"}},
		"unknown field":  {Seq: 1, After: app.EditDoc{"zzz": "x"}},
		"payload key":    {Seq: 1, After: app.EditDoc{"task_gid": "t2"}},
		"custom of upd":  {Seq: 1, After: app.EditDoc{approval.CustomFieldPrefix + "cf1": "x"}},
		"bad date":       {Seq: 1, After: app.EditDoc{"due_on": "2026-13-45"}},
		"assignee name?": {Seq: 1, After: app.EditDoc{"assignee": "nobody-here"}},
		"remove unknown": {Seq: 1, Remove: []string{"zzz"}},
	} {
		changed, err := e.apv.EditEntry(e.ctx, shown, ch)
		if err == nil && !changed {
			continue // nothing to do is fine
		}
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	sc2, _ := e.apv.Prepare(e.ctx, apvID)
	if sc2.Approval.Fingerprint != sc.Approval.Fingerprint {
		t.Error("fingerprint changed")
	}
	if !strings.Contains(sc2.Approval.ID, apvID) {
		t.Error("approval gone")
	}
}
