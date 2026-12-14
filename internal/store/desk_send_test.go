package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending local-only tasks: the store's part (Issue #99, design.md 5 章).

func plainText(md string) (string, string) { return "<body>" + md + "</body>", md }

func plainComment(md, _ string) (string, string, error) { h, p := plainText(md); return h, p, nil }

func sendInput(task string) readmodel.DeskSend {
	return readmodel.DeskSend{TaskGID: task, Target: readmodel.DeskSendTarget{Project: "p1", Section: "s1"},
		IncludeSubtasks: true, TaskNotes: plainText, Comment: plainComment}
}

// A desk task an older process sent: its create went (sync_state has the mapping) without
// the desk's hook. SettleDeskSends re-points it; a send without any trace comes back,
// maybe in Asana.
func TestSettleDeskSendsAfterAnOldProcess(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "古いプロセス", NotesMD: "メモ"}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "跡が無い"}, desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(b), desk.ByTUI, testNow)
	must(t, err)
	local := res.TaskGID
	// The old process: the create sent and swapped without the desk's hook.
	_, err = s.db.ExecContext(ctx, "DELETE FROM outbox")
	must(t, err)
	must(t, recordResultDB(ctx, s, resultPrefixTask, local, "12345"))
	// The mapping is kept while the desk points at the local gid.
	if _, err := s.PruneResults(ctx, testNow.Add(2*ResultGrace)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PruneResults(ctx, testNow.Add(4*ResultGrace)); err != nil {
		t.Fatal(err)
	}
	if real, _ := s.RealGID(ctx, local); real != "12345" {
		t.Fatalf("the mapping was pruned: %q", real)
	}
	n, err := s.SettleDeskSends(ctx, testNow.Add(time.Hour))
	must(t, err)
	if n != 2 {
		t.Fatalf("settled %d", n)
	}
	ra, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if ra.SentTo != "12345" || ra.NotesMD != "" {
		t.Fatalf("re-pointed %+v", ra)
	}
	rb, err := s.DeskTaskRecord(ctx, b)
	must(t, err)
	if rb.SentTo != "" || rb.MaybeInAsanaSince != rb.SentAt || rb.ReturnedAt == "" {
		t.Fatalf("lost %+v", rb)
	}
	// nothing left to do: no write
	rev, _ := s.DeskRev(ctx)
	if n, err := s.SettleDeskSends(ctx, testNow.Add(2*time.Hour)); err != nil || n != 0 {
		t.Fatalf("again: %d %v", n, err)
	}
	if again, _ := s.DeskRev(ctx); again != rev {
		t.Fatal("wrote with nothing to change")
	}
}

func recordResultDB(ctx context.Context, s *Store, prefix, local, real string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := recordResult(ctx, tx, prefix, local, real); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// A send is one transaction: when a part of it fails, nothing is queued and the desk is
// as it was.
func TestDeskSendAllOrNothing(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "子", StartOn: "2026-12-01", DueOn: "2026-12-02"}, desk.ByTUI, testNow)
	must(t, err)
	// start dates are refused in the workspace (a 402): the subtask cannot be created
	must(t, s.SetSyncState(ctx, planKey("start_on", "w1"), testNow.Format(time.RFC3339)))
	before := takeDeskSnapshot(t, s)
	if _, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow); err == nil {
		t.Fatal("sent")
	}
	checkDeskKept(t, s, before, "a failed send")
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued %+v", ops)
	}
	// a destination that is local-only is refused, and so is none
	for _, tg := range []readmodel.DeskSendTarget{{}, {Project: "desk:0123456789abcdef"}, {Project: "p1", Parent: "t1"}} {
		in := sendInput(a)
		in.Target = tg
		if _, err := s.DeskSendTask(ctx, in, desk.ByTUI, testNow); err == nil {
			t.Errorf("sent to %+v", tg)
		}
	}
}

// Sent and created: the mark keeps no description, its comments not sent go to its memo
// task, and the replaced gid points at the Asana task.
func TestDeskTaskSentByTheCreate(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "上げる", NotesMD: "# 見出し"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "残す", desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
	must(t, err)
	if len(res.KeptLocal) != 1 || !gid.IsLocal(res.TaskGID) {
		t.Fatalf("%+v", res)
	}
	ops, _ := s.ListOps(ctx)
	if len(ops) != 1 || ops[0].Payload["html_notes"] != "<body># 見出し</body>" {
		t.Fatalf("queued %+v", ops)
	}
	must(t, s.CompleteCreate(ctx, ops[0].ID, res.TaskGID, "777", nil))
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.SentTo != "777" || r.NotesMD != "" {
		t.Fatalf("mark %+v", r)
	}
	ts, err := s.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: p})
	must(t, err)
	if len(ts) != 1 || ts[0].Name != desk.MemoName(i18n.Ja, "上げる") {
		t.Fatalf("project shows %+v", ts)
	}
	d, err := s.DeskTask(ctx, ts[0].GID)
	must(t, err)
	if len(d.Stories) != 1 || d.Stories[0].Text != "残す" || !strings.Contains(d.Notes, "777") {
		t.Fatalf("memo %+v", d)
	}
	acts, _ := s.DeskActivity(ctx, 0, 0)
	if len(acts) == 0 || acts[0].Action != string(desk.ActionSent) || acts[0].By != desk.BySystem {
		t.Fatalf("activity %+v", acts)
	}
	// a write to it now names where it went
	if _, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("x")}, desk.ByTUI, testNow, nil); err == nil ||
		!strings.Contains(err.Error(), "777") {
		t.Fatalf("write to the mark: %v", err)
	}
}
