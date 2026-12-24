package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// What each function that writes an approval's state does to one in every state (Issue #387,
// design-state.md 2.5). The outbox's entries have their own table (outbox_moves_test.go).

// approvalStates are the columns of the table.
var approvalStates = []approval.State{approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed,
	approval.StateDone, approval.StateDiscarded, approval.StateAbandoned}

func TestApprovalMoves(t *testing.T) {
	const (
		aw, se, he, fa, do, di, ab = approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed,
			approval.StateDone, approval.StateDiscarded, approval.StateAbandoned
	)
	ctx := context.Background()
	settle := func(s *Store) error { _, err := s.SettleApprovals(push(), testNow); return err }
	discard := func(held bool) func(*Store) error {
		return func(s *Store) error { return s.DiscardApproval(moveUser(), apvA, testNow, held) }
	}
	for _, c := range []struct {
		name     string
		entry    outbox.State // of the entry it has ("": none is left)
		building int
		call     func(*Store) error
		want     [7]approval.State
		refused  [7]error
		reason   string // of those that move
		finished bool   // those that move get finished_at
	}{
		{name: "ApproveApproval", entry: outbox.StateAwaitingApproval, want: [7]approval.State{se, se, se, se, do, di, ab},
			refused: [7]error{1: ErrApprovalNotReady, 4: ErrApprovalNotReady, 5: ErrApprovalNotReady, 6: ErrApprovalNotReady},
			call: func(s *Store) error {
				req := approveReq(apvA)
				req.Fingerprint, _ = s.ApprovalFingerprint(ctx, apvA, nil)
				changed, err := s.ApproveApproval(moveUser(), req)
				if changed {
					return errors.New("changed")
				}
				return err
			}},
		{name: "HoldApproval", entry: OpPending, want: [7]approval.State{he, he, he, fa, do, di, ab}, reason: "why",
			call: func(s *Store) error { return s.HoldApproval(push(), apvA, "why") }},
		{name: "FailApproval", entry: OpPending, want: [7]approval.State{aw, fa, he, fa, do, di, ab}, reason: "why",
			call: func(s *Store) error { return s.FailApproval(push(), apvA, "why") }},
		{name: "withdrawDelete", entry: OpPending, want: [7]approval.State{he, he, he, he, do, di, ab}, reason: "*",
			call: func(s *Store) error {
				return s.tx(ctx, func(tx *sql.Tx) error {
					return withdrawDelete(ctx, tx, &Op{Kind: OpDeleteTask, State: OpPending, ApprovalID: apvA}, "sub")
				})
			}},
		{name: "SettleApprovals, all sent", entry: outbox.StateSent, want: [7]approval.State{aw, do, he, fa, do, di, ab}, finished: true, call: settle},
		{name: "SettleApprovals, one failed", entry: OpFailed, want: [7]approval.State{aw, fa, he, fa, do, di, ab}, reason: "refused", call: settle},
		{name: "SettleApprovals, one gone", want: [7]approval.State{aw, fa, he, fa, do, di, ab}, reason: "*", call: settle},
		{name: "SettleApprovals, one to be sent", entry: OpPending, want: [7]approval.State{aw, se, he, fa, do, di, ab}, call: settle},
		{name: "DiscardApproval", entry: outbox.StateAwaitingApproval, want: [7]approval.State{di, se, di, di, do, di, ab}, finished: true,
			refused: [7]error{1: ErrPushBusy, 4: ErrApprovalCannotDiscard, 5: ErrApprovalCannotDiscard, 6: ErrApprovalCannotDiscard}, call: discard(false)},
		{name: "DiscardApproval, holding the push lock", entry: OpPending, want: [7]approval.State{di, di, di, di, do, di, ab}, finished: true,
			refused: [7]error{4: ErrApprovalCannotDiscard, 5: ErrApprovalCannotDiscard, 6: ErrApprovalCannotDiscard}, call: discard(true)},
		{name: "SealStaleApprovals, being built", entry: outbox.StateAwaitingApproval, building: approval.BuildBuilding,
			want: [7]approval.State{ab, se, he, fa, do, di, ab}, finished: true,
			call: func(s *Store) error { return s.SealStaleApprovals(push(), testNow) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for i, from := range approvalStates {
				s := attackStore(t)
				if _, err := s.db.Exec(`INSERT INTO approvals(id, created_by, created_at, sealed_at, op_count, state, building, reason, finished_at)
					VALUES(?, 'mcp:x', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z', 1, ?, ?, 'before', '')`, apvA, from, c.building); err != nil {
					t.Fatal(err)
				}
				if c.entry != "" {
					if _, err := s.db.Exec(`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, last_error, created_at, approval_id, approval_seq, approved)
						VALUES('update_task', 't1', '{"name":"mine"}', '{"name":"base"}', '', ?, '{}', 'refused', '2020-01-01T00:00:00Z', ?, 1, '{}')`, c.entry, apvA); err != nil {
						t.Fatal(err)
					}
				}
				if err := c.call(s); !errors.Is(err, c.refused[i]) {
					t.Errorf("of one %s: %v, want %v", from, err, c.refused[i])
				}
				var to approval.State
				var reason, finished string
				var building int
				must(t, s.db.QueryRow("SELECT state, reason, finished_at, building FROM approvals WHERE id = ?", apvA).Scan(&to, &reason, &finished, &building))
				if to != c.want[i] {
					t.Errorf("one %s is %s, want %s", from, to, c.want[i])
				}
				if to == from { // (one held again gets the new reason: below)
					if c.name != "withdrawDelete" && (reason != "before" || finished != "") {
						t.Errorf("one %s stays, with reason %q, finished %q", from, reason, finished)
					}
					continue
				}
				switch {
				case c.reason == "*" && (reason == "" || reason == "before"), c.reason != "" && c.reason != "*" && reason != c.reason:
					t.Errorf("one %s: reason %q, want %q", from, reason, c.reason)
				case c.finished != (finished != ""):
					t.Errorf("one %s: finished %q", from, finished)
				case c.name == "ApproveApproval" && reason != "":
					t.Errorf("one %s approved keeps the reason %q", from, reason)
				case to == ab && building != approval.BuildDone:
					t.Errorf("one abandoned is still building (%d)", building)
				}
			}
		})
	}
}

// An entry that cannot be read does not keep its approval from being stopped, and is not
// taken for one that is harmless to send again.
func TestStopWithAnEntryThatCannotBeRead(t *testing.T) {
	s := attackStore(t)
	if _, err := s.db.Exec(`INSERT INTO approvals(id, created_by, created_at, sealed_at, op_count, state) VALUES(?1, 'mcp:x', 'x', 'x', 2, 'sending');
		INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, approval_id, approval_seq)
		VALUES('update_task', 't1', 'not JSON', '{}', '', 'sending', '{}', 'x', ?1, 1), ('update_task', 't1', '{"name":"b"}', '{}', '', 'pending', '{}', 'x', ?1, 2)`, apvA); err != nil {
		t.Fatal(err)
	}
	must(t, s.HoldApproval(push(), apvA, "why"))
	var says string
	must(t, s.db.QueryRow("SELECT group_concat(state || verify, ' ') FROM (SELECT * FROM outbox ORDER BY id)").Scan(&says))
	if says != "awaiting_approval1 awaiting_approval0" {
		t.Errorf("the entries: %s", says)
	}
}

// The delete of an approval held already is taken back: it is held for that now.
func TestWithdrawDeleteOfAHeldApprovalSaysWhy(t *testing.T) {
	s := attackStore(t)
	if _, err := s.db.Exec("INSERT INTO approvals(id, created_by, created_at, sealed_at, state, reason) VALUES(?, 'mcp:x', 'x', 'x', 'held', 'before')", apvA); err != nil {
		t.Fatal(err)
	}
	must(t, s.tx(context.Background(), func(tx *sql.Tx) error {
		return withdrawDelete(context.Background(), tx, &Op{Kind: OpDeleteTask, State: OpPending, ApprovalID: apvA}, "sub")
	}))
	var reason string
	must(t, s.db.QueryRow("SELECT reason FROM approvals").Scan(&reason))
	if want := tDeleteWithdrawn.F(i18n.Default(), "sub"); reason != want {
		t.Errorf("reason %q, want %q", reason, want)
	}
}
