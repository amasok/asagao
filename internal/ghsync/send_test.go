package ghsync

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// newSendEnv is newPushEnv with GitHub's clock behind this computer's by skew.
func newSendEnv(t *testing.T, skew time.Duration) *pushEnv {
	t.Helper()
	e := newPushEnv(t, 1)
	e.f.sends().clock = func() time.Time { return e.now.Add(-skew) }
	return e
}

// deskTask makes a desk task (with a subtask) to send.
func (e *pushEnv) deskTask(t *testing.T, name, notes string) string {
	t.Helper()
	ctx := context.Background()
	g, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: name, NotesMD: notes, DueOn: "2026-12-24"}, desk.ByTUI, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "sub"}, desk.ByTUI, e.now); err != nil {
		t.Fatal(err)
	}
	return g
}

// sendTask queues the send of desk task g to PVT_1 (an issue of repo when set), Status Done.
func (e *pushEnv) sendTask(t *testing.T, g, repo string) readmodel.DeskSendResult {
	t.Helper()
	res, err := e.st.QueueGitHubSend(context.Background(), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Repo: repo,
		Viewer: "U_me", By: desk.ByTUI,
		Fields: []readmodel.GitHubFieldWrite{{Field: "F_status", FieldName: "Status", Type: outbox.FieldSingleSelect, Value: "o_done", Display: "Done"}},
		Build: func(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, marker string) (string, string, error) {
			var list []outbox.GitHubChecklistItem
			for _, s := range subs {
				list = append(list, outbox.GitHubChecklistItem{Name: s.Name, Depth: s.Depth})
			}
			body, err := outbox.GitHubBody(root.NotesMD, list, "", marker)
			return root.Name, body, err
		}}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (e *pushEnv) creates() []string {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	var out []string
	for _, q := range e.f.queries {
		if q == "draft" || q == "issue" {
			out = append(out, q)
		}
	}
	return out
}

func (e *pushEnv) deskRow(t *testing.T, g string) readmodel.DeskTaskRow {
	t.Helper()
	rows, err := e.st.DeskSendRows(context.Background(), g, false)
	if err != nil {
		t.Fatal(err)
	}
	return rows.Tasks[0]
}

// A draft is made, re-pointed, and its Status set once made; the desk task is a mark of it.
func TestSendDraft(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "#123 を直す手順", "手順のメモ")
	res := e.sendTask(t, g, "")
	if !gid.IsGitHubNew(res.TaskGID) || res.Already {
		t.Fatalf("queued %+v", res)
	}
	got := e.push(t)
	if got.Sent != 2 || got.Remaining != 0 || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v, ops %v", got, e.ops(t))
	}
	s := e.f.sends()
	if len(s.drafts["PVT_1"]) != 1 || !strings.Contains(s.drafts["PVT_1"][0].body, "- [ ] sub") {
		t.Fatalf("drafts %+v", s.drafts)
	}
	id := s.drafts["PVT_1"][0].id
	if e.fakeStatus("PVT_1", id) != "o_done" {
		t.Errorf("status %q", e.fakeStatus("PVT_1", id))
	}
	if row := e.deskRow(t, g); row.SentTo != "gh:"+id {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
	if real, _ := e.st.RealGitHubID(context.Background(), res.TaskGID); real != "gh:"+id {
		t.Errorf("placeholder is %q", real)
	}
	// Sent again: the first send, nothing made.
	again := e.sendTask(t, g, "")
	if !again.Already || again.TaskGID != "gh:"+id {
		t.Errorf("again %+v", again)
	}
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
}

// A draft made without an answer is found by its marker: made once.
func TestSendDraftLostAnswerIsFound(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.sends().lose["draft"] = 1
	if _, err := e.p.Push(context.Background()); err == nil {
		t.Fatal("a lost answer is the send's error")
	}
	if ops := e.ops(t); len(ops) == 0 || !ops[0].Verify {
		t.Fatalf("ops %+v", ops)
	}
	e.now = e.now.Add(30 * time.Second)
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
	if row := e.deskRow(t, g); !strings.HasPrefix(row.SentTo, "gh:PVTI_D") {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
}

// A create lost before it was made is looked for, and made again only a minute after it
// was sent.
func TestSendDraftNotMadeIsSentAgainAfterAMinute(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.sends().fail["draft"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(30 * time.Second)
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Fatalf("at 30s: creates %v", c)
	}
	e.now = e.now.Add(60 * time.Second)
	e.push(t)
	if c := e.creates(); len(c) != 2 || len(e.f.sends().drafts["PVT_1"]) != 1 {
		t.Errorf("at 90s: creates %v, drafts %v", c, e.f.sends().drafts)
	}
	if row := e.deskRow(t, g); !strings.HasPrefix(row.SentTo, "gh:PVTI_D") {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
}

// An issue made, whose add to the project fails without an answer, is added at the next
// send: one issue.
func TestSendIssueAddFails(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "amasok/asagao")
	e.f.sends().fail["add"] = []error{lostErr}
	e.p.Push(context.Background())
	ops := e.ops(t)
	if len(ops) == 0 || ops[0].Kind != outbox.KindGitHubAddToProject {
		t.Fatalf("ops %+v", ops)
	}
	e.now = e.now.Add(10 * time.Second)
	before := len(e.f.queries)
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
	if q := e.f.queries[before:]; !slices.Contains(q, "add") || slices.Contains(q, "find issues") {
		t.Errorf("requests %v", q)
	}
	if row := e.deskRow(t, g); row.SentTo != "gh:PVTI_I_1" {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
}

// An issue made without an answer is found though this computer's clock is 5 minutes ahead
// of GitHub's: the look goes back by GitHub's time, past a page of the viewer's newer
// issues (by this computer's, it would stop at the first page and make it again).
func TestSendIssueFoundWithClockAhead(t *testing.T) {
	e := newSendEnv(t, 5*time.Minute)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "amasok/asagao")
	s := e.f.sends()
	s.lose["issue"] = 1
	e.p.Push(context.Background())
	made := s.issues["amasok/asagao"][0].at
	for i := range 60 {
		s.issues["amasok/asagao"] = append(s.issues["amasok/asagao"], fakeMade{id: "I_new" + strconv.Itoa(i), body: "other",
			creator: "U_me", number: 200 + i, at: made.Add(10 * time.Second)})
	}
	e.now = e.now.Add(2 * time.Minute)
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
	if row := e.deskRow(t, g); row.SentTo != "gh:PVTI_I_1" {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
}

// A look that cannot go to the end in one send (the reads spent) does not make it again.
func TestSendNotLookedForToTheEndWaits(t *testing.T) {
	e := newSendEnv(t, 0)
	s := e.f.sends()
	for i := range 1500 {
		s.drafts["PVT_1"] = append(s.drafts["PVT_1"], fakeMade{id: "PVTI_x" + time.Duration(i).String(), body: "x", creator: "U_me", at: t0})
	}
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	s.fail["draft"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(5 * time.Minute)
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
	e.now = e.now.Add(time.Minute)
	e.push(t) // goes on from where it stopped, to the end: made again
	if c := e.creates(); len(c) != 2 {
		t.Errorf("creates %v", c)
	}
}

// A create sent before and tried again by the user (R) is looked for first.
func TestSendRetryLooksFirst(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.sends().lose["draft"] = 1
	e.p.Push(context.Background())
	ops := e.ops(t)
	if err := e.st.MarkGitHubOpFailed(context.Background(), ops[0].ID, "x"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.RetryOp(context.Background(), ops[0].ID); err != nil {
		t.Fatal(err)
	}
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
}

// A create discarded after it was sent without an answer leaves the desk task maybe on
// GitHub: sent again to the same project, it is looked for and found, not made twice.
func TestSendDiscardedMaybeFoundWhenSentAgain(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.sends().lose["draft"] = 1
	e.p.Push(context.Background())
	ops := e.ops(t)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			if err := e.st.DiscardOp(context.Background(), op.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ops := e.ops(t); len(ops) != 0 {
		t.Fatalf("ops left %+v", ops)
	}
	if row := e.deskRow(t, g); row.SentTo != "" {
		t.Fatalf("desk task %+v", row)
	}
	// Elsewhere: refused.
	if _, err := e.st.QueueGitHubSend(context.Background(), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Repo: "amasok/asagao",
		By: desk.ByTUI, Build: func(readmodel.DeskTaskRow, []readmodel.DeskSubtask, string) (string, string, error) {
			return "a", "b", nil
		}},
		e.now); err == nil {
		t.Error("a task maybe on GitHub sent elsewhere")
	}
	e.sendTask(t, g, "")
	e.push(t)
	if c := e.creates(); len(c) != 1 {
		t.Errorf("creates %v", c)
	}
	if row := e.deskRow(t, g); !strings.HasPrefix(row.SentTo, "gh:PVTI_D") {
		t.Errorf("desk task sent to %q", row.SentTo)
	}
}

// A marker written in the notes is not the send's.
func TestSendFakeMarkerInNotes(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "<!-- asagao:send:abcdefghijklmnopqrstuv -->")
	e.sendTask(t, g, "")
	e.push(t)
	body := e.f.sends().drafts["PVT_1"][0].body
	if strings.Count(body, "asagao:send:") != 1 || strings.Contains(body, "send:abcdefghijklmnopqrstuv") {
		t.Errorf("body %q", body)
	}
}
