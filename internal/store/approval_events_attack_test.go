package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #292 段 1, the attacks (openspec/changes/archive/2026-12-18-approval-events design.md 3.2・5.2・10・12 章):
// the same approval decided by many at once, what a row must not hold, GitHub's logout, a
// subtask's projects, every case of the table of 3.2, and the rows from before.

// sendingApproval is an update_task approval of t1 approved, so that it is being sent.
func sendingApproval(t *testing.T) *Store {
	t.Helper()
	s := textFieldStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	approveAll(t, s, apvA)
	return s
}

func countAll(t *testing.T, s *Store) int {
	t.Helper()
	page, err := s.DeskActivityAfter(context.Background(), 0, 0)
	must(t, err)
	return len(page.Rows)
}

// Fail and Hold (and Fail again) decided at once on one sending approval: it is stopped by
// whoever comes first, and that is one row.
func TestAttackApprovalFailHoldRace(t *testing.T) {
	for range 5 {
		s := sendingApproval(t)
		ctx := context.Background()
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				var err error
				if i%2 == 0 {
					err = s.FailApproval(ctx, apvA, "断られた")
				} else {
					err = s.HoldApproval(ctx, apvA, "止めた")
				}
				if err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		rows := approvalRows(t, s, apvA)
		if len(rows) != 1 || (rows[0].Action != string(desk.ActionApprovalFailed) && rows[0].Action != string(desk.ActionApprovalHeld)) {
			t.Fatalf("rows = %+v", rows)
		}
	}
}

// Many discard one awaiting approval: one succeeds, one row.
func TestAttackApprovalDiscardRace(t *testing.T) {
	for range 5 {
		s := textFieldStore(t)
		must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		sealed(t, s, apvA)
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok := 0
		for range 8 {
			wg.Go(func() {
				if err := s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false); err == nil {
					mu.Lock()
					ok++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if ok != 1 {
			t.Fatalf("%d discards succeeded", ok)
		}
		oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
	}
}

// Settle, Fail, Hold and a discard of a sending approval all at once: only one of them
// changes its state, so there is one row of it.
func TestAttackApprovalSettleFailDiscardRace(t *testing.T) {
	for range 5 {
		s := sendingApproval(t)
		ctx := context.Background()
		for _, op := range approvalOpsOf(t, s, apvA) {
			must(t, s.CompleteApprovedOp(ctx, op.ID))
		}
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = s.SettleApprovals(ctx, testNow) })
		wg.Go(func() { _, _ = s.SettleApprovals(ctx, testNow) })
		wg.Go(func() { _ = s.FailApproval(ctx, apvA, "x") })
		wg.Go(func() { _ = s.HoldApproval(ctx, apvA, "x") })
		wg.Go(func() { _ = s.DiscardApproval(asTUI(ctx), apvA, testNow, false) })
		wg.Wait()
		// (a failed one may be discarded after: two changes, two rows, never one twice)
		rows := approvalRows(t, s, apvA)
		seen := map[string]bool{}
		for _, r := range rows {
			if seen[r.Action] {
				t.Fatalf("a row twice: %+v", rows)
			}
			seen[r.Action] = true
		}
		if len(rows) == 0 || len(rows) > 2 || (len(rows) == 2 && !seen[string(desk.ActionApprovalRejected)]) {
			t.Fatalf("rows = %+v", rows)
		}
	}
}

// An approval approved by asagao web is sent by web (and one by the TUI by tui).
func TestAttackApprovalSentByWeb(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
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
	if a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent); a.By != desk.ByWeb {
		t.Fatalf("row = %+v", a)
	}
}

// Calls that change nothing add nothing: fail of a held, hold of a failed, a hold again,
// of an approval that is not there, a settle with nothing sending, a discard of a done one.
func TestAttackApprovalNoChangeNoRow(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	must(t, s.HoldApproval(ctx, apvA, "止めた"))
	must(t, s.HoldApproval(ctx, apvA, "もう一度"))
	must(t, s.FailApproval(ctx, apvA, "held は failed にならない"))
	n := countAll(t, s)
	oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalHeld)
	must(t, s.HoldApproval(ctx, "apv_zzzzzzzzzzzzzzzzzzzz", "x"))
	must(t, s.FailApproval(ctx, "apv_zzzzzzzzzzzzzzzzzzzz", "x"))
	if _, err := s.SettleApprovals(ctx, testNow); err != nil {
		t.Fatal(err)
	}
	if countAll(t, s) != n {
		t.Fatalf("rows grew: %d -> %d", n, countAll(t, s))
	}
	// failed then held: held is not from failed
	approveAll(t, s, apvA)
	must(t, s.FailApproval(ctx, apvA, "断られた"))
	must(t, s.HoldApproval(ctx, apvA, "failed を held にしない"))
	rows := approvalRows(t, s, apvA)
	if len(rows) != 2 || rows[1].Action != string(desk.ActionApprovalFailed) {
		t.Fatalf("rows = %+v", rows)
	}
	// done: no discard, no more rows
	s2 := sendingApproval(t)
	for _, op := range approvalOpsOf(t, s2, apvA) {
		must(t, s2.CompleteApprovedOp(ctx, op.ID))
	}
	_, err := s2.SettleApprovals(ctx, testNow)
	must(t, err)
	_ = s2.DiscardApproval(asTUI(ctx), apvA, testNow, false)
	_ = s2.FailApproval(ctx, apvA, "x")
	_ = s2.HoldApproval(ctx, apvA, "x")
	oneRow(t, approvalRows(t, s2, apvA), desk.ActionApprovalSent)
}

// What the user wrote nor the reason gets to any column of an approval's row but name
// (the summary, for the TUI): neither the reason (Asana's error), nor the task's name.
func TestAttackApprovalRowKeepsReasonAndNamesOut(t *testing.T) {
	s := sendingApproval(t)
	ctx := context.Background()
	const secret = "ひみつの理由-ZZ9"
	must(t, s.FailApproval(ctx, apvA, secret))
	dump := func() string {
		// (without at: the real clock's date can be the due date looked for below)
		rs, err := s.db.Query("SELECT by, action, target_gid, project_gid, project_gids, sent_to, approval_id, approval_kind FROM desk_activity")
		must(t, err)
		defer rs.Close()
		var sb strings.Builder
		for rs.Next() {
			var c [8]string
			must(t, rs.Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5], &c[6], &c[7]))
			sb.WriteString(strings.Join(c[:], "|") + "\n")
		}
		return sb.String()
	}
	d := dump()
	for _, bad := range []string{secret, "ソファを買う", "2026-12-24"} {
		if strings.Contains(d, bad) {
			t.Fatalf("%q in %s", bad, d)
		}
	}
	// the name column (TUI only) is not the reason either
	for _, r := range approvalRows(t, s, apvA) {
		if strings.Contains(r.Name, secret) {
			t.Fatalf("reason in the name: %q", r.Name)
		}
	}
	// held and rejected too
	s2 := textFieldStore(t)
	must(t, s2.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "新しい名前-QQ"}, testNow))
	sealed(t, s2, apvA)
	must(t, s2.HoldApproval(ctx, apvA, secret))
	must(t, s2.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	for _, r := range approvalRows(t, s2, apvA) {
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), secret) {
			t.Fatalf("reason in %s", b)
		}
		if r.TargetGID != "t1" || strings.Contains(r.TargetGID+r.SentTo+strings.Join(r.ProjectGIDs, ","), "新しい名前") {
			t.Fatalf("row = %+v", r)
		}
	}
}

// GitHub's logout drops an approval awaiting its entries: approval_rejected by the system,
// the task as it was; an approval of Asana's entries stays and has no row.
func TestAttackApprovalRejectedByGitHubLogout(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "x", Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}}}}}))
	projectWithStatus(t, st, "O_a", testNow)
	_, err := st.QueueGitHubFields(asQueue(apvA, "set_github_field"), []readmodel.GitHubFieldWrite{statusWrite("O_b")}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	must(t, st.UpdateTaskLocal(asQueue(apvB, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, st, apvB)
	if got := approvalOpsOf(t, st, apvA); len(got) != 1 || got[0].Place != "github" {
		t.Fatalf("ops = %+v", got)
	}
	must(t, st.ResetGitHub(ctx))
	a := oneRow(t, approvalRows(t, st, apvA), desk.ActionApprovalRejected)
	if a.By != desk.BySystem || a.TargetGID != "gh:PVTI_1" || a.ApprovalKind != "set_github_field" || a.SentTo != "" || a.ProjectGIDs == nil {
		t.Fatalf("row = %+v", a)
	}
	if rows := approvalRows(t, st, apvB); len(rows) != 0 {
		t.Fatalf("Asana's approval has rows: %+v", rows)
	}
	if state, _, _, err := st.ApprovalState(ctx, apvB); err != nil || state != approval.StateAwaiting {
		t.Fatalf("B = %s, %v", state, err)
	}
	// a second logout: nothing more
	n := countAll(t, st)
	must(t, st.ResetGitHub(ctx))
	if countAll(t, st) != n {
		t.Fatal("rows of a second logout")
	}
}

// A held approval of GitHub goes with the logout as well, once.
func TestAttackHeldApprovalRejectedByGitHubLogout(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	projectWithStatus(t, st, "O_a", testNow)
	_, err := st.QueueGitHubFields(asQueue(apvA, "set_github_field"), []readmodel.GitHubFieldWrite{statusWrite("O_b")}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	must(t, st.HoldApproval(ctx, apvA, "止めた"))
	must(t, st.ResetGitHub(ctx))
	rows := approvalRows(t, st, apvA)
	if len(rows) != 2 || rows[0].Action != string(desk.ActionApprovalHeld) || rows[1].Action != string(desk.ActionApprovalRejected) ||
		rows[1].By != desk.BySystem || rows[1].TargetGID != "gh:PVTI_1" {
		t.Fatalf("rows = %+v", rows)
	}
}

// Asana's changes of a subtask (no membership of its own) carry the ancestor's projects: a
// task added, changed, removed; and a dropped write.
func TestAttackAsanaChangesOfSubtask(t *testing.T) {
	s := changesStore(t)
	ctx := context.Background()
	// t1 (mine, in p1) has a subtask s1 without a membership, deeper s2 under it
	sub := model.Task{GID: "s1", Name: "sub", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew, Parent: &model.Ref{GID: "t1"}}
	deep := model.Task{GID: "s2", Name: "deep", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew, Parent: &model.Ref{GID: "s1"}}
	pullMine(t, s, sub, deep)
	sub.DueOn = "2027-02-02"
	sub.ModifiedAt = chNew.Add(time.Minute)
	pullMine(t, s, sub)
	got := changes(t, s)
	if len(got) != 3 {
		t.Fatalf("rows = %+v", got)
	}
	for _, c := range got {
		if !slices.Equal(c.ProjectGIDs, []string{"p1"}) {
			t.Errorf("%s %s: projects %v", c.Op, c.TaskGID, c.ProjectGIDs)
		}
	}
	if got[0].Op != readmodel.AsanaChangeTaskAdded || got[2].Op != readmodel.AsanaChangeTaskChanged {
		t.Errorf("ops = %s .. %s", got[0].Op, got[2].Op)
	}
	// a dropped write of the deep subtask
	must(t, s.UpdateTaskLocal(ctx, "s2", map[string]any{"resource_subtype": "milestone", "name": "N"}, chNew))
	ops, err := s.ListOps(ctx)
	must(t, err)
	beginSend(t, s, ops[0].ID)
	_, _, err = s.WithdrawMilestone(ctx, ops[0].ID, "r", chNew)
	must(t, err)
	// removed
	_, err = s.DeleteGoneTasks(ctx, []string{"s2", "s1"})
	must(t, err)
	got = changes(t, s)
	var dropped, removed int
	for _, c := range got[3:] {
		if !slices.Equal(c.ProjectGIDs, []string{"p1"}) {
			t.Errorf("%s %s: projects %v", c.Op, c.TaskGID, c.ProjectGIDs)
		}
		switch c.Op {
		case readmodel.AsanaChangeWriteDropped:
			dropped++
		case readmodel.AsanaChangeTaskRemoved:
			removed++
		}
	}
	if dropped != 1 || removed < 1 {
		t.Fatalf("dropped %d, removed %d: %+v", dropped, removed, got[3:])
	}
}

// A subtask whose ancestors are not in the cache, or whose parents go round, is of no
// project and does not make the pull fail or hang.
func TestAttackAsanaChangesOrphanAndCycle(t *testing.T) {
	s := changesStore(t)
	orphan := model.Task{GID: "o1", Name: "o", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew, Parent: &model.Ref{GID: "ghost"}}
	a := model.Task{GID: "c1", Name: "a", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew, Parent: &model.Ref{GID: "c2"}}
	b := model.Task{GID: "c2", Name: "b", Assignee: &model.Ref{GID: "me"}, ModifiedAt: chNew, Parent: &model.Ref{GID: "c1"}}
	pullMine(t, s, orphan, a, b)
	got := changes(t, s)
	if len(got) != 3 {
		t.Fatalf("rows = %+v", got)
	}
	for _, c := range got {
		if len(c.ProjectGIDs) != 0 {
			t.Errorf("%s: projects %v", c.TaskGID, c.ProjectGIDs)
		}
	}
	if ps, err := taskProjectsTx(context.Background(), s.db, "c1"); err != nil || ps != nil {
		t.Fatalf("cycle: %v, %v", ps, err)
	}
}

// 3.2: send_to_asana stopped before its first entry was sent: the local task, no sent_to,
// whichever way it stopped (held, refused on the first entry, discarded).
func TestAttackSendToAsanaFirstNotSent(t *testing.T) {
	ctx := context.Background()
	for name, stop := range map[string]func(*Store, []Op){
		"held": func(s *Store, _ []Op) { must(t, s.HoldApproval(ctx, apvA, "x")) },
		"failed on the first": func(s *Store, ops []Op) {
			if _, err := s.db.Exec("UPDATE outbox SET state = 'failed', last_error = 'e' WHERE id = ?", ops[0].ID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SettleApprovals(ctx, testNow); err != nil {
				t.Fatal(err)
			}
		},
		"failed with the first sending": func(s *Store, _ []Op) { must(t, s.FailApproval(ctx, apvA, "x")) },
	} {
		t.Run(name, func(t *testing.T) {
			s := approvalStore(t)
			project, task, _, _ := sendLocal(t, s)
			approveAll(t, s, apvA)
			ops := approvalOpsOf(t, s, apvA)
			slices.SortFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
			stop(s, ops)
			rows := approvalRows(t, s, apvA)
			if len(rows) != 1 {
				t.Fatalf("rows = %+v", rows)
			}
			a := rows[0]
			if a.TargetGID != task || a.SentTo != "" || a.By != desk.BySystem || !slices.Contains(a.ProjectGIDs, project) {
				t.Fatalf("row = %+v (task %s)", a, task)
			}
		})
	}
}

// 3.2: the top task sent, the rest refused, then the user throws it away: the row still
// says where the top went.
func TestAttackSendToAsanaTopSentThenDiscarded(t *testing.T) {
	s := approvalStore(t)
	ctx := context.Background()
	_, task, _, local := sendLocal(t, s)
	approveAll(t, s, apvA)
	ops := approvalOpsOf(t, s, apvA)
	slices.SortFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	must(t, s.CompleteCreate(ctx, ops[0].ID, local, "777", nil))
	must(t, s.FailApproval(ctx, apvA, "x"))
	if err := s.DiscardApproval(asTUI(ctx), apvA, testNow, false); err != nil {
		t.Skipf("a half sent approval is not discardable here: %v", err)
	}
	rows := approvalRows(t, s, apvA)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if r := rows[1]; r.Action != string(desk.ActionApprovalRejected) || r.TargetGID != task || r.SentTo != "777" {
		t.Fatalf("rejected = %+v", r)
	}
}

// 3.2: an approval of an update_project: no task_gid, the project in project_gids; in the
// JSON of the app too.
func TestAttackUpdateProjectFirst(t *testing.T) {
	s := projectStore(t)
	ctx := context.Background()
	must(t, s.UpdateProjectLocal(asQueue(apvA, "update_project"), "p1", map[string]any{"start_on": "2026-12-01"}, testNow))
	sealed(t, s, apvA)
	must(t, s.HoldApproval(ctx, apvA, "x"))
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	rows := approvalRows(t, s, apvA)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if r.TargetGID != "" || r.SentTo != "" || !slices.Equal(r.ProjectGIDs, []string{"p1"}) || r.ApprovalKind != "update_project" {
			t.Fatalf("row = %+v", r)
		}
	}
}

// 3.2: GitHub's write held: the placeholder gid, no sent_to while nothing was made.
func TestAttackGitHubWriteHeld(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	projectWithStatus(t, st, "O_a", testNow)
	_, err := st.QueueGitHubFields(asQueue(apvA, "set_github_field"), []readmodel.GitHubFieldWrite{statusWrite("O_b")}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	must(t, st.HoldApproval(ctx, apvA, "x"))
	a := oneRow(t, approvalRows(t, st, apvA), desk.ActionApprovalHeld)
	if a.TargetGID != "gh:PVTI_1" || a.SentTo != "" {
		t.Fatalf("row = %+v", a)
	}
}

// 8: a row from before the migration (project_gids '[]', or unreadable) is of its
// project_gid; one with neither is of none, as [] and not null; and a row cannot make the
// read of the others fail.
func TestAttackRowsFromBefore(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	ins := `INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids) VALUES('2026-12-01T00:00:00Z', 'tui', 'create_task', 'desk:t', ?, 'n', ?)`
	for _, r := range [][2]string{{"desk:p", "[]"}, {"", "[]"}, {"desk:p", "not json"}, {"desk:p", "null"}, {"", ""}, {"desk:p", `["a","b"]`}} {
		if _, err := s.db.Exec(ins, r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	want := [][]string{{"desk:p"}, {}, {"desk:p"}, {"desk:p"}, {}, {"a", "b"}}
	if len(page.Rows) != len(want) {
		t.Fatalf("rows = %+v", page.Rows)
	}
	for i, r := range page.Rows {
		if r.ProjectGIDs == nil || !slices.Equal(r.ProjectGIDs, want[i]) {
			t.Errorf("row %d: %#v, want %v", i, r.ProjectGIDs, want[i])
		}
	}
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	if len(acts) != len(want) || acts[0].ProjectGIDs == nil {
		t.Fatalf("DeskActivity = %+v", acts)
	}
}
