package store

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// sentThenSync queues O_b over O_a, sends it at sent, and syncs GitHub's O_a (updated at
// updated) at syncAt; it returns the cached option.
func sentThenSync(t *testing.T, updated, syncAt time.Time, sent time.Time) string {
	t.Helper()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.CompleteGitHubField(context.Background(), q[0].ID, sent))
	projectUpdatedAt(t, st, "O_a", updated, syncAt)
	return itemOption(t, st, "gh:PVTI_1")
}

// updatedAt exactly the send's time is not newer: the sent value stays. A zero updatedAt
// (GitHub did not say) keeps it too.
func TestAttackOverlayUpdatedAtBoundary(t *testing.T) {
	sent := testNow.Add(time.Minute)
	at := sent.Add(time.Minute)
	if got := sentThenSync(t, sent, at, sent); got != "O_b" {
		t.Errorf("updatedAt == sent: %q, want O_b", got)
	}
	if got := sentThenSync(t, sent.Add(time.Nanosecond), at, sent); got != "O_a" {
		t.Errorf("updatedAt 1ns after sent: %q, want O_a", got)
	}
	if got := sentThenSync(t, time.Time{}, at, sent); got != "O_b" {
		t.Errorf("zero updatedAt: %q, want O_b", got)
	}
}

// The 10 minute edge: 1ns short of it the sent value shows, at it it is forgotten.
func TestAttackOverlayTenMinuteEdge(t *testing.T) {
	sent := testNow.Add(time.Minute)
	if got := sentThenSync(t, sent.Add(-time.Hour), sent.Add(GitHubSentKeep-time.Nanosecond), sent); got != "O_b" {
		t.Errorf("just inside: %q", got)
	}
	if got := sentThenSync(t, sent.Add(-time.Hour), sent.Add(GitHubSentKeep), sent); got != "O_a" {
		t.Errorf("at 10 minutes: %q", got)
	}
}

// A sent value and a newer pending entry for the same field: the pending one shows, even
// over an item GitHub changed after the send.
func TestAttackOverlayPendingOverSent(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	sent := testNow.Add(time.Minute)
	must(t, st.CompleteGitHubField(ctx, q[0].ID, sent))
	queue(t, st, statusWrite("O_c"))
	projectUpdatedAt(t, st, "O_z", sent.Add(time.Minute), testNow.Add(3*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_c" {
		t.Errorf("pending lost to the sent value or GitHub's: %q", got)
	}
}

// A failed entry and a pending one on the same field (the failed one the newer row): only
// the pending value shows, whichever has the larger id.
func TestAttackOverlayFailedAndPendingSameField(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	// A failed row after it: copy the entry as failed with a bigger id.
	_, err := st.db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, last_error, created_at, place)
		SELECT kind, task_gid, replace(payload, 'O_b', 'O_failed'), base, base_modified_at, ?, conflict, 'x', created_at, place FROM outbox WHERE id = ?`,
		outbox.StateFailed, q[0].ID)
	must(t, err)
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("a later failed row hid the pending value: %q", got)
	}
}

// A sending entry still shows its value over a sync.
func TestAttackOverlaySendingShown(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	_, err := st.db.ExecContext(ctx, "UPDATE outbox SET state = ? WHERE id = ?", outbox.StateSending, q[0].ID)
	must(t, err)
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("sending value lost: %q", got)
	}
}

// A clearing (nil value) that is sent: the cleared state shows over a stale fetch.
func TestAttackOverlaySentClear(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite(nil))
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow.Add(time.Minute)))
	projectWithStatus(t, st, "O_a", testNow.Add(2*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "" {
		t.Errorf("cleared value came back: %q", got)
	}
}

// Another account (ResetFirst) drops the unsent entries as dropped changes, forgets sent
// values, and the next sync shows GitHub's values.
func TestAttackResetFirstClearsOverlay(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow.Add(time.Minute)))
	queue(t, st, statusWrite("O_c"))
	g, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{ResetFirst: true}, testNow.Add(2*time.Minute))
	must(t, err)
	if g == 0 {
		t.Error("generation did not move")
	}
	if count(t, st, "SELECT count(*) FROM outbox WHERE place = 'github'") != 0 ||
		count(t, st, "SELECT count(*) FROM gh_state WHERE key LIKE 'sent:%'") != 0 ||
		count(t, st, "SELECT count(*) FROM discarded_changes WHERE place = 'github'") != 1 {
		t.Error("reset left entries or sent values, or lost the dropped change")
	}
}

// LogoutGitHub counts every GitHub entry it drops (a failed one included), and 0 for none.
func TestAttackLogoutCount(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpFailed(ctx, q[0].ID, "x"))
	n, err := st.LogoutGitHub(ctx)
	must(t, err)
	if n != 1 {
		t.Errorf("dropped %d, want 1 (the failed entry)", n)
	}
	n, err = st.LogoutGitHub(ctx)
	must(t, err)
	if n != 0 {
		t.Errorf("second logout dropped %d", n)
	}
}
