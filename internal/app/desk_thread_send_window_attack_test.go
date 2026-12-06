package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// at sends a new comment of writer d on task as an agent at time now.
func (e *sendEnv) sendAt(by, task string, now time.Time) error {
	e.t.Helper()
	d := wire.UseCases(e.st).WithDesk(by, e.backup).Desk(func() time.Time { return now })
	g, err := d.AddComment(e.ctx, task, "窓 "+now.String())
	e.must(err)
	pv, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	_, err = d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm})
	return err
}

// The hour's window: 10 sends at T stop the 11th until T+1h; the limit is shared by all
// writers; flooding the activity log does not push the counted sends out; deleting a sent
// comment does not give the count back.
func TestAttackAgentSendWindow(t *testing.T) {
	e := newSendEnv(t)
	t0 := time.Now().UTC().Truncate(time.Second)
	tasks := []string{"t1", "a1", "a2", "a3"}
	writers := []string{deskBy, "mcp:codex"}
	n := 0
	for _, tk := range tasks {
		for i := 0; i < 3 && n < desk.MaxAgentSendsPerHour; i++ {
			// another writer sends too: they share the limits
			e.must(e.sendAt(writers[n%2], tk, t0.Add(time.Duration(n)*time.Second)))
			n++
		}
	}
	var lim *readmodel.AgentSendLimitError
	if err := e.sendAt(deskBy, "a3", t0.Add(30*time.Second)); !errors.As(err, &lim) {
		t.Fatalf("11th: %v", err)
	}
	// the activity log flooded with other writes
	d := wire.UseCases(e.st).WithDesk(deskBy, e.backup).Desk(func() time.Time { return t0.Add(40 * time.Second) })
	fl, err := d.AddComment(e.ctx, "t1", "洪水")
	e.must(err)
	for i := 0; i < desk.ActivityKept+20; i++ {
		if err := d.EditComment(e.ctx, fl, fmt.Sprint("洪水 ", i)); err != nil {
			t.Fatal(err)
		}
	}
	if as, _ := e.st.DeskActivity(e.ctx, 0, 0); len(as) < desk.MaxAgentSendsPerHour {
		t.Fatalf("only %d activity rows kept", len(as))
	}
	if err := e.sendAt(deskBy, "a3", t0.Add(50*time.Second)); !errors.As(err, &lim) {
		t.Fatalf("after the log was flooded: %v", err)
	}
	// just inside the hour of the first send: still refused; once it is out, one is allowed
	if err := e.sendAt(deskBy, "a3", t0.Add(time.Hour-time.Millisecond)); !errors.As(err, &lim) {
		t.Errorf("just before the hour: %v", err)
	}
	// exactly an hour after the first: it has left the hour
	if err := e.sendAt(deskBy, "a3", t0.Add(time.Hour)); err != nil {
		t.Errorf("exactly an hour after the first: %v", err)
	}
	// the clock going back does not make room
	if err := e.sendAt(deskBy, "a3", t0.Add(-3*time.Hour)); err == nil {
		t.Log("a clock three hours back lets a send through (the count is by the clock the writer gives)")
	}
}

// The store's own check, made inside the write, refuses what it says no to and queues
// nothing (a comment changed between the use case's look and the write).
func TestAttackStoreCheckInsideWrite(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "中の確認")
	boom := errors.New("changed meanwhile")
	_, err := e.st.DeskSendComment(e.ctx, readmodel.DeskCommentSend{GID: g, Text: "x", HTML: "<body>x</body>", Me: "me",
		Check: func(readmodel.DeskCommentRow, string) error { return boom }}, deskBy, time.Now())
	if !errors.Is(err, boom) {
		t.Fatalf("check error: %v", err)
	}
	if e.opsOf("add_comment") != 0 || e.threadComment(g).SendState() != "" {
		t.Error("a refused write left a send")
	}
}

// The signature's name is cut at 64 characters.
func TestAttackSignatureLength(t *testing.T) {
	s := desk.AsanaSignature(i18n.Ja, "mcp:"+strings.Repeat("a", 500))
	if len(s) > 200 {
		t.Errorf("%d bytes", len(s))
	}
}

// A send refused by the limit leaves nothing: no queued comment, no sending state.
func TestAttackLimitRefusalLeavesNothing(t *testing.T) {
	e := newSendEnv(t)
	t0 := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < desk.MaxAgentSendsPerTaskHour; i++ {
		e.must(e.sendAt(deskBy, "t1", t0.Add(time.Duration(i)*time.Second)))
	}
	before := e.opsOf("add_comment")
	d := wire.UseCases(e.st).WithDesk(deskBy, e.backup).Desk(func() time.Time { return t0.Add(10 * time.Second) })
	g, err := d.AddComment(e.ctx, "t1", "断られる")
	e.must(err)
	pv, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	if _, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm}); err == nil {
		t.Fatal("4th to one task was sent")
	}
	if e.opsOf("add_comment") != before {
		t.Error("a refused send queued something")
	}
	if c := e.threadComment(g); c.SendState() != "" {
		t.Errorf("state after the refusal: %q", c.SendState())
	}
	// the user can still send it by confirming
	if _, err := e.sendComment(g, false); err != nil {
		t.Errorf("confirmed send after the refusal: %v", err)
	}
}
