package ghsync

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/github"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments on GitHub's issues (Issue #327, design-327.md 4・6 章).

const issue0 = "I_" + item0

// comment queues comment text on item, as ctx's writer by.
func (e *pushEnv) comment(t *testing.T, ctx context.Context, item, text, by string) readmodel.GitHubCommentQueued {
	t.Helper()
	q, err := e.st.QueueGitHubComment(ctx, readmodel.GitHubCommentWrite{Item: "gh:" + item, Specs: []string{"amasok/1"}, By: by,
		Build: func(_ readmodel.GitHubCommentTarget, marker string) (string, error) {
			return outbox.GitHubCommentBody(text, desk.GitHubSignature(0, by), marker)
		}}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// asks is how many requests of the fake start with prefix.
func (e *pushEnv) asks(prefix string) int { return len(asked(e.f, prefix)) }

func (e *pushEnv) comments(issue string) []string {
	e.f.sends()
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	var out []string
	for _, m := range e.f.send.comments[issue] {
		out = append(out, m.body)
	}
	return out
}

func (e *pushEnv) fetchedAt(t *testing.T, item string) string {
	t.Helper()
	db, err := sql.Open("sqlite", e.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var at string
	if err := db.QueryRow("SELECT details_fetched_at FROM gh_project_items WHERE id = ?", "gh:"+item).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// Two comments are sent as they are, in their order, and the item's details are taken as
// not fetched.
func TestCommentSent(t *testing.T) {
	e := newSendEnv(t, 0)
	e.f.details[item0] = ghmodel.ItemDetails{}
	if err := e.p.Details(context.Background(), "gh:"+item0); err != nil {
		t.Fatal(err)
	}
	if e.fetchedAt(t, item0) == "" {
		t.Fatal("the details were not fetched")
	}
	e.comment(t, context.Background(), item0, "再現しました", desk.ByTUI)
	e.comment(t, context.Background(), item0, "再現しました", desk.ByTUI)
	if res := e.push(t); res.Sent != 2 || res.Remaining != 0 || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := e.comments(issue0)
	if len(got) != 2 || !strings.HasPrefix(got[0], "再現しました\n\n<!-- asagao:send:") || got[0] == got[1] {
		t.Errorf("comments %q", got)
	}
	if at := e.fetchedAt(t, item0); at != "" {
		t.Errorf("details fetched at %q", at)
	}
}

// A comment made without an answer is found by its marker: sent once.
func TestCommentLostAnswerIsFound(t *testing.T) {
	e := newSendEnv(t, 5*time.Minute)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.sends().lose["comment"] = 1
	if _, err := e.p.Push(context.Background()); err == nil {
		t.Fatal("a lost answer is the send's error")
	}
	for i := range 60 { // others after it: a page more to look at
		e.f.send.comments[issue0] = append(e.f.send.comments[issue0], fakeMade{id: "IC_o" + strconv.Itoa(i), body: "x", creator: "U_o", at: e.f.send.clock()})
	}
	e.now = e.now.Add(2 * time.Minute)
	if res := e.push(t); res.Sent != 1 || e.asks("comment ") != 1 || len(e.ops(t)) != 0 {
		t.Errorf("result %+v, asked %d times", res, e.asks("comment "))
	}
}

// One not made is looked for, and sent again only a minute after it was sent; the comment
// after it on the same issue waits, one on another issue does not.
func TestCommentNotMadeSentAgainAfterAMinute(t *testing.T) {
	e := newPushEnv(t, 2)
	e.f.sends().clock = func() time.Time { return e.now }
	e.comment(t, context.Background(), item0, "first", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	e.comment(t, context.Background(), item0, "second", desk.ByTUI)
	e.comment(t, context.Background(), "PVTI_PVT_1_1", "other", desk.ByTUI)
	e.now = e.now.Add(30 * time.Second)
	e.push(t)
	if len(e.comments(issue0)) != 0 || len(e.comments("I_PVTI_PVT_1_1")) != 1 {
		t.Fatalf("at 30s: %q, %q", e.comments(issue0), e.comments("I_PVTI_PVT_1_1"))
	}
	e.now = e.now.Add(time.Minute)
	e.push(t)
	got := e.comments(issue0)
	if len(got) != 2 || !strings.HasPrefix(got[0], "first") || !strings.HasPrefix(got[1], "second") {
		t.Errorf("at 90s: %q", got)
	}
}

// Another person's comment with the same marker, and the marker with a text after it, are
// not taken for it.
func TestCommentMarkerOfOthersNotTaken(t *testing.T) {
	e := newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	p, err := outbox.PayloadOf[outbox.GitHubAddComment](e.ops(t)[0])
	if err != nil {
		t.Fatal(err)
	}
	e.f.send.comments[issue0] = []fakeMade{{id: "IC_x", body: p.Body, creator: "U_other", at: e.now}, {id: "IC_y", body: p.Body + "\nmore", creator: "U_me", at: e.now}}
	e.now = e.now.Add(2 * time.Minute)
	if res := e.push(t); res.Sent != 1 || len(e.comments(issue0)) != 3 {
		t.Errorf("result %+v, %d comments", res, len(e.comments(issue0)))
	}
}

// others puts n comments of others on issue, newer than any the test sends.
func (e *pushEnv) others(issue string, n int) {
	s := e.f.sends()
	for i := range n {
		s.comments[issue] = append(s.comments[issue], fakeMade{id: "IC_x" + strconv.Itoa(i), body: "x", creator: "U_o", at: t0.Add(time.Hour)})
	}
}

// One on an issue with more newer comments than one send can look at is never known not to
// be there: once looked for to the end it is shown to the user as failed, not sent again and
// not looked for for ever (Issue #415). Tried again, it is looked for from the newest.
func TestCommentLookInParts(t *testing.T) {
	e := newSendEnv(t, 0)
	s := e.f.sends()
	e.others(issue0, 700)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	lines := e.recordTo(t)
	s.fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(5 * time.Minute)
	e.push(t)
	if op, _ := outbox.PayloadOf[outbox.GitHubAddComment](e.ops(t)[0]); op.Cursor == "" || op.Seen != 450 { // (a read of the ten is whose token it is)
		t.Fatalf("after one send: %+v", op)
	}
	e.now = e.now.Add(time.Minute)
	res := e.push(t)
	row := e.ops(t)[0]
	op, _ := outbox.PayloadOf[outbox.GitHubAddComment](row)
	if res.Failed != 1 || row.State != outbox.StateFailed || row.LastError != kept(tCommentUnsure) || op.Cursor != "" || op.Seen != 0 || e.asks("comment ") != 1 {
		t.Fatalf("at the end of a look in parts: %+v, %+v, sent %d times", res, row, e.asks("comment "))
	}
	if r, _ := byOp(lines())[float64(row.ID)]["reason"].(map[string]any); r["code"] != audit.ReasonAmbiguous {
		t.Errorf("recorded %v", r)
	}
	looks := e.asks("find comments")
	e.now = e.now.Add(time.Minute)
	if e.push(t); e.asks("find comments") != looks {
		t.Error("looked for again by itself")
	}
	// it was there after all, the newest now
	s.comments[issue0] = append(s.comments[issue0], fakeMade{id: "IC_late", body: op.Body, creator: "U_me", at: t0.Add(time.Hour)})
	if err := e.st.RetryOp(audit.Internal(context.Background()), row.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.push(t); res.Sent != 1 || e.asks("comment ") != 1 {
		t.Errorf("result %+v, sent %d times", res, e.asks("comment "))
	}
}

// Two lost comments share the reads of a send: a look cut short for that alone, which a
// send of its own can finish, starts again from the newest, and the user is not asked.
func TestCommentLookCutByAnother(t *testing.T) {
	e := newPushEnv(t, 2)
	e.f.sends().clock = func() time.Time { return e.now }
	const issue1 = "I_PVTI_PVT_1_1"
	e.others(issue0, 300)
	e.others(issue1, 300)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.comment(t, context.Background(), "PVTI_PVT_1_1", "b", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr, lostErr}
	e.p.Push(context.Background())
	e.p.Push(context.Background())
	if n := e.asks("comment "); n != 2 {
		t.Fatalf("sent %d times", n)
	}
	cut := false
	for range 4 {
		e.now = e.now.Add(2 * time.Minute)
		if res := e.push(t); res.Failed != 0 {
			t.Fatalf("result %+v", res)
		}
		for _, op := range e.ops(t) {
			p, _ := outbox.PayloadOf[outbox.GitHubAddComment](op)
			cut = cut || p.Cursor != ""
		}
	}
	if !cut || e.asks("comment ") != 4 || len(e.ops(t)) != 0 || len(e.comments(issue0)) != 301 || len(e.comments(issue1)) != 301 {
		t.Errorf("cut %v, sent %d times, left %+v", cut, e.asks("comment "), e.ops(t))
	}
}

// A look cut short again and again ends too: what the looks from the newest saw adds up.
func TestCommentLookCutAgainAndAgainEnds(t *testing.T) {
	e := newSendEnv(t, 0)
	e.others(issue0, 300)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	id := e.ops(t)[0].ID
	for i, want := range []outbox.State{outbox.StatePending, outbox.StateFailed} {
		e.now = e.now.Add(2 * time.Minute)
		p, _ := outbox.PayloadOf[outbox.GitHubAddComment](e.ops(t)[0])
		if err := e.st.SetGitHubCreateLook(context.Background(), id, "150", p.Seen+150); err != nil { // cut after three pages
			t.Fatal(err)
		}
		e.push(t)
		if op := e.ops(t)[0]; op.State != want {
			t.Fatalf("look %d: %+v", i, op)
		}
	}
	if e.asks("comment ") != 1 {
		t.Errorf("sent %d times", e.asks("comment "))
	}
}

// An approved comment that cannot be known to be there fails its approval, saying so (GitHub
// refused nothing); approved again, it is looked for before anything is sent.
func TestCommentUnsureApproval(t *testing.T) {
	e := newApvEnv(t)
	e.others(issue0, 700)
	e.comment(t, e.agent(apvX), item0, "見ました", "mcp:x")
	if err := e.st.SealApproval(context.Background(), apvX, e.now); err != nil {
		t.Fatal(err)
	}
	e.approve(t, apvX)
	e.f.sends().fail["comment"] = []error{lostErr}
	for range 3 {
		e.pushLoose()
		e.now = e.now.Add(2 * time.Minute)
	}
	if s, why := e.state(t, apvX); s != approval.StateFailed || why != kept(tCommentUnsure) {
		t.Fatalf("state %s (%s)", s, why)
	}
	e.approve(t, apvX)
	looks := e.asks("find comments")
	for range 2 {
		e.push(t)
		e.now = e.now.Add(2 * time.Minute)
	}
	if s, _ := e.state(t, apvX); s != approval.StateFailed || e.asks("find comments") == looks || e.asks("comment ") != 1 {
		t.Errorf("approved again: state %s, %d looks, sent %d times", s, e.asks("find comments")-looks, e.asks("comment "))
	}
}

// GitHub's refusal (the conversation locked, the issue gone, no scope) fails the comment
// only: a field changed with it is sent, and nothing is held.
func TestCommentRefusedFailsAlone(t *testing.T) {
	for typ, want := range map[string]string{"FORBIDDEN": "locked", "NOT_FOUND": "locked", "INSUFFICIENT_SCOPES": "public_repo", "UNPROCESSABLE": "locked"} {
		e := newSendEnv(t, 0)
		e.comment(t, context.Background(), item0, "a", desk.ByTUI)
		e.queue(t, "PVT_1", item0, "o_done", "U_me")
		e.f.sends().fail["comment"] = []error{refusedErr{typ, "This conversation is locked"}}
		res := e.push(t)
		if res.Sent != 1 || res.Failed != 1 || res.Held != "" || e.fakeStatus("PVT_1", item0) != "o_done" {
			t.Errorf("%s: result %+v, status %s", typ, res, e.fakeStatus("PVT_1", item0))
		}
		ops := e.ops(t)
		if len(ops) != 1 || ops[0].State != outbox.StateFailed || !strings.Contains(ops[0].LastError, want) {
			t.Fatalf("%s: ops %+v", typ, ops)
		}
		if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 1 {
			t.Errorf("%s: items %v", typ, ids)
		}
		// tried again, it is looked for first
		if err := e.st.RetryOp(context.Background(), ops[0].ID); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(2 * time.Minute)
		if res := e.push(t); res.Sent != 1 || e.asks("find comments") != 1 {
			t.Errorf("%s: retried %+v", typ, res)
		}
	}
}

// A look GitHub refuses fails the comment (it does not wait for ever).
func TestCommentLookRefusedFails(t *testing.T) {
	e := newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	e.f.sends().fail["find comments"] = []error{refusedErr{"NOT_FOUND", "gone"}}
	if res := e.push(t); res.Failed != 1 || e.ops(t)[0].State != outbox.StateFailed {
		t.Errorf("result %+v, op %+v", res, e.ops(t)[0])
	}
}

// A look GitHub answers without the comments (too large, its own error) keeps that comment
// waiting, and says so; the other changes are sent all the same.
func TestCommentLookFailingStopsNothingElse(t *testing.T) {
	e := newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(10 * time.Minute)
	e.comment(t, context.Background(), item0, "b", desk.ByTUI)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	for range 3 {
		e.f.sends().fail["find comments"] = []error{&github.APIError{Status: 200, Message: "the comments are too large to read"}}
		res := e.push(t)
		if res.Failed != 0 || res.Held != "" || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].String(), "too large") {
			t.Fatalf("result %+v", res)
		}
		e.now = e.now.Add(10 * time.Minute)
	}
	if e.fakeStatus("PVT_1", item0) != "o_done" || e.asks("comment ") != 1 {
		t.Errorf("status %s, %d comments sent", e.fakeStatus("PVT_1", item0), e.asks("comment "))
	}
	if ops := e.ops(t); len(ops) != 2 || !ops[0].Verify {
		t.Errorf("ops %+v", ops)
	}
	// looked for to the end: found or sent again once, and the one after it goes
	if res := e.push(t); res.Sent != 2 || len(e.ops(t)) != 0 || len(e.comments(issue0)) != 2 {
		t.Errorf("once it can be read: %+v", res)
	}
}

// Another account's token sends nothing.
func TestCommentOtherAccountHeld(t *testing.T) {
	e := newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	e.f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	e.p.Push(context.Background())
	if e.asks("comment ") != 0 || len(e.ops(t)) != 1 {
		t.Errorf("sent %d times, ops %d", e.asks("comment "), len(e.ops(t)))
	}
}

// The item's issue changes, and the item goes, after the comment is queued: it is sent
// where it was written.
func TestCommentGoesWhereItWasWritten(t *testing.T) {
	e := newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	other := item(item0)
	other.ContentID, other.Repo = "I_elsewhere", "evil/repo"
	e.f.items["PVT_1"] = []ghmodel.ProjectItem{other}
	syncAt(t, e.p, &e.now, t0.Add(time.Hour), true) // pushes first
	if len(e.comments(issue0)) != 1 || len(e.comments("I_elsewhere")) != 0 {
		t.Errorf("comments %q, %q", e.comments(issue0), e.comments("I_elsewhere"))
	}
	e = newSendEnv(t, 0)
	e.comment(t, context.Background(), item0, "a", desk.ByTUI)
	db, err := sql.Open("sqlite", e.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("DELETE FROM gh_project_items"); err != nil {
		t.Fatal(err)
	}
	if res := e.push(t); res.Sent != 1 || len(e.comments(issue0)) != 1 {
		t.Errorf("the item gone: %+v, %q", res, e.comments(issue0))
	}
}

// An agent's comment waits for the approval; a person changes its text only (the signature
// one line still, the marker put back), and what the push writes while it looks for one it
// lost does not make it another than what was approved.
func TestCommentApproval(t *testing.T) {
	e := newApvEnv(t)
	e.comment(t, e.agent(apvX), item0, "見ました", "mcp:x")
	if err := e.st.SealApproval(context.Background(), apvX, e.now); err != nil {
		t.Fatal(err)
	}
	if e.push(t); len(e.comments(issue0)) != 0 {
		t.Fatal("sent before the approval")
	}
	sc, err := e.apv.Prepare(e.tui, apvX)
	if err != nil {
		t.Fatal(err)
	}
	op := sc.Entries[0].Op
	p, _ := outbox.PayloadOf[outbox.GitHubAddComment](op)
	if f := approval.DocFields(op); len(f) != 1 || f[0] != "body" {
		t.Errorf("fields to change %v", f)
	}
	before := outbox.GitHubEditableBody(p.Body, p.Marker)
	after := strings.Replace(before, "見ました", "見ました。直します", 1)
	if changed, err := e.apv.Edit(e.tui, app.ShownOf(sc), op.ApprovalSeq, app.EditDoc{"body": before}, app.EditDoc{"body": after}); err != nil || changed { // (changed: since it was shown)
		t.Fatalf("edit: %v %v", changed, err)
	}
	e.approve(t, apvX)
	e.f.sends().fail["comment"] = []error{lostErr}
	e.pushLoose()
	e.now = e.now.Add(2 * time.Minute)
	e.push(t)
	got := e.comments(issue0)
	if len(got) != 1 || got[0] != after+"\n\n"+outbox.GitHubMarker(p.Marker) || strings.Count(got[0], "`mcp:x`") > 1 || !strings.Contains(got[0], "asagao") {
		t.Fatalf("comments %q", got)
	}
	if s, r := e.state(t, apvX); s != approval.StateDone {
		t.Errorf("state %s (%s)", s, r)
	}
}
