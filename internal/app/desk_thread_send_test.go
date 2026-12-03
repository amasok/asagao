package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #151 段 4 (design 7 章): a thread comment sent to its Asana task as an Asana comment.

// sendComment sends thread comment g as its dry run allows (auto: by the agent by itself).
func (e *sendEnv) sendComment(g string, auto bool) (app.CommentSendOutput, error) {
	e.t.Helper()
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: auto, DryRun: true})
	if err != nil {
		return pv, err
	}
	return e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: auto, Confirm: pv.Preview.Confirm})
}

func (e *sendEnv) thread(task, text string) string {
	e.t.Helper()
	g, err := e.desk().AddComment(e.ctx, task, text)
	e.must(err)
	return g
}

func (e *sendEnv) threadComment(g string) readmodel.DeskCommentRow {
	e.t.Helper()
	c, _, err := e.desk().ThreadComment(e.ctx, g)
	e.must(err)
	return c
}

// Sent once (twice is the first send), signed, kept in the thread as sent; it may be
// deleted then (the Asana comment stays), not changed.
func TestThreadCommentSentOnce(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "原因が分かりました")
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	if p := pv.Preview; p.TaskGID != "t1" || p.TaskName != "ソファを買う" || p.Signature != "— asagao から mcp:claude-code が送信" ||
		p.Head != "原因が分かりました" || p.Lines != 1 || p.Confirm == "" || len(p.Projects) != 1 {
		t.Fatalf("preview %+v", p)
	}
	out, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm})
	e.must(err)
	if out.Sent.State != readmodel.CommentSending || !gid.IsLocal(out.Sent.StoryGID) {
		t.Fatalf("sent %+v", out.Sent)
	}
	again, err := e.sendComment(g, true)
	e.must(err)
	if !again.Sent.Already || e.opsOf("add_comment") != 1 {
		t.Fatalf("twice: %+v, %d add_comment", again.Sent, e.opsOf("add_comment"))
	}
	e.push(true)
	c := e.threadComment(g)
	if c.SendState() != readmodel.CommentSent || c.SentBy != deskBy || gid.IsLocal(c.SentTo) || c.SentAt == "" {
		t.Fatalf("after the push: %+v", c)
	}
	if s := e.fake.stories["t1"]; len(s) != 1 || !strings.Contains(fmt.Sprint(s[0]["html_text"]), "— asagao から mcp:claude-code が送信</body>") {
		t.Errorf("Asana got %+v", s)
	}
	if err := e.desk().EditComment(e.ctx, g, "直す"); !errors.Is(err, readmodel.ErrDeskSent) {
		t.Errorf("edit of a sent comment: %v", err)
	}
	if _, err := e.desk().DeleteComment(e.ctx, g); err != nil {
		t.Errorf("delete of a sent comment: %v", err)
	}
	if len(e.activity(desk.ActionSendCommentAuto)) != 1 {
		t.Errorf("activity %+v", e.activity(desk.ActionSendCommentAuto))
	}
}

// Asana refuses it (400): it comes back, and may be sent again.
func TestThreadCommentRefusedReturns(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "送ってみる")
	e.fake.refuseComments = true
	_, err := e.sendComment(g, false)
	e.must(err)
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Fatalf("refused: %+v", c)
	}
	e.fake.refuseComments = false
	_, err = e.sendComment(g, false)
	e.must(err)
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentSent {
		t.Fatalf("sent again: %+v", c)
	}
}

// maybeComment sends a thread comment that Asana answers 502 and then discards it: maybe.
// made: Asana did make it (as story 777).
func (e *sendEnv) maybeComment(made bool) string {
	e.t.Helper()
	g := e.thread("t1", "届いたかな")
	e.fake.commentStatus = 502
	_, err := e.sendComment(g, false)
	e.must(err)
	e.push(true)
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	e.fake.stories = map[string][]map[string]any{}
	for _, op := range ops {
		if p, _ := outbox.BestEffortPayload[outbox.AddComment](op); made {
			e.fake.stories["t1"] = append(e.fake.stories["t1"], map[string]any{"gid": "777", "type": "comment", "text": p.Text,
				"html_text": p.HTMLText, "created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"}})
		}
		e.must(e.st.DiscardOp(e.ctx, op.ID))
	}
	e.fake.commentStatus = 0
	return g
}

// Made in Asana, answered 502, the push's own check not finding it yet, then discarded:
// maybe, not sent again; the next sync finds it.
func TestThreadCommentMaybeFound(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("discarded after it was sent: %+v", c)
	}
	if _, err := e.sendComment(g, false); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Fatalf("a maybe sent again: %v", err)
	}
	if err := e.desk().EditComment(e.ctx, g, "直す"); err == nil {
		t.Error("a maybe edited")
	}
	e.push(true) // settles: the comment Asana has is it
	c := e.threadComment(g)
	if c.SendState() != readmodel.CommentSent || c.SentTo != "777" {
		t.Fatalf("settled: %+v", c)
	}
}

// Not in Asana: it stays maybe until a while after it came back, then it is returned.
func TestThreadCommentMaybeNotFound(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(false)
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("right after it came back: %+v", c)
	}
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Fatalf("a while after it came back: %+v", c)
	}
}

// Not looked for as another user, nor settled when the stories cannot be read (403): it
// stays maybe, and is found when they can.
func TestThreadCommentMaybeUnsure(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	e.fake.otherMe = "u2" // logged in as another user, the cache synced as them
	e.must(e.st.SetMeGID(e.ctx, "u2"))
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("as another user: %+v", c)
	}
	e.fake.otherMe = ""
	e.must(e.st.SetMeGID(e.ctx, "me"))
	e.fake.storiesStatus = 403
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("stories refused: %+v", c)
	}
	e.fake.storiesStatus = 0
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentSent || c.SentTo != "777" {
		t.Fatalf("found: %+v", c)
	}
}

// One Asana comment settles one maybe: two of the same text, one found.
func TestThreadCommentMaybeTakenOnce(t *testing.T) {
	e := newSendEnv(t)
	g1 := e.maybeComment(true)
	g2 := e.maybeComment(true) // (its story is also 777: the fake keeps only the last)
	e.push(true)
	c1, c2 := e.threadComment(g1), e.threadComment(g2)
	if (c1.SendState() == readmodel.CommentSent) == (c2.SendState() == readmodel.CommentSent) {
		t.Fatalf("one story settled %v and %v", c1.SendState(), c2.SendState())
	}
}

// The agent's own comments only, at most 10 an hour (3 to one task); a confirmed send is
// not counted; [local] agent_send = false refuses; a dry run's confirm is for its text.
func TestThreadCommentAgentGuards(t *testing.T) {
	e := newSendEnv(t)
	tui := wire.UseCases(e.st).WithDesk(desk.ByTUI, e.backup).Desk(e.clock)
	theirs, err := tui.AddComment(e.ctx, "t1", "利用者の発言")
	e.must(err)
	if _, err := e.sendComment(theirs, true); !errors.Is(err, app.ErrNotOwnComment) {
		t.Errorf("another writer's comment: %v", err)
	}

	g := e.thread("t1", "案")
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	e.must(e.desk().EditComment(e.ctx, g, "案 (直した)"))
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("changed after the dry run: %v", err)
	}
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("no confirm: %v", err)
	}

	off := e.desk()
	off.AgentSend = func() (bool, error) { return false, nil }
	if _, err := off.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true}); !errors.Is(err, app.ErrAgentSendOff) {
		t.Errorf("agent_send = false: %v", err)
	}

	sent := 0
	send := func(task string) error {
		_, err := e.sendComment(e.thread(task, "報告 "+task), true)
		if err == nil {
			sent++
		}
		return err
	}
	for i := 0; i < 3; i++ {
		e.must(send("t1"))
	}
	var lim *readmodel.AgentSendLimitError
	if err := send("t1"); !errors.As(err, &lim) || !lim.PerTask {
		t.Fatalf("4th to one task: %v", err)
	}
	for _, task := range []string{"a1", "a2", "a3"} {
		for i := 0; i < 3 && sent < desk.MaxAgentSendsPerHour; i++ {
			e.must(send(task))
		}
	}
	if err := send("a3"); !errors.As(err, &lim) || lim.PerTask || !strings.Contains(err.Error(), "1 時間に 10 回") {
		t.Fatalf("11th: %v", err)
	}
	// the user's confirmed send is not counted
	if _, err := e.sendComment(e.thread("a3", "確かめて送る"), false); err != nil {
		t.Errorf("a confirmed send past the limit: %v", err)
	}
}

// Deleting all that is placed on the task keeps a comment that may be in Asana (the next
// sync looks for it), as deleting it alone does.
func TestThreadCommentMaybeKeptByDeleteAnchored(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	if _, err := e.desk().DeleteAnchored(e.ctx, "t1"); !errors.Is(err, readmodel.ErrDeskSending) {
		t.Fatalf("deleting what is placed on t1: %v", err)
	}
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("the comment: %+v", c)
	}
}

// The signature is plain text whatever the client's name: no link, no emphasis.
func TestThreadCommentSignaturePlain(t *testing.T) {
	e := newSendEnv(t)
	evil := wire.UseCases(e.st).WithDesk("mcp:_www.evil.com_", e.backup).Desk(e.clock)
	g, err := evil.AddComment(e.ctx, "t1", "報告 *です*")
	e.must(err)
	pv, err := evil.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	_, err = evil.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm})
	e.must(err)
	e.push(true)
	s := e.fake.stories["t1"]
	if len(s) != 1 {
		t.Fatalf("Asana got %v", s)
	}
	h := fmt.Sprint(s[0]["html_text"])
	if strings.Contains(h, "<a") || strings.Count(h, "<em>") != 1 || strings.Contains(h, "evil.com") ||
		!strings.HasSuffix(h, "— asagao から mcp:_wwwevilcom_ が送信</body>") {
		t.Errorf("html_text %q", h)
	}
}

// A thread comment only (a local-only task's goes with its task), of a task in the cache.
func TestThreadCommentSendRefusals(t *testing.T) {
	e := newSendEnv(t)
	task, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "手元のタスク"})
	e.must(err)
	c, err := e.desk().AddComment(e.ctx, task, "手元のタスクのコメント")
	e.must(err)
	if _, err := e.sendComment(c, false); !errors.Is(err, store.ErrNotThreadComment) {
		t.Errorf("a local-only task's comment: %v", err)
	}
}
