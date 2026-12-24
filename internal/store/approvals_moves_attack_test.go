package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// A write that moves an approval and its entries, where one of them does not move: nothing
// of it stays (Issue #387, design-state.md 2.5). Triggers change the state under the
// write, between what it wrote and its move.

func TestAttackRefusedApprovalMoveWritesNothing(t *testing.T) {
	const (
		done = "UPDATE approvals SET state = 'done'; END"
		sent = "UPDATE outbox SET state = 'sent' WHERE approval_seq = 2; END"
	)
	ctx := context.Background()
	approve := func(s *Store) error {
		req := approveReq(apvA)
		req.Fingerprint, _ = s.ApprovalFingerprint(ctx, apvA, nil)
		_, err := s.ApproveApproval(moveUser(), req)
		return err
	}
	for _, c := range []struct {
		name     string
		state    approval.State
		entry    outbox.State
		building int
		trigger  string
		call     func(*Store) error
	}{
		{"approve, the approval", approval.StateHeld, outbox.StateAwaitingApproval, approval.BuildDone,
			"AFTER UPDATE OF approved ON outbox BEGIN " + done, approve},
		{"approve, an entry", approval.StateHeld, outbox.StateAwaitingApproval, approval.BuildDone,
			"AFTER UPDATE OF approved ON outbox WHEN new.approval_seq = 1 BEGIN " + sent, approve},
		{"discard", approval.StateHeld, outbox.StateAwaitingApproval, approval.BuildDone,
			"AFTER DELETE ON outbox BEGIN " + done,
			func(s *Store) error { return s.DiscardApproval(moveUser(), apvA, testNow, true) }},
		{"finish", approval.StateSending, outbox.StateSent, approval.BuildDone,
			"AFTER DELETE ON outbox BEGIN " + done,
			func(s *Store) error { _, err := s.SettleApprovals(push(), testNow); return err }},
		{"abandon", approval.StateAwaiting, outbox.StateAwaitingApproval, approval.BuildBuilding,
			"AFTER DELETE ON outbox BEGIN " + done,
			func(s *Store) error { return s.SealStaleApprovals(push(), testNow) }},
		{"hold, an entry", approval.StateSending, outbox.StatePending, approval.BuildDone,
			"AFTER UPDATE OF state ON outbox WHEN new.approval_seq = 1 BEGIN " + sent,
			func(s *Store) error { return s.HoldApproval(push(), apvA, "why") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := attackStore(t)
			if _, err := s.db.Exec(`INSERT INTO approvals(id, created_by, created_at, sealed_at, op_count, state, building, reason, finished_at)
				VALUES(?, 'mcp:x', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z', 2, ?, ?, 'before', '')`, apvA, c.state, c.building); err != nil {
				t.Fatal(err)
			}
			for seq := 1; seq <= 2; seq++ {
				if _, err := s.db.Exec(`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, last_error, created_at, approval_id, approval_seq, approved)
					VALUES('update_task', 't' || ?1, '{"name":"mine"}', '{"name":"base"}', '', ?2, '{}', 'old', '2020-01-01T00:00:00Z', ?3, ?1, '{}')`, seq, c.entry, apvA); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.db.Exec("CREATE TRIGGER under " + c.trigger); err != nil {
				t.Fatal(err)
			}
			dump := func() (out string) {
				must(t, s.db.QueryRow(`SELECT
					(SELECT group_concat(state || '|' || reason || '|' || finished_at || '|' || building || '|' || fingerprint || '|' || approved_by) FROM approvals)
					|| ' / ' || (SELECT group_concat(id || '|' || state || '|' || approved || '|' || signature || '|' || base || '|' || last_error || '|' || verify, ' ')
						FROM (SELECT * FROM outbox ORDER BY id))`).Scan(&out))
				return out
			}
			before := dump()
			if err := c.call(s); !errors.Is(err, errOpState) {
				t.Errorf("error %v, want %v", err, errOpState)
			}
			if after := dump(); after != before {
				t.Errorf("written:\n before %s\n after  %s", before, after)
			}
		})
	}
}
