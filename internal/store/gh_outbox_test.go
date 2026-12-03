package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// itemOption reads the cached option of item's field "F_status".
func itemOption(t *testing.T, st *Store, item string) string {
	t.Helper()
	var raw string
	must(t, st.db.QueryRow("SELECT field_values FROM gh_project_items WHERE id = ?", item).Scan(&raw))
	values := map[string]ghmodel.FieldValue{}
	must(t, json.Unmarshal([]byte(raw), &values))
	return values["F_status"].Option
}

// projectWithStatus saves project amasok/1 with item PVTI_1 whose status is option.
func projectWithStatus(t *testing.T, st *Store, option string, now time.Time) {
	t.Helper()
	w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
	w.Project.CanUpdate = true
	if option != "" {
		w.Items[0].Item.Values = map[string]ghmodel.FieldValue{"F_status": {Option: option}}
	}
	_, err := st.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, now)
	must(t, err)
}

func statusWrite(option any) readmodel.GitHubFieldWrite {
	return readmodel.GitHubFieldWrite{Item: "gh:PVTI_1", Project: "gh:PVT_1", Field: "F_status", FieldName: "Status",
		Type: outbox.FieldSingleSelect, Value: option, Display: "x", ItemName: "item one", By: "tui", Viewer: "U_1"}
}

func queue(t *testing.T, st *Store, ws ...readmodel.GitHubFieldWrite) []GitHubFieldQueued {
	t.Helper()
	q, err := st.QueueGitHubFields(context.Background(), ws, testNow)
	must(t, err)
	return q
}

// Migration 30: the rows before it are Asana's; the projects get can_update.
func TestMigration30(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if !hasMigration(30, "ADD COLUMN place") {
		t.Fatal("migration 30 does not add the place column")
	}
	rollbackTo(t, st.db, 29)
	_, err := st.db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at)
		VALUES('update_task', '1', '{"name":"n"}', '{}', '', 'pending', '{}', '')`)
	must(t, err)
	path := st.Path()
	must(t, st.Close())
	st2, err := Open(ctx, path)
	must(t, err)
	defer st2.Close()
	ops, err := st2.PendingOps(ctx)
	must(t, err)
	if len(ops) != 1 || ops[0].Place != "" {
		t.Fatalf("Asana's entry after the migration: %+v", ops)
	}
	projectWithStatus(t, st2, "O_a", testNow)
	can, err := st2.GitHubProjectCanUpdate(ctx, "gh:PVT_1")
	must(t, err)
	if !can {
		t.Error("can_update was not saved")
	}
}

// A change is queued as GitHub's entry with the cache changed; it is not Asana's.
func TestQueueGitHubField(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	if q[0].ID == 0 {
		t.Fatalf("not queued: %+v", q)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("cache %q", got)
	}
	asana, err := st.PendingOps(ctx)
	must(t, err)
	if len(asana) != 0 {
		t.Errorf("GitHub's entry among Asana's: %+v", asana)
	}
	gh, err := st.PendingGitHubOps(ctx)
	must(t, err)
	if len(gh) != 1 || gh[0].Place != outbox.PlaceGitHub || gh[0].TaskName != "item one" || gh[0].Base["value"] != "O_a" {
		t.Fatalf("GitHub's entries %+v", gh)
	}

	// Another value: the same entry, base kept. Back to the base: dropped.
	q2 := queue(t, st, statusWrite("O_c"))
	if q2[0].ID != q[0].ID {
		t.Errorf("not folded: %+v", q2)
	}
	q3 := queue(t, st, statusWrite("O_a"))
	if !q3[0].Cancelled || count(t, st, "SELECT count(*) FROM outbox") != 0 {
		t.Errorf("not cancelled: %+v", q3)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_a" {
		t.Errorf("cache after the cancel %q", got)
	}
	if q4 := queue(t, st, statusWrite("O_a")); !q4[0].Unchanged {
		t.Errorf("the same value queued: %+v", q4)
	}
}

// An item not in the project, or a value not of its type, queues nothing.
func TestQueueGitHubFieldRefused(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	w := statusWrite("O_b")
	w.Project = "gh:PVT_other"
	if _, err := st.QueueGitHubFields(ctx, []readmodel.GitHubFieldWrite{statusWrite("O_c"), w}, testNow); !errors.Is(err, readmodel.ErrGitHubItemGone) {
		t.Fatalf("err %v", err)
	}
	bad := statusWrite("not an id!")
	if _, err := st.QueueGitHubFields(ctx, []readmodel.GitHubFieldWrite{bad}, testNow); !errors.Is(err, outbox.ErrNotGitHubInOutbox) {
		t.Fatalf("err %v", err)
	}
	if count(t, st, "SELECT count(*) FROM outbox") != 0 || itemOption(t, st, "gh:PVTI_1") != "O_a" {
		t.Error("something was written")
	}
}

// A sync does not bring the old value back over a change queued, nor over one sent less
// than 10 minutes before.
func TestGitHubValuesKeptOverSync(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Fatalf("queued value lost by a sync: %q", got)
	}
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow.Add(2*time.Minute)))
	if count(t, st, "SELECT count(*) FROM outbox") != 0 {
		t.Fatal("the entry stays")
	}
	projectWithStatus(t, st, "O_a", testNow.Add(5*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Fatalf("sent value lost by a stale sync: %q", got)
	}
	projectWithStatus(t, st, "O_z", testNow.Add(13*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_z" {
		t.Errorf("sent value kept too long: %q", got)
	}
	if count(t, st, "SELECT count(*) FROM gh_state WHERE key LIKE 'sent:%'") != 0 {
		t.Error("the sent value was not forgotten")
	}
}

// projectUpdatedAt saves project amasok/1 with item PVTI_1 whose status is option and which
// GitHub last changed at updated.
func projectUpdatedAt(t *testing.T, st *Store, option string, updated, now time.Time) {
	t.Helper()
	w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
	w.Project.CanUpdate = true
	w.Items[0].Item.Values = map[string]ghmodel.FieldValue{"F_status": {Option: option}}
	w.Items[0].Item.UpdatedAt = updated
	_, err := st.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, now)
	must(t, err)
}

// A value sent is shown over what a sync fetches only while GitHub has not changed the item
// since (its updatedAt not newer than the send, Issue #139).
func TestGitHubSentValueAndUpdatedAt(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	sent := testNow.Add(2 * time.Minute)
	must(t, st.CompleteGitHubField(ctx, q[0].ID, sent))
	// An answer older than the send (GitHub not caught up): the value sent stays.
	projectUpdatedAt(t, st, "O_a", sent.Add(-time.Second), testNow.Add(3*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Fatalf("sent value lost by a stale sync: %q", got)
	}
	// Changed on GitHub after the send: GitHub's value, within the 10 minutes.
	projectUpdatedAt(t, st, "O_z", sent.Add(time.Minute), testNow.Add(4*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_z" {
		t.Errorf("GitHub's change after the send hidden: %q", got)
	}
}

// A failed change's value is not shown over what a sync fetches (GitHub does not have it);
// a conflict's still is, until the user decides (Issue #139).
func TestGitHubFailedValueNotKept(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpFailed(ctx, q[0].ID, "この Project を変える権利がありません"))
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_a" {
		t.Errorf("a failed change shown over GitHub's value: %q", got)
	}
	if count(t, st, "SELECT count(*) FROM outbox WHERE state = 'failed'") != 1 {
		t.Error("the failed entry went")
	}

	st2 := openGH(t)
	projectWithStatus(t, st2, "O_a", testNow)
	q2 := queue(t, st2, statusWrite("O_b"))
	must(t, st2.MarkGitHubOpConflict(ctx, q2[0].ID, "O_b", map[string]any{"value": "O_c"}))
	projectWithStatus(t, st2, "O_c", testNow.Add(time.Minute))
	if got := itemOption(t, st2, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("a conflict's value not kept: %q", got)
	}
}

// Discarding a change shows GitHub's value again.
func TestDiscardGitHubField(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite(nil))
	if itemOption(t, st, "gh:PVTI_1") != "" {
		t.Fatal("not cleared")
	}
	must(t, st.DiscardOp(ctx, q[0].ID))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_a" {
		t.Errorf("after the discard %q", got)
	}
}

// A logout moves GitHub's changes to the dropped ones; Asana's reset leaves them.
func TestResetsAndGitHubEntries(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	queue(t, st, statusWrite("O_b"))
	if _, err := st.ResetUpTo(ctx, AnyUnsent, testNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM outbox WHERE place = 'github'") != 1 {
		t.Fatal("Asana's reset took GitHub's entry")
	}
	n, _, err := st.UnsentState(ctx)
	must(t, err)
	if n != 0 {
		t.Errorf("GitHub's entry counted as Asana's unsent: %d", n)
	}
	dropped, err := st.LogoutGitHub(ctx)
	must(t, err)
	if dropped != 1 {
		t.Errorf("the logout says it dropped %d, want 1", dropped)
	}
	if count(t, st, "SELECT count(*) FROM outbox") != 0 {
		t.Fatal("the logout left GitHub's entry")
	}
	ds, err := st.PendingDiscards(ctx)
	must(t, err)
	if len(ds) != 1 || ds[0].Place != outbox.PlaceGitHub || ds[0].Reason != readmodel.DiscardReasonGitHubLoggedOut || ds[0].TaskName != "item one" {
		t.Fatalf("dropped %+v", ds)
	}
	if _, err := st.ResetUpTo(ctx, AnyUnsent, testNow); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM discarded_changes WHERE place = 'github'") != 1 {
		t.Error("Asana's reset took GitHub's dropped change")
	}
}

// An entry's place must be its kind's.
func TestSaveOpChecksPlace(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	op := &Op{Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_1", State: OpPending, Base: map[string]any{}}
	must(t, outbox.SetPayload(op, outbox.GitHubSetField{Project: "gh:PVT_1", Field: "F_1", Type: outbox.FieldText, Value: "x"}))
	err := st.tx(ctx, func(tx *sql.Tx) error { return saveOp(ctx, tx, op) })
	if !errors.Is(err, outbox.ErrNotGitHubInOutbox) {
		t.Fatalf("GitHub's entry saved as Asana's: %v", err)
	}
}
