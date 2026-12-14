package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #246 段 4: GitHub's entries of the approvals stack on the same field as Asana's do.

func queueGitHubAs(t *testing.T, st *Store, id string, w readmodel.GitHubFieldWrite) {
	t.Helper()
	w.By = "mcp:x"
	_, err := st.QueueGitHubFields(asQueue(id, "set_github_field"), []readmodel.GitHubFieldWrite{w}, testNow)
	must(t, err)
	sealed(t, st, id)
}

// B sets the status of an item A (queued earlier, not decided) sets: B waits for A; once
// A is discarded, B's base is GitHub's value (A's base) and the item shows B's value.
func TestStackedGitHubFieldWaitsAndIsRebased(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	queueGitHubAs(t, st, apvA, statusWrite("O_b"))
	queueGitHubAs(t, st, apvB, statusWrite("O_c"))
	b := approvalOpsOf(t, st, apvB)
	if len(b) != 1 || b[0].Kind != outbox.KindGitHubSetField || b[0].Base["value"] != "O_b" {
		t.Fatalf("B = %+v (queued over A's value)", b)
	}
	var w *approval.WaitsForError
	if err := st.ApprovalWaitsFor(ctx, apvB); !errors.As(err, &w) || w.ID != apvA {
		t.Fatalf("B waits for %v", err)
	}
	if _, err := st.ApproveApproval(ctx, approveReq(apvB)); !errors.As(err, &w) || w.ID != apvA {
		t.Fatalf("approving B: %v", err)
	}
	// another field of the same item does not wait
	const apvC = "apv_cccccccccccccccccccc"
	queueGitHubAs(t, st, apvC, textWrite("メモ"))
	if err := st.ApprovalWaitsFor(ctx, apvC); err != nil {
		t.Errorf("C (another field) waits: %v", err)
	}

	must(t, st.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	b = approvalOpsOf(t, st, apvB)
	if len(b) != 1 || b[0].Base["value"] != "O_a" {
		t.Fatalf("B's base after A was discarded = %+v, want GitHub's value", b[0].Base)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_c" {
		t.Errorf("the item shows %q after A was discarded, want B's value", got)
	}
	if err := st.ApprovalWaitsFor(ctx, apvB); err != nil {
		t.Errorf("B still waits: %v", err)
	}
}
