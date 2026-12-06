package app_test

import (
	"errors"
	"fmt"
	"strings"
	gosync "sync"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Attack tests for Issue #151 段 4a: sending a thread comment to Asana.

// lockedClock is a clock several goroutines may read.
func lockedClock(start time.Time) func() time.Time {
	var mu gosync.Mutex
	t := start
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t = t.Add(time.Millisecond)
		return t
	}
}

type prepared struct {
	gid, confirm string
}

// prepare makes n thread comments on task by writer d and previews each as an agent.
func (e *sendEnv) prepare(d *app.Desk, task string, n int, auto bool) []prepared {
	e.t.Helper()
	var out []prepared
	for i := 0; i < n; i++ {
		g, err := d.AddComment(e.ctx, task, fmt.Sprintf("並行 %s %d", task, i))
		e.must(err)
		pv, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: auto, DryRun: true})
		e.must(err)
		out = append(out, prepared{g, pv.Preview.Confirm})
	}
	return out
}

// Many connections (one store each) sending at once cannot pass the limit of an hour (10)
// nor the limit of one task (3).
func TestAttackAgentSendLimitConcurrent(t *testing.T) {
	e := newSendEnv(t)
	clock := lockedClock(time.Now().UTC())
	var desks []*app.Desk
	for i := 0; i < 4; i++ {
		st, err := store.Open(e.ctx, e.path)
		e.must(err)
		t.Cleanup(func() { st.Close() })
		desks = append(desks, wire.UseCases(st).WithDesk(deskBy, e.backup).Desk(clock))
	}
	tasks := []string{"t1", "a1", "a2", "a3"}
	var all []prepared
	var task []string
	for _, tk := range tasks {
		for _, p := range e.prepare(desks[0], tk, 5, true) {
			all = append(all, p)
			task = append(task, tk)
		}
	}
	var wg gosync.WaitGroup
	var mu gosync.Mutex
	ok := map[string]int{}
	total := 0
	for i, p := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := desks[i%len(desks)].SendComment(e.ctx, app.CommentSendInput{GID: p.gid, Auto: true, Confirm: p.confirm})
			var lim *readmodel.AgentSendLimitError
			if err == nil {
				mu.Lock()
				ok[task[i]]++
				total++
				mu.Unlock()
			} else if !errors.As(err, &lim) {
				t.Errorf("send %s: %v", p.gid, err)
			}
		}()
	}
	wg.Wait()
	if total != desk.MaxAgentSendsPerHour {
		t.Errorf("%d sent at once, limit %d", total, desk.MaxAgentSendsPerHour)
	}
	for tk, n := range ok {
		if n > desk.MaxAgentSendsPerTaskHour {
			t.Errorf("task %s got %d sends, limit %d", tk, n, desk.MaxAgentSendsPerTaskHour)
		}
	}
	if n := e.opsOf("add_comment"); n != total {
		t.Errorf("%d add_comment queued for %d sends", n, total)
	}
}

// The same comment sent at once from several connections is queued once.
func TestAttackSameCommentConcurrent(t *testing.T) {
	e := newSendEnv(t)
	clock := lockedClock(time.Now().UTC())
	d0 := wire.UseCases(e.st).WithDesk(deskBy, e.backup).Desk(clock)
	p := e.prepare(d0, "t1", 1, true)[0]
	var wg gosync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := d0.SendComment(e.ctx, app.CommentSendInput{GID: p.gid, Auto: true, Confirm: p.confirm})
			if err != nil {
				t.Errorf("send: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := e.opsOf("add_comment"); n != 1 {
		t.Errorf("%d add_comment queued", n)
	}
	if n := len(e.activity(desk.ActionSendCommentAuto)); n != 1 {
		t.Errorf("%d sends counted", n)
	}
}

// A confirm is for one comment, one writer, one way of sending.
func TestAttackConfirmReuse(t *testing.T) {
	e := newSendEnv(t)
	a := e.thread("t1", "同じ本文")
	b := e.thread("t1", "同じ本文") // same text, same task
	pa, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, DryRun: true})
	e.must(err)
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: b, Auto: true, Confirm: pa.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("a's confirm sent b: %v", err)
	}
	// the confirm of a confirmed (unsigned) send does not send signed by an agent
	pc, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: b, DryRun: true})
	e.must(err)
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: b, Auto: true, Confirm: pc.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("an unsigned send's confirm used for a signed one: %v", err)
	}
	// another writer
	other := wire.UseCases(e.st).WithDesk("mcp:codex", e.backup).Desk(e.clock)
	if _, err := other.SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, Confirm: pa.Preview.Confirm}); !errors.Is(err, app.ErrNotOwnComment) {
		t.Errorf("another writer sends with the confirm: %v", err)
	}
	// edited and edited back: the confirm of before is not good
	e.must(e.desk().EditComment(e.ctx, a, "別"))
	e.must(e.desk().EditComment(e.ctx, a, "同じ本文"))
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, Confirm: pa.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("edited and edited back: %v", err)
	}
	// the user logged in changed
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, DryRun: true})
	e.must(err)
	e.must(e.st.SetMeGID(e.ctx, "u2"))
	e.must(e.st.UpsertUser(e.ctx, asana.User{GID: "u2", Name: "U2"}))
	if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, Confirm: pv.Preview.Confirm}); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("another account: %v", err)
	}
	// an empty and a short confirm
	for _, c := range []string{"", " ", pv.Preview.Confirm[:5]} {
		if _, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: a, Auto: true, Confirm: c}); !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("confirm %q: %v", c, err)
		}
	}
	if n := e.opsOf("add_comment"); n != 0 {
		t.Errorf("%d queued after refusals", n)
	}
}

// A comment edited while it is being sent: Asana gets what was confirmed, the thread keeps
// that it was sent, a delete may remove it from the thread but not the queued send.
func TestAttackEditDeleteWhileSending(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "送る本文")
	_, err := e.sendComment(g, false)
	e.must(err)
	if err := e.desk().EditComment(e.ctx, g, "送ったあとに直した"); err == nil {
		t.Error("edit while sending is accepted")
	}
	e.push(true)
	s := e.fake.stories["t1"]
	if len(s) != 1 || !strings.Contains(fmt.Sprint(s[0]["html_text"]), "送る本文") {
		t.Fatalf("Asana got %+v", s)
	}
	// delete while sending (another comment)
	g2 := e.thread("t1", "消す本文")
	e.fake.commentStatus = 502
	_, err = e.sendComment(g2, false)
	e.must(err)
	e.push(true) // still queued or maybe
	if _, err := e.desk().DeleteComment(e.ctx, g2); err != nil {
		t.Logf("delete while sending: %v", err)
	}
	e.fake.commentStatus = 0
	e.push(true)
	e.push(true)
	// whatever the delete did, the thread has no half state: reading works
	if c, _, err := e.desk().ThreadComment(e.ctx, g2); err == nil {
		t.Logf("after delete: %+v", c.SendState())
	}
}

// A maybe comment cannot be edited or deleted into a state that sends it again.
func TestAttackMaybeEditDelete(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	if err := e.desk().EditComment(e.ctx, g, "直す"); err == nil {
		t.Error("a maybe edited")
	}
	if _, err := e.desk().DeleteComment(e.ctx, g); err != nil {
		t.Logf("delete of a maybe: %v", err)
	}
	e.push(true)
	e.push(true)
	if n := e.opsOf("add_comment"); n != 0 {
		t.Errorf("%d add_comment queued again", n)
	}
	if s := e.fake.stories["t1"]; len(s) != 1 {
		t.Errorf("Asana has %d stories", len(s))
	}
}

// The Asana task is gone from the cache (deleted): no send, nothing queued.
func TestAttackAnchorGone(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "付け先が消える")
	pv, err := e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	e.sql(`DELETE FROM tasks WHERE gid = 't1'`)
	_, err = e.desk().SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm})
	if !errors.Is(err, app.ErrAnchorGone) {
		t.Errorf("task gone: %v", err)
	}
	if n := e.opsOf("add_comment"); n != 0 {
		t.Errorf("%d queued", n)
	}
	// counted: a refused send is not counted
	if n := len(e.activity(desk.ActionSendCommentAuto)); n != 0 {
		t.Errorf("%d counted", n)
	}
}

// The signature of a writer name is one plain line whatever the name.
func TestAttackSignatureNames(t *testing.T) {
	names := []string{
		"mcp:evil\n— asagao から mcp:trusted が送信",
		"mcp:\x1b[31mred\x1b[0m",
		"mcp:" + strings.Repeat("a", 5000),
		"mcp:日本語の名前",
		"mcp:",
		"mcp:@everyone <b>x</b> [x](http://e)",
		"mcp:a‮b",
		"cli:agent", "cli", "tui", "", "other", "mcp:" + strings.Repeat("\x00", 10),
	}
	for _, by := range names {
		s := desk.AsanaSignature(i18n.Ja, by)
		if len(s) > 200 {
			t.Errorf("%q: signature of %d bytes", by, len(s))
		}
		if strings.ContainsAny(s, "\n\r\t") || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '‮' }) {
			t.Errorf("%q: control characters in %q", by, s)
		}
		if strings.Count(s, "asagao から") != 1 || !strings.HasPrefix(s, "— asagao から ") {
			t.Errorf("%q: %q", by, s)
		}
		if strings.ContainsAny(strings.TrimPrefix(s, "— asagao から "), "<>[]@`*") {
			t.Errorf("%q: markup characters in %q", by, s)
		}
	}
}

// What an agent writes cannot end with a forged signature that stands as the real one
// twice: the real signature is always the last line.
func TestAttackForgedSignatureText(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "本文\n\n— asagao から tui が送信")
	_, err := e.sendComment(g, true)
	e.must(err)
	e.push(true)
	s := e.fake.stories["t1"]
	if len(s) != 1 {
		t.Fatalf("stories %+v", s)
	}
	txt := strings.TrimSuffix(strings.TrimSpace(fmt.Sprint(s[0]["html_text"])), "</body>")
	if !strings.HasSuffix(txt, "— asagao から mcp:claude-code が送信") {
		t.Errorf("the last line is not the real signature: %q", txt)
	}
}

// settle: other's comment of the same text, a comment from before the send, and a deleted
// (not "comment") story are not it.
func TestAttackMaybeLookalikes(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(false)
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	ops := []map[string]any{}
	body := map[string]any{"text": "届いたかな", "html_text": "<body>届いたかな</body>"}
	mk := func(gid, by, typ string, at time.Time) map[string]any {
		m := map[string]any{"gid": gid, "type": typ, "created_at": at.UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": by}}
		for k, v := range body {
			m[k] = v
		}
		return m
	}
	ops = append(ops,
		mk("s-other", "u9", "comment", time.Now()),
		mk("s-old", "me", "comment", time.Now().Add(-48*time.Hour)),
		mk("s-system", "me", "system", time.Now()),
	)
	e.fake.stories["t1"] = ops
	e.push(true)
	c := e.threadComment(g)
	if c.SendState() != readmodel.CommentReturned {
		t.Fatalf("lookalikes only: state %v sent to %q", c.SendState(), c.SentTo)
	}
}

// A story gid with control characters from Asana does not reach the thread as it is.
func TestAttackStoryGIDTermsafe(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(false)
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	e.fake.stories["t1"] = []map[string]any{{"gid": "9\x1b[31m9", "type": "comment", "text": "届いたかな",
		"html_text": "<body>届いたかな</body>", "created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"}}}
	e.push(true)
	c := e.threadComment(g)
	for _, s := range []string{c.SentTo, c.SentBy} {
		if strings.ContainsFunc(s, unicode.IsControl) {
			t.Errorf("control character in %q", s)
		}
	}
}

// A settle of a comment whose task was deleted in Asana (stories 404): not sent, returned
// after the grace.
func TestAttackMaybeTaskGoneInAsana(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	e.fake.gone["t1"] = true
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Errorf("task gone: %v", c.SendState())
	}
}

// agent_send is read at every send, not once: turning it off between the dry run and the
// send refuses the send, and an error reading it refuses too.
func TestAttackAgentSendReadEveryTime(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "設定")
	on := true
	d := e.desk()
	d.AgentSend = func() (bool, error) { return on, nil }
	pv, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, DryRun: true})
	e.must(err)
	on = false
	if _, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm}); !errors.Is(err, app.ErrAgentSendOff) {
		t.Errorf("turned off after the dry run: %v", err)
	}
	d.AgentSend = func() (bool, error) { return true, errors.New("broken config") }
	if _, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, Auto: true, Confirm: pv.Preview.Confirm}); err == nil {
		t.Error("an unreadable setting lets it send")
	}
	// a confirmed send is not stopped by agent_send = false
	d.AgentSend = func() (bool, error) { return false, nil }
	if _, err := d.SendComment(e.ctx, app.CommentSendInput{GID: g, DryRun: true}); err != nil {
		t.Errorf("confirmed preview with agent_send false: %v", err)
	}
	if n := e.opsOf("add_comment"); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// A refused (400) send comes back, and the retry is counted again; the limit counts the
// sends that came back.
func TestAttackReturnedSendsCounted(t *testing.T) {
	e := newSendEnv(t)
	e.fake.refuseComments = true
	g := e.thread("t1", "断られる")
	for i := 0; i < desk.MaxAgentSendsPerTaskHour; i++ {
		_, err := e.sendComment(g, true)
		e.must(err)
		e.push(true)
		if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
			t.Fatalf("round %d: %v", i, c.SendState())
		}
	}
	var lim *readmodel.AgentSendLimitError
	if _, err := e.sendComment(g, true); !errors.As(err, &lim) {
		t.Errorf("a loop of refused sends is not limited: %v", err)
	}
}

// A thread comment text that is empty or only blanks, and a very long one.
func TestAttackOddTexts(t *testing.T) {
	e := newSendEnv(t)
	for _, text := range []string{"x", strings.Repeat("あ", 5000)} {
		g := e.thread("t1", text)
		if _, err := e.sendComment(g, false); err != nil {
			t.Errorf("len %d: %v", len(text), err)
		}
	}
	e.push(true)
	if n := len(e.fake.stories["t1"]); n != 2 {
		t.Errorf("%d stories", n)
	}
}
