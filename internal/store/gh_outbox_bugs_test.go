package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// A conflict keeps GitHub's value as it is shown too: the option's name from the definition
// kept (its control characters dropped), the value itself when the definition has none.
func TestGitHubConflictSaysTheName(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
	w.Project.CanUpdate = true
	w.Project.Fields = []ghmodel.ProjectField{{ID: "F_status", Name: "Status", Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O_a", Name: "Todo"}, {ID: "O_x", Name: "In\x1b]52;c;x\x07 Progress"}}}}
	w.Items[0].Item.Values = map[string]ghmodel.FieldValue{"F_status": {Option: "O_a"}}
	_, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow)
	must(t, err)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_b", map[string]any{"value": "O_x"}))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if op.Conflict["display"] != "In]52;c;x Progress" || op.Conflict["value"] != "O_x" { // ESC and BEL dropped
		t.Errorf("conflict %+v", op.Conflict)
	}
	must(t, st.ResolveKeepLocal(ctx, q[0].ID))
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_b", map[string]any{"value": "O_gone"}))
	if op, _ := st.GetOp(ctx, q[0].ID); op.Conflict["display"] != "O_gone" {
		t.Errorf("an option not kept: %+v", op.Conflict)
	}
}

// A change after a conflict takes the conflict's entry (design 14 章): the user's newest
// value is what keeping the local value sends, and it is not sent before the user chose
// (a new entry would either conflict again or overwrite GitHub's change unasked).
func TestConflictTakesTheNewValue(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_b", map[string]any{"value": "O_x"}))
	q2 := queue(t, st, statusWrite("O_c"))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if q2[0].ID != q[0].ID || op.State != OpConflict || op.Payload["value"] != "O_c" {
		t.Fatalf("entry %+v", op)
	}
	if pending, _ := st.PendingGitHubOps(ctx); len(pending) != 0 {
		t.Errorf("sent before the user chose: %+v", pending)
	}
	must(t, st.ResolveKeepLocal(ctx, q[0].ID))
	op, err = st.GetOp(ctx, q[0].ID)
	must(t, err)
	if op.State != OpPending || op.Payload["value"] != "O_c" || op.Base["value"] != "O_x" {
		t.Errorf("kept: %+v", op)
	}
}

// What the sender decided on an entry holds only while the entry asks the value it read:
// a change queued meanwhile is neither begun, settled nor put in conflict with the old one.
func TestGitHubDecisionsCheckTheValue(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	queue(t, st, statusWrite("O_c")) // while the sender read O_b
	if ok, err := st.BeginGitHubSend(ctx, q[0].ID, "O_b", testNow); err != nil || ok {
		t.Errorf("begun with the old value: %v %v", ok, err)
	}
	if ok, err := st.SettleGitHubField(ctx, q[0].ID, "O_b", testNow); err != nil || ok {
		t.Errorf("settled with the old value: %v %v", ok, err)
	}
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_b", map[string]any{"value": "O_x"}))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if op.State != OpPending || op.Payload["value"] != "O_c" {
		t.Fatalf("entry %+v", op)
	}
	// The entry dropped meanwhile (the change went back to GitHub's value): nothing fails.
	queue(t, st, statusWrite("O_a"))
	if ok, err := st.SettleGitHubField(ctx, q[0].ID, "O_c", testNow); err != nil || ok {
		t.Errorf("settled a dropped entry: %v %v", ok, err)
	}
	if ok, err := st.BeginGitHubSend(ctx, q[0].ID, "O_c", testNow); err != nil || ok {
		t.Errorf("begun a dropped entry: %v %v", ok, err)
	}
}

// A change of an entry that may have reached GitHub keeps that value as one GitHub may
// have; going back to the base does not drop it (GitHub may hold the value sent).
func TestGitHubChangeAfterNoAnswerKeepsMaybe(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpVerify(ctx, q[0].ID, "no answer"))
	queue(t, st, statusWrite("O_c"))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if !outbox.GitHubBaseHas(op.Base, "O_b") || !outbox.GitHubBaseHas(op.Base, "O_a") || outbox.GitHubBaseHas(op.Base, "O_c") {
		t.Errorf("base %+v", op.Base)
	}
	q2 := queue(t, st, statusWrite("O_a"))
	if q2[0].Cancelled || q2[0].ID != q[0].ID {
		t.Errorf("going back dropped it: %+v", q2[0])
	}
}
