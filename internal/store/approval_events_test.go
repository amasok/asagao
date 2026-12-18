package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #292 段 1 (openspec/changes/archive/2026-12-18-approval-events design.md 3〜5 章・12 章): what became of
// an approval is a row of the local activity, written once with the change of its state,
// with the projects of its tasks; every activity row carries its projects.

// approvalRows are the activity rows of approval id, oldest first.
func approvalRows(t *testing.T, s *Store, id string) []readmodel.DeskActivity {
	t.Helper()
	page, err := s.DeskActivityAfter(context.Background(), 0, 0)
	must(t, err)
	var out []readmodel.DeskActivity
	for _, a := range page.Rows {
		if a.ApprovalID == id {
			out = append(out, a)
		}
	}
	return out
}

// approveAll approves approval id as the TUI with the fingerprint it has now.
func approveAll(t *testing.T, s *Store, id string) {
	t.Helper()
	ctx := asTUI(context.Background())
	fp, err := s.ApprovalFingerprint(ctx, id, nil)
	must(t, err)
	r := approveReq(id)
	r.Fingerprint = fp
	changed, err := s.ApproveApproval(ctx, r)
	must(t, err)
	if changed {
		t.Fatal("the approval changed")
	}
}

func oneRow(t *testing.T, rows []readmodel.DeskActivity, action desk.Action) readmodel.DeskActivity {
	t.Helper()
	if len(rows) != 1 || rows[0].Action != string(action) {
		t.Fatalf("rows = %+v, want one %s", rows, action)
	}
	return rows[0]
}

// 1: discarding an approval in the TUI is one approval_rejected row, by tui, with its kind,
// first task and the task's projects; and no summary but in the name.
func TestApprovalRejectedRow(t *testing.T) {
	s := textFieldStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	must(t, s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false))
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
	if a.By != desk.ByTUI || a.ApprovalKind != "update_task" || a.TargetGID != "t1" || a.SentTo != "" ||
		!slices.Equal(a.ProjectGIDs, []string{"p1"}) || a.ProjectGID != "" {
		t.Fatalf("row = %+v", a)
	}
	// discarded already: refused, no second row
	if err := s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false); !errors.Is(err, ErrApprovalCannotDiscard) {
		t.Fatalf("again: %v", err)
	}
	oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
}

// sendLocal makes a local task (with a subtask) in a local project and queues its send to
// Asana as an agent's send_to_asana awaiting approval apvA.
func sendLocal(t *testing.T, s *Store) (project, task, sub, local string) {
	t.Helper()
	ctx := context.Background()
	project, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	task, err = s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: project, Name: "上げる"}, desk.ByTUI, testNow)
	must(t, err)
	sub, err = s.DeskCreateTask(ctx, desk.NewTask{ParentGID: task, Name: "下"}, desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(asQueue(apvA, "send_to_asana"), sendInput(task), "mcp:x", testNow)
	must(t, err)
	sealed(t, s, apvA)
	return project, task, sub, res.TaskGID
}

// 1: a send_to_asana discarded: its task is the local task (desk:), its projects the local
// project's and where it was to go.
func TestApprovalRejectedSendToAsana(t *testing.T) {
	s := approvalStore(t)
	project, task, _, _ := sendLocal(t, s)
	must(t, s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false))
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
	if a.TargetGID != task || a.SentTo != "" || a.ApprovalKind != "send_to_asana" || !slices.Contains(a.ProjectGIDs, project) {
		t.Fatalf("row = %+v (task %s, project %s)", a, task, project)
	}
}

// 2: approved and sent: approval_sent once, by who approved it, with the local task and the
// Asana task made; the sent row before it carries the same two.
func TestApprovalSentSendToAsana(t *testing.T) {
	s := approvalStore(t)
	ctx := context.Background()
	project, task, sub, local := sendLocal(t, s)
	approveAll(t, s, apvA)
	ops := approvalOpsOf(t, s, apvA)
	slices.SortFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	must(t, s.CompleteCreate(ctx, ops[0].ID, local, "777", nil))
	for _, op := range ops[1:] {
		if op.Kind == OpCreateTask {
			must(t, s.CompleteCreate(ctx, op.ID, op.TaskGID, "778", nil))
		} else {
			must(t, s.CompleteApprovedOp(ctx, op.ID))
		}
	}
	done, err := s.SettleApprovals(ctx, testNow)
	must(t, err)
	if len(done) != 1 {
		t.Fatalf("done = %v", done)
	}
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent)
	if a.TargetGID != task || a.SentTo != "777" || a.By != desk.ByTUI || !slices.Contains(a.ProjectGIDs, project) {
		t.Fatalf("row = %+v", a)
	}
	page, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	var sent *readmodel.DeskActivity
	for i, r := range page.Rows {
		if r.Action == string(desk.ActionSent) && r.TargetGID == task {
			sent = &page.Rows[i]
		}
	}
	if sent == nil || sent.SentTo != "777" || sent.ID >= a.ID || !slices.Contains(sent.ProjectGIDs, project) {
		t.Fatalf("sent row = %+v (approval's %d)", sent, a.ID)
	}
	// settling again writes nothing more
	if _, err := s.SettleApprovals(ctx, testNow); err != nil {
		t.Fatal(err)
	}
	oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent)
	_ = sub
}

// 1a: the top task sent, its subtask refused: approval_failed carries the local task and
// the Asana task made all the same.
func TestApprovalFailedAfterTheTopWasSent(t *testing.T) {
	s := approvalStore(t)
	ctx := context.Background()
	_, task, _, local := sendLocal(t, s)
	approveAll(t, s, apvA)
	ops := approvalOpsOf(t, s, apvA)
	slices.SortFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	if len(ops) < 2 {
		t.Fatalf("ops = %+v", ops)
	}
	must(t, s.CompleteCreate(ctx, ops[0].ID, local, "777", nil))
	if _, err := s.db.Exec("UPDATE outbox SET state = 'failed', last_error = 'Asana が断った: 秘密の文' WHERE id = ?", ops[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleApprovals(ctx, testNow); err != nil {
		t.Fatal(err)
	}
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalFailed)
	if a.TargetGID != task || a.SentTo != "777" || a.By != desk.BySystem {
		t.Fatalf("row = %+v", a)
	}
	if a.Name == "Asana が断った: 秘密の文" {
		t.Fatal("the reason is in the row")
	}
}

// 3: refused → approval_failed, the check before sending → approval_held, once each; a
// call that changes nothing (failed again) writes nothing.
func TestApprovalFailedAndHeldRows(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	must(t, s.HoldApproval(ctx, apvA, "確かめで止めた"))
	oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalHeld)
	approveAll(t, s, apvA)
	must(t, s.FailApproval(ctx, apvA, "断られた"))
	must(t, s.FailApproval(ctx, apvA, "断られた"))
	rows := approvalRows(t, s, apvA)
	if len(rows) != 2 || rows[1].Action != string(desk.ActionApprovalFailed) || rows[1].By != desk.BySystem ||
		rows[1].TargetGID != "t1" || !slices.Equal(rows[1].ProjectGIDs, []string{"p1"}) {
		t.Fatalf("rows = %+v", rows)
	}
}

// 10 章: two processes settling one approval at once write one row.
func TestApprovalSentOnceUnderRace(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	approveAll(t, s, apvA)
	for _, op := range approvalOpsOf(t, s, apvA) {
		must(t, s.CompleteApprovedOp(ctx, op.ID))
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := s.SettleApprovals(ctx, testNow); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalSent)
	if a.By != desk.ByTUI || a.TargetGID != "t1" {
		t.Fatalf("row = %+v", a)
	}
}

// 4: when the row cannot be written, the state does not change either.
func TestApprovalRowAndStateTogether(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	approveAll(t, s, apvA)
	if _, err := s.db.Exec(`CREATE TRIGGER no_rows BEFORE INSERT ON desk_activity WHEN NEW.approval_id <> ''
		BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.FailApproval(ctx, apvA, "x"); err == nil {
		t.Fatal("failed without its row")
	}
	if state, _, _, err := s.ApprovalState(ctx, apvA); err != nil || state != approval.StateSending {
		t.Fatalf("state = %s, %v", state, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER no_rows"); err != nil {
		t.Fatal(err)
	}
	if rows := approvalRows(t, s, apvA); len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
}

// 1: a reset drops the approvals awaiting: approval_rejected by the system, with the task
// and its projects as they were before the cache went.
func TestApprovalRejectedByReset(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	if _, err := s.ResetUpTo(ctx, AnyUnsent, testNow); err != nil {
		t.Fatal(err)
	}
	a := oneRow(t, approvalRows(t, s, apvA), desk.ActionApprovalRejected)
	if a.By != desk.BySystem || a.TargetGID != "t1" || !slices.Equal(a.ProjectGIDs, []string{"p1"}) {
		t.Fatalf("row = %+v", a)
	}
}

// 5: a local subtask placed on an Asana subtask is of the project of the Asana task above;
// a local project's subtask, of that project.
func TestActivityProjectsOfSubtasks(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t3", Name: "Asana のサブタスク", Parent: &asana.Ref{GID: "t1"}}}))
	placed, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "t3", Name: "置いた"}, desk.ByTUI, testNow)
	must(t, err)
	under, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: placed, Name: "その下"}, desk.ByTUI, testNow)
	must(t, err)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	top, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "上"}, desk.ByTUI, testNow)
	must(t, err)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: top, Name: "下"}, desk.ByTUI, testNow)
	must(t, err)
	page, err := s.DeskActivityAfter(ctx, 0, 0)
	must(t, err)
	want := map[string][]string{placed: {"p1"}, under: {"p1"}, sub: {p}}
	for _, a := range page.Rows {
		if w, ok := want[a.TargetGID]; ok && a.Action == string(desk.ActionCreateTask) {
			if !slices.Equal(a.ProjectGIDs, w) {
				t.Errorf("%s: projects %v, want %v", a.TargetGID, a.ProjectGIDs, w)
			}
			delete(want, a.TargetGID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("no rows for %v", want)
	}
	// deleted: the projects decided before the rows go
	_, err = s.DeskDeleteTask(ctx, under, desk.ByTUI, testNow, nil)
	must(t, err)
	acts, err := s.DeskActivity(ctx, 0, 1)
	must(t, err)
	if len(acts) != 1 || acts[0].Action != string(desk.ActionDeleteTask) || !slices.Equal(acts[0].ProjectGIDs, []string{"p1"}) {
		t.Fatalf("delete row = %+v", acts)
	}
}

// taskProjectsTx stops after maxProjectHops tasks, and takes a "local:" gid as Asana gave it.
func TestTaskProjectsHopsAndLocal(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	tasks := []asana.Task{{GID: "a0", Name: "0", Memberships: []asana.Membership{{Project: &asana.Ref{GID: "pp"}}}}}
	for i := 1; i <= maxProjectHops; i++ {
		tasks = append(tasks, asana.Task{GID: "a" + string(rune('0'+i)), Name: "x", Parent: &asana.Ref{GID: "a" + string(rune('0'+i-1))}})
	}
	must(t, s.UpsertTasks(ctx, tasks))
	near, err := taskProjectsTx(ctx, s.db, "a"+string(rune('0'+maxProjectHops-1)))
	must(t, err)
	far, err := taskProjectsTx(ctx, s.db, "a"+string(rune('0'+maxProjectHops)))
	must(t, err)
	if !slices.Equal(near, []string{"pp"}) || far != nil {
		t.Fatalf("near %v, far %v", near, far)
	}
	must(t, recordResultDB(ctx, s, resultPrefixTask, gid.Prefix+"zz", "a0"))
	if ps, err := taskProjectsTx(ctx, s.db, gid.Prefix+"zz"); err != nil || !slices.Equal(ps, []string{"pp"}) {
		t.Fatalf("local: %v, %v", ps, err)
	}
	// a dropped write is of its task's projects (design 5.2)
	must(t, s.tx(ctx, func(tx *sql.Tx) error {
		return noteDropped(ctx, tx, Discard{ID: 9, Kind: outbox.KindUpdateTask, TaskGID: "a3"}, placeAsana)
	}))
	page, err := s.AsanaChangesAfter(ctx, 0, 0)
	must(t, err)
	if len(page.Rows) != 1 || !slices.Equal(page.Rows[0].ProjectGIDs, []string{"pp"}) {
		t.Fatalf("dropped = %+v", page.Rows)
	}
}
