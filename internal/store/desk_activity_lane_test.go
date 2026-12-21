package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #315 (openspec/changes/archive/2026-12-22-activity-lane design.md 4・5・10 章): an activity row carries
// the lane of the entry point that wrote it (desk.WithLane), an approval's row the
// approval's; the system's rows none; a lane not approval.ValidLane is never written nor read.

func lastRow(t *testing.T, s *Store) readmodel.DeskActivity {
	t.Helper()
	acts, err := s.DeskActivity(context.Background(), 0, 1)
	must(t, err)
	if len(acts) != 1 {
		t.Fatalf("rows = %+v", acts)
	}
	return acts[0]
}

// 1・8: a write under a lane carries it; none, or one not well formed, carries none.
func TestDeskActivityLaneOfTheWriter(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	p, err := s.DeskCreateProject(desk.WithLane(ctx, "prj-a"), desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	if a := lastRow(t, s); a.Lane != "prj-a" || a.By != desk.ByTUI {
		t.Fatalf("row = %+v", a)
	}
	for _, lane := range []string{"", "../x", "bad lane\x1b", "-a", string(make([]byte, 65))} {
		_, err := s.DeskCreateTask(desk.WithLane(ctx, lane), desk.NewTask{ProjectGID: p, Name: "x"}, "mcp:x", testNow)
		must(t, err)
		if a := lastRow(t, s); a.Lane != "" {
			t.Fatalf("lane %q: row = %+v", lane, a)
		}
		var raw string
		must(t, s.db.QueryRow("SELECT lane FROM desk_activity ORDER BY id DESC LIMIT 1").Scan(&raw))
		if raw != "" {
			t.Fatalf("lane %q: column = %q", lane, raw)
		}
	}
	// a context without a lane
	_, err = s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "y"}, "cli", testNow)
	must(t, err)
	if a := lastRow(t, s); a.Lane != "" {
		t.Fatalf("row = %+v", a)
	}
}

// 5: the system's writes carry no lane, whatever the context carries.
func TestDeskActivityLaneNotOnSystemRows(t *testing.T) {
	s := newTestStore(t)
	ctx := desk.WithLane(context.Background(), "prj-a")
	_, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.BySystem, testNow)
	must(t, err)
	if a := lastRow(t, s); a.Lane != "" || a.By != desk.BySystem {
		t.Fatalf("row = %+v", a)
	}
}

// 5: the unlink_task rows asagao writes by system while an entry point of a lane sends a
// local project (dropProjectLinks turns w.by to the system) carry no lane.
func TestDeskActivityLaneNotOnSystemUnlink(t *testing.T) {
	ctx := desk.WithLane(context.Background(), "prj-c")
	s, p, _, _ := linkStore(t)
	_, err := s.DeskLink(ctx, []string{"1301", "1302"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskClaimProjectSend(ctx, p, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskProjectSentWith(ctx, p, "777", true, desk.ByTUI, testNow))
	_, err = s.DeskDropProjectLinks(ctx, p, []string{"1301"}, desk.ByTUI, testNow)
	must(t, err)
	acts, err := s.DeskActivity(context.Background(), 0, 0)
	must(t, err)
	unlinks, laned := 0, 0
	for _, a := range acts {
		if a.Action == string(desk.ActionUnlinkTask) {
			unlinks++
			if a.By != desk.BySystem || a.Lane != "" {
				t.Fatalf("unlink row = %+v", a)
			}
		} else if a.Lane == "prj-c" {
			laned++ // (the entry point's own rows: the links, the send)
		}
	}
	if unlinks == 0 || laned == 0 {
		t.Fatalf("unlink_task rows %d, the entry point's %d: %+v", unlinks, laned, acts)
	}
}

// 6: a row from before the column has none; a lane put in the column by hand that is not
// a lane reads as none.
func TestDeskActivityLaneRead(t *testing.T) {
	s := newTestStore(t)
	ins := `INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids, lane) VALUES('2026-12-01T00:00:00Z', 'tui', 'create_task', 'desk:t', '', 'n', '[]', ?)`
	for _, lane := range []string{"", "bad lane\x1b", "prj-ok", "../x"} {
		if _, err := s.db.Exec(ins, lane); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.DeskActivityAfter(context.Background(), 0, 0)
	must(t, err)
	var got []string
	for _, r := range page.Rows {
		got = append(got, r.Lane)
	}
	if !slices.Equal(got, []string{"", "", "prj-ok", ""}) {
		t.Fatalf("lanes = %q", got)
	}
}

// queuedWithLane queues an update of t1 as an agent's call of lane prj-b (approval apvA).
func queuedWithLane(t *testing.T) *Store {
	t.Helper()
	s := textFieldStore(t)
	must(t, s.UpdateTaskLocal(desk.WithLane(asQueueLane(apvA, "update_task", "prj-b"), "prj-b"), "t1",
		map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	return s
}

// 4: approved in a TUI of lane prj-a and sent: approval_sent by tui, of the approval's
// lane prj-b.
func TestApprovalSentRowHasTheApprovalsLane(t *testing.T) {
	s := queuedWithLane(t)
	ctx := desk.WithLane(asTUI(context.Background()), "prj-a")
	fp, err := s.ApprovalFingerprint(ctx, apvA, nil)
	must(t, err)
	r := approveReq(apvA)
	r.Fingerprint = fp
	if changed, err := s.ApproveApproval(ctx, r); err != nil || changed {
		t.Fatalf("approve: %v %v", changed, err)
	}
	for _, op := range approvalOpsOf(t, s, apvA) {
		must(t, s.CompleteApprovedOp(ctx, op.ID))
	}
	_, err = s.SettleApprovals(ctx, testNow)
	must(t, err)
	if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent); a.By != desk.ByTUI || a.Lane != "prj-b" {
		t.Fatalf("row = %+v", a)
	}
}

// 4: approved on the web page: prj-b too.
func TestApprovalSentByWebRowHasTheApprovalsLane(t *testing.T) {
	s := queuedWithLane(t)
	ctx := context.Background()
	web := audit.WithWho(ctx, audit.Who{By: audit.ByWeb})
	fp, err := s.ApprovalFingerprint(web, apvA, nil)
	must(t, err)
	r := approveReq(apvA)
	r.By, r.Fingerprint = string(approval.ByWeb), fp
	if changed, err := s.ApproveApproval(web, r); err != nil || changed {
		t.Fatalf("approve: %v %v", changed, err)
	}
	for _, op := range approvalOpsOf(t, s, apvA) {
		must(t, s.CompleteApprovedOp(ctx, op.ID))
	}
	_, err = s.SettleApprovals(ctx, testNow)
	must(t, err)
	if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent); a.By != desk.ByWeb || a.Lane != "prj-b" {
		t.Fatalf("row = %+v", a)
	}
}

// 4: discarded in a TUI of lane prj-a, dropped by a reset, held, failed: prj-b, each.
func TestApprovalOtherRowsHaveTheApprovalsLane(t *testing.T) {
	t.Run("rejected", func(t *testing.T) {
		s := queuedWithLane(t)
		must(t, s.DiscardApproval(desk.WithLane(asTUI(context.Background()), "prj-a"), apvA, testNow, false))
		if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected); a.By != desk.ByTUI || a.Lane != "prj-b" {
			t.Fatalf("row = %+v", a)
		}
	})
	t.Run("reset", func(t *testing.T) {
		s := queuedWithLane(t)
		if _, err := s.ResetUpTo(desk.WithLane(context.Background(), "prj-a"), AnyUnsent, testNow); err != nil {
			t.Fatal(err)
		}
		if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected); a.By != desk.BySystem || a.Lane != "prj-b" {
			t.Fatalf("row = %+v", a)
		}
	})
	t.Run("held and failed", func(t *testing.T) {
		s := queuedWithLane(t)
		ctx := context.Background()
		must(t, s.HoldApproval(ctx, apvA, "止めた"))
		approveAll(t, s, apvA)
		must(t, s.FailApproval(ctx, apvA, "断られた"))
		rows := approvalRows(t, s, apvA)
		if len(rows) != 2 || rows[0].Action != string(desk.ActionApprovalHeld) || rows[1].Action != string(desk.ActionApprovalFailed) {
			t.Fatalf("rows = %+v", rows)
		}
		for _, a := range rows {
			if a.By != desk.BySystem || a.Lane != "prj-b" {
				t.Fatalf("row = %+v", a)
			}
		}
	})
	t.Run("no lane", func(t *testing.T) {
		s := textFieldStore(t)
		must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		sealed(t, s, apvA)
		must(t, s.DiscardApproval(desk.WithLane(asTUI(context.Background()), "prj-a"), apvA, testNow, false))
		if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected); a.Lane != "" {
			t.Fatalf("row = %+v", a)
		}
	})
	t.Run("bad lane in approvals", func(t *testing.T) {
		s := queuedWithLane(t)
		if _, err := s.db.Exec("UPDATE approvals SET lane = ? WHERE id = ?", "bad lane\x1b", apvA); err != nil {
			t.Fatal(err)
		}
		must(t, s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false))
		if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected); a.Lane != "" {
			t.Fatalf("row = %+v", a)
		}
	})
}
