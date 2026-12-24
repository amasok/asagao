package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// Issue #393: an approval's entry that was sent (kept, state sent, until the approval ends)
// is in Asana already. It neither keeps a task Asana no longer has in the cache, nor counts
// as a change a reset loses.

// dropsOfT1 are the two ways a sync finds that Asana no longer has t1 (and only it).
var dropsOfT1 = map[string]func(context.Context, *Store) (int64, error){
	"PruneTasks": func(ctx context.Context, s *Store) (int64, error) {
		return s.PruneTasks(ctx, map[string]bool{"t2": true})
	},
	"DeleteGoneTasks": func(ctx context.Context, s *Store) (int64, error) {
		return s.DeleteGoneTasks(ctx, []string{"t1"})
	},
}

func hasTask(t *testing.T, s *Store, gid string) bool {
	t.Helper()
	_, err := s.GetTask(context.Background(), gid)
	if err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

// A task goes when only sent entries are left of it, and stays for an entry in any other
// state, with or without a sent one beside it.
func TestGoneTaskKeptOnlyForUndelivered(t *testing.T) {
	ctx := context.Background()
	for name, drop := range dropsOfT1 {
		for _, state := range outbox.States {
			for _, besideSent := range []bool{false, true} {
				s := attackStore(t)
				states := []outbox.State{state}
				if besideSent {
					states = append(states, outbox.StateSent)
				}
				for i, st := range states {
					if _, err := s.db.Exec(`INSERT INTO outbox(kind, task_gid, payload, state, created_at, approval_id, approval_seq)
						VALUES('update_task', 't1', '{"name":"x"}', ?, '2026-12-01T00:00:00Z', ?, ?)`, st, apvA, i+1); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := drop(ctx, s); err != nil {
					t.Fatal(err)
				}
				if got, want := hasTask(t, s, "t1"), state != outbox.StateSent; got != want {
					t.Errorf("%s, %s (beside a sent one: %v): kept = %v, want %v", name, state, besideSent, got, want)
				}
				if n := len(approvalOpsOf(t, s, apvA)); n != len(states) {
					t.Errorf("%s, %s: %d entries left of %d", name, state, n, len(states))
				}
			}
		}
	}
}

// A subtask with a change not sent stays when its parent, with sent entries only, goes; one
// with none goes with it.
func TestGoneParentLeavesTheUndeliveredSubtask(t *testing.T) {
	ctx := context.Background()
	for name, drop := range dropsOfT1 {
		s := attackStore(t)
		for _, c := range []string{"c1", "c2"} {
			if _, err := s.db.Exec("INSERT INTO tasks(gid, name, parent_gid) VALUES(?, ?, 't1')", c, c); err != nil {
				t.Fatal(err)
			}
		}
		for task, st := range map[string]outbox.State{"t1": outbox.StateSent, "c1": outbox.StateAwaitingApproval} {
			if _, err := s.db.Exec(`INSERT INTO outbox(kind, task_gid, payload, state, created_at, approval_id, approval_seq)
				VALUES('update_task', ?, '{"name":"x"}', ?, '2026-12-01T00:00:00Z', ?, 1)`, task, st, apvA); err != nil {
				t.Fatal(err)
			}
		}
		_, err := drop(ctx, s)
		must(t, err)
		if hasTask(t, s, "t1") || !hasTask(t, s, "c1") || hasTask(t, s, "c2") {
			t.Errorf("%s: t1 %v, c1 %v, c2 %v, want c1 only", name, hasTask(t, s, "t1"), hasTask(t, s, "c1"), hasTask(t, s, "c2"))
		}
	}
}

// The approval still names the task that went, while it waits for the user and once it is
// done, and can still be discarded.
func TestApprovalNamesATaskThatWent(t *testing.T) {
	ctx := context.Background()
	for name, drop := range dropsOfT1 {
		t.Run(name, func(t *testing.T) {
			stopped := func(t *testing.T) *Store {
				s := attackStore(t)
				sentThenFailed(t, s, func(q context.Context) error {
					return s.UpdateTaskLocal(q, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
				})
				if _, err := drop(ctx, s); err != nil {
					t.Fatal(err)
				}
				if hasTask(t, s, "t1") || !hasTask(t, s, "t2") {
					t.Fatal("t1 stayed, or t2, with a change not sent, went")
				}
				return s
			}
			named := func(t *testing.T, s *Store) {
				t.Helper()
				src, err := s.GetApproval(ctx, apvA)
				must(t, err)
				if len(src.Record.Ops) != 2 || src.Record.Ops[0].State != outbox.StateSent || src.Record.Ops[0].TaskName != "ログインの不具合" {
					t.Errorf("entries = %+v", src.Record.Ops)
				}
				if src.TaskNames["t1"] != "ログインの不具合" || src.TaskNames["t2"] != "別のタスク" {
					t.Errorf("names = %v", src.TaskNames)
				}
			}
			t.Run("stopped, then sent", func(t *testing.T) {
				s := stopped(t)
				named(t, s)
				approveAll(t, s, apvA) // (the fingerprint reads the sent entry too)
				must(t, s.CompleteApprovedOp(ctx, approvalOpsOf(t, s, apvA)[1].ID))
				done, err := s.SettleApprovals(ctx, testNow)
				must(t, err)
				if len(done) != 1 {
					t.Fatalf("done = %v", done)
				}
				named(t, s)
			})
			t.Run("discarded", func(t *testing.T) {
				s := stopped(t)
				must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
				if n := len(allOps(t, s)); n != 0 || hasTask(t, s, "t1") {
					t.Errorf("%d entries left, t1 back: %v", n, hasTask(t, s, "t1"))
				}
				if d := getTask(t, s, "t2"); d.DueOn != "" {
					t.Errorf("t2 is due %s, want it undone", d.DueOn)
				}
				if st, _, _, err := s.ApprovalState(ctx, apvA); err != nil || st != approval.StateDiscarded {
					t.Errorf("approval = %s %v", st, err)
				}
			})
		})
	}
}

// A reset counts, backs up and records as dropped what was not sent only.
func TestResetLeavesSentEntriesOut(t *testing.T) {
	ctx := context.Background()
	write := func(s *Store) func(context.Context) error {
		return func(q context.Context) error {
			return s.UpdateTaskLocal(q, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
		}
	}
	t.Run("with one not sent", func(t *testing.T) {
		s := attackStore(t)
		sentThenFailed(t, s, write(s))
		unsent := approvalOpsOf(t, s, apvA)[1]
		n, newest, err := s.UnsentState(ctx)
		must(t, err)
		if n != 1 || newest != unsent.ID {
			t.Errorf("UnsentState = %d, %d, want 1, %d", n, newest, unsent.ID)
		}
		if res, err := s.ResetWithBackup(ctx, t.TempDir(), 0, testNow); !errors.Is(err, ErrUnsentChanges) || res.Unsent != 1 {
			t.Fatalf("not confirmed: %+v, %v", res, err)
		}
		res, err := s.ResetWithBackup(ctx, t.TempDir(), newest, testNow)
		must(t, err)
		if res.Unsent != 1 {
			t.Errorf("reset says %d unsent, want 1", res.Unsent)
		}
		data, err := os.ReadFile(res.BackupPath)
		must(t, err)
		var b ResetBackup
		must(t, json.Unmarshal(data, &b))
		if len(b.Outbox) != 1 || b.Outbox[0].ID != unsent.ID {
			t.Errorf("backup = %+v", b.Outbox)
		}
		ds, err := s.PendingDiscards(ctx)
		must(t, err)
		if len(ds) != 1 || ds[0].TaskGID != "t2" {
			t.Errorf("dropped = %+v", ds)
		}
		if left := allOps(t, s); len(left) != 0 {
			t.Errorf("entries left: %+v", left)
		}
	})
	t.Run("with sent ones only", func(t *testing.T) {
		s, lines := auditStore(t)
		must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		sealed(t, s, apvA)
		approveAll(t, s, apvA)
		must(t, s.CompleteApprovedOp(ctx, approvalOpsOf(t, s, apvA)[0].ID))
		before := len(lines())
		dir := t.TempDir()
		// nothing to confirm
		res, err := s.ResetWithBackup(asAgent(ctx, audit.Who{By: "cli", Tool: "reset"}), dir, 0, testNow)
		must(t, err)
		if res.Unsent != 0 || res.BackupPath != "" {
			t.Errorf("reset = %+v", res)
		}
		if ds, err := s.PendingDiscards(ctx); err != nil || len(ds) != 0 {
			t.Errorf("dropped = %+v, %v", ds, err)
		}
		if left := allOps(t, s); len(left) != 0 {
			t.Errorf("entries left: %+v", left)
		}
		for _, l := range lines()[before:] {
			if l["result"] == "discarded" {
				t.Errorf("the audit log says a sent entry was discarded: %v", l)
			}
		}
	})
}

// A logout between an approval's issue made (sent) and its add to the project: the desk task
// is a mark of the issue, not local again (sent again, it would be a second issue).
func TestGitHubLogoutKeepsTheIssueMade(t *testing.T) {
	ctx := context.Background()
	s := openGH(t)
	projectWithStatus(t, s, "", testNow)
	g := deskTaskToSend(t, s)
	sendToGitHub(t, s, g, "amasok/asagao")
	ops, err := s.PendingGitHubOps(ctx)
	must(t, err)
	if _, err := s.db.Exec("UPDATE outbox SET approval_id = ?, approval_seq = 1 WHERE id = ?", apvA, ops[0].ID); err != nil {
		t.Fatal(err)
	}
	must(t, s.GitHubCreateMade(ctx, ops[0].ID, ghmodel.Made{ID: "I_7", Number: 7}, testNow))
	_, err = s.LogoutGitHub(ctx)
	must(t, err)
	if state, dst := sendRow(t, s, g); state != "done" || dst != "gh:I_7" {
		t.Errorf("the send is %s %s, want done gh:I_7", state, dst)
	}
}

// A GitHub logout says, and records as dropped, only what was not sent.
func TestGitHubLogoutLeavesSentEntriesOut(t *testing.T) {
	ctx := context.Background()
	s := openGH(t)
	projectWithStatus(t, s, "O_a", testNow)
	queue(t, s, statusWrite("O_b"))
	if _, err := s.db.Exec("UPDATE outbox SET state = ?, approval_id = ?, approval_seq = 1", outbox.StateSent, apvA); err != nil {
		t.Fatal(err)
	}
	n, err := s.LogoutGitHub(ctx)
	must(t, err)
	ds, err := s.PendingDiscards(ctx)
	must(t, err)
	if n != 0 || len(ds) != 0 {
		t.Errorf("dropped %d: %+v", n, ds)
	}
	if left := allOps(t, s); len(left) != 0 {
		t.Errorf("entries left: %+v", left)
	}
}
