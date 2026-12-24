package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

func textWrite(v any) readmodel.GitHubFieldWrite {
	w := statusWrite(nil)
	w.Field, w.FieldName, w.Type, w.Value = "F_text", "Note", outbox.FieldText, v
	return w
}

// Values an agent could smuggle in are refused by the store, whole batch rolled back, the
// cache untouched.
func TestAttackQueueRefusesBadValues(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	num := statusWrite(nil)
	num.Field, num.Type = "F_num", outbox.FieldNumber
	date := statusWrite(nil)
	date.Field, date.Type = "F_date", outbox.FieldDate
	for name, w := range map[string]readmodel.GitHubFieldWrite{
		"newline":    textWrite("a\nb"),
		"cr":         textWrite("a\rb"),
		"escape":     textWrite("a\x1b[31mb"),
		"nul":        textWrite("a\x00b"),
		"del":        textWrite("a\x7fb"),
		"c1":         textWrite("a\u0085b"),
		"line sep":   textWrite("a b"),
		"para sep":   textWrite("a b"),
		"too long":   textWrite(strings.Repeat("x", 1025)),
		"number str": textWrite(1.5),
		"nan":        func() readmodel.GitHubFieldWrite { w := num; w.Value = math.NaN(); return w }(),
		"inf":        func() readmodel.GitHubFieldWrite { w := num; w.Value = math.Inf(1); return w }(),
		"ninf":       func() readmodel.GitHubFieldWrite { w := num; w.Value = math.Inf(-1); return w }(),
		"num as str": func() readmodel.GitHubFieldWrite { w := num; w.Value = "1"; return w }(),
		"date slash": func() readmodel.GitHubFieldWrite { w := date; w.Value = "2026/12/01"; return w }(),
		"date time":  func() readmodel.GitHubFieldWrite { w := date; w.Value = "2026-12-01T00:00:00Z"; return w }(),
		"date 13":    func() readmodel.GitHubFieldWrite { w := date; w.Value = "2026-13-01"; return w }(),
		"option sp":  statusWrite("O a"),
		"option nl":  statusWrite("O_a\n"),
		"option big": statusWrite(strings.Repeat("O", 101)),
		"option int": statusWrite(3),
		"bad type":   func() readmodel.GitHubFieldWrite { w := statusWrite("O_b"); w.Type = "bogus"; return w }(),
		"bad field":  func() readmodel.GitHubFieldWrite { w := statusWrite("O_b"); w.Field = "F x"; return w }(),
		"bad proj":   func() readmodel.GitHubFieldWrite { w := statusWrite("O_b"); w.Project = "PVT_1"; return w }(),
		"asana item": func() readmodel.GitHubFieldWrite { w := statusWrite("O_b"); w.Item = "1200"; return w }(),
	} {
		_, err := st.QueueGitHubFields(ctx, []readmodel.GitHubFieldWrite{statusWrite("O_ok"), w}, testNow)
		if err == nil {
			t.Errorf("%s: queued", name)
		}
	}
	if count(t, st, "SELECT count(*) FROM outbox") != 0 || itemOption(t, st, "gh:PVTI_1") != "O_a" {
		t.Error("something was written")
	}
}

// A text of exactly 1 KiB and a multibyte text are accepted; a clear of every type is.
func TestAttackQueueBoundaries(t *testing.T) {
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	queue(t, st, textWrite(strings.Repeat("x", 1024)))
	queue(t, st, textWrite("日本語 text with spaces"))
	for _, typ := range []string{outbox.FieldSingleSelect, outbox.FieldIteration, outbox.FieldDate, outbox.FieldNumber, outbox.FieldText} {
		w := statusWrite(nil)
		w.Field, w.Type = "F_"+typ, typ
		queue(t, st, w)
	}
}

// A change while an entry is being sent makes a new entry whose base is the value being
// sent; going back to the base then cancels it.
func TestAttackChangeWhileSending(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	ok, err := st.BeginGitHubSend(ctx, readAs(ctx, st, q[0].ID, nil), testNow)
	must(t, err)
	if !ok {
		t.Fatal("not begun")
	}
	q2 := queue(t, st, statusWrite("O_c"))
	if q2[0].ID == 0 || q2[0].ID == q[0].ID {
		t.Fatalf("queued %+v", q2)
	}
	op, err := st.GetOp(ctx, q2[0].ID)
	must(t, err)
	if op.Base["value"] != "O_b" {
		t.Errorf("base %v", op.Base)
	}
	if q3 := queue(t, st, statusWrite("O_b")); !q3[0].Cancelled {
		t.Errorf("back to the value being sent: %+v", q3)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("cache %q", got)
	}
}

// A failed entry changed again is sent again (pending, no stale error or attempts).
func TestAttackFailedEntryRequeued(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpFailed(ctx, q[0].ID, "no"))
	queue(t, st, statusWrite("O_c"))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if op.State != OpPending || op.LastError != "" || op.Attempts != 0 || op.Payload["value"] != "O_c" {
		t.Errorf("entry %+v", op)
	}
}

// Keeping the local value of a conflict makes the entry pending against GitHub's value
// (the base), whatever GitHub holds (also none).
func TestAttackKeepLocalOfConflict(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_b", map[string]any{"value": nil}))
	must(t, st.ResolveKeepLocal(ctx, q[0].ID))
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	if op.State != OpPending || op.Base["value"] != nil || op.Place != outbox.PlaceGitHub {
		t.Errorf("entry %+v", op)
	}
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_b" {
		t.Errorf("cache %q", got)
	}
}

// A clear queued stays cleared over a sync that brings the old value. A failed entry's value
// is not laid over the cache: the sync shows GitHub's value again (#139; only pending,
// sending and conflicting entries are laid over).
func TestAttackClearKeptOverSync(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite(nil))
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "" {
		t.Fatalf("clear lost by a sync: %q", got)
	}
	must(t, st.MarkGitHubOpFailed(ctx, q[0].ID, "x"))
	projectWithStatus(t, st, "O_a", testNow.Add(2*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_a" {
		t.Fatalf("a failed entry's value laid over GitHub's after a sync: %q", got)
	}
}

// A sent value whose time is in the future (the clock moved back) is not kept for ever.
func TestAttackSentValueClockSkew(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow.Add(24*time.Hour)))
	projectWithStatus(t, st, "O_z", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_z" {
		t.Errorf("a value sent 'in the future' is kept: %q", got)
	}
}

// A sync of the next change over a sent value: the newer queued value wins over the sent one.
func TestAttackQueuedOverSent(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow))
	queue(t, st, statusWrite("O_c"))
	projectWithStatus(t, st, "O_a", testNow.Add(time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O_c" {
		t.Errorf("cache %q", got)
	}
}

// Asana's and GitHub's entries side by side: each side's lists, recovery and resets leave
// the other's alone.
func TestAttackPlacesDoNotMix(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	projectWithStatus(t, st, "O_a", testNow)
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "renamed"}, testNow))
	ghq := queue(t, st, statusWrite("O_b"))
	asana, err := st.PendingOps(ctx)
	must(t, err)
	if len(asana) != 1 || asana[0].Place != "" {
		t.Fatalf("Asana's pending %+v", asana)
	}
	gh, err := st.PendingGitHubOps(ctx)
	must(t, err)
	if len(gh) != 1 || gh[0].ID != ghq[0].ID {
		t.Fatalf("GitHub's pending %+v", gh)
	}

	// Both sending: each side's recovery requeues its own.
	_, err = st.db.ExecContext(ctx, "UPDATE outbox SET state = 'sending'")
	must(t, err)
	if _, _, err := st.RecoverInterruptedOps(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM outbox WHERE state = 'sending' AND place = 'github'") != 1 ||
		count(t, st, "SELECT count(*) FROM outbox WHERE state = 'pending' AND place = 'asana'") != 1 {
		t.Fatal("Asana's recovery touched GitHub's entry, or missed its own")
	}
	if _, err := st.RecoverInterruptedGitHubOps(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, st, "SELECT count(*) FROM outbox WHERE state = 'pending'") != 2 {
		t.Fatal("GitHub's recovery missed its entry")
	}

	// A GitHub logout leaves Asana's entry; Asana's reset leaves GitHub's.
	must(t, st.ResetGitHub(ctx))
	if count(t, st, "SELECT count(*) FROM outbox WHERE place = 'asana'") != 1 {
		t.Fatal("GitHub's logout took Asana's entry")
	}
	if count(t, st, "SELECT count(*) FROM discarded_changes WHERE place = 'asana'") != 0 {
		t.Fatal("a dropped change of Asana was recorded for GitHub's logout")
	}
}

// An entry of Asana's kind cannot carry a GitHub id or place, nor the other way.
func TestAttackSaveOpPlaces(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	for name, op := range map[string]*Op{
		"asana kind with gh item": {Kind: OpUpdateTask, TaskGID: "gh:PVTI_1", State: OpPending, Payload: map[string]any{"name": "x"}, Base: map[string]any{}},
		"asana kind in github":    {Kind: OpUpdateTask, TaskGID: "1200", Place: outbox.PlaceGitHub, State: OpPending, Payload: map[string]any{"name": "x"}, Base: map[string]any{}},
		"asana kind with gh ref":  {Kind: OpUpdateTask, TaskGID: "1200", State: OpPending, Payload: map[string]any{"assignee": "gh:PVTI_1"}, Base: map[string]any{}},
		"unknown place":           {Kind: OpUpdateTask, TaskGID: "1200", Place: "jira", State: OpPending, Payload: map[string]any{"name": "x"}, Base: map[string]any{}},
		"github kind in asana":    {Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_1", State: OpPending, Payload: map[string]any{}, Base: map[string]any{}},
		"github pull as item":     {Kind: outbox.KindGitHubSetField, TaskGID: "1200", Place: outbox.PlaceGitHub, State: OpPending, Payload: map[string]any{}, Base: map[string]any{}},
	} {
		err := st.tx(ctx, func(tx *sql.Tx) error { return saveOp(ctx, tx, op) })
		if err == nil {
			t.Errorf("%s: saved", name)
		}
	}
	if count(t, st, "SELECT count(*) FROM outbox") != 0 {
		t.Error("something was saved")
	}
}

// The viewer and writer of an entry are kept as given, and the item's name too (the list
// shows them without a join).
func TestAttackEntryFields(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	w := statusWrite("O_b")
	w.By, w.Viewer = "mcp:agent", "U_x"
	q := queue(t, st, w)
	op, err := st.GetOp(ctx, q[0].ID)
	must(t, err)
	p, err := outbox.PayloadOf[outbox.GitHubSetField](*op)
	must(t, err)
	if p.By != "mcp:agent" || p.Viewer != "U_x" || op.TaskName != "item one" {
		t.Errorf("entry %+v %+v", op, p)
	}
	if _, err := st.GetOp(ctx, 9999); !errors.Is(err, sql.ErrNoRows) && err == nil {
		t.Error("a missing entry found")
	}
}
