package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/webauthn"
)

func webauthnCred(k *softKey) webauthn.Credential {
	return webauthn.Credential{ID: k.id, PublicKey: k.spki(), Alg: webauthn.AlgES256}
}

// 受け入れ条件 1: two approvals approved with one passkey's check are both approved by
// user:web, sent to Asana, and recorded (by web, tool approve) in the record of the writes.
func TestWebApproveTwo(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	if sa.Fingerprint == "" || len(sa.Fingerprint) != fpLen || sa.Content.ID != apvA || sa.Content.Fingerprint != sa.Fingerprint {
		t.Fatalf("screen = %+v", sa)
	}
	code, r, body := e.begin(b, sa.Screen, sb.Screen)
	if code != 200 || r.Begin == "" || len(r.Items) != 2 || len(r.Excluded) != 0 || r.RPID != "localhost" || len(r.Allow) != 1 {
		t.Fatalf("begin = %d %s", code, body)
	}
	code, body = e.finish(b, e.sign(r, e.srv.Origin()))
	if code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	rs := e.results(b, r.Begin)
	for _, id := range []string{apvA, apvB} {
		if o := outcomeOf(rs, id); o.Outcome != "sent" {
			t.Errorf("%s: %+v", id, o)
		}
		rec := e.record(id)
		if rec.ApprovedBy != string(approval.ByWeb) || rec.State != approval.StateDone {
			t.Errorf("%s: approved by %q, %s", id, rec.ApprovedBy, rec.State)
		}
	}
	e.fake.mu.Lock()
	due, name := e.fake.due, e.fake.name
	e.fake.mu.Unlock()
	if due != "2026-12-24" || name != "ログインの不具合 (直した)" {
		t.Errorf("Asana has due %q, name %q", due, name)
	}
	log, err := os.ReadFile(e.audit)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) != nil || m["event"] != audit.EventApproved {
			continue
		}
		n++
		if m["by"] != "web" || m["tool"] != "approve" || m["passkey"] != webauthn.KeyLabel(e.pk.id) || len(m["challenge"].(string)) != 64 {
			t.Errorf("approved line: %s", line)
		}
	}
	if n != 2 {
		t.Errorf("%d approved lines:\n%s", n, log)
	}
	// the results are the begin's session's only
	other := e.browser()
	if code, _, _ := other.do("GET", "/api/results/"+r.Begin, nil); code != http.StatusNotFound {
		t.Errorf("another session reads the results: %d", code)
	}
}

// 受け入れ条件 2: what changed after its screen was made is left out at the begin; the
// other is approved.
func TestWebBeginLeavesChangedOut(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}' WHERE approval_id = ?`, apvA)
	code, r, body := e.begin(b, sa.Screen, sb.Screen)
	if code != 200 || len(r.Items) != 1 || r.Items[0].Approval != apvB || len(r.Excluded) != 1 || r.Excluded[0].Approval != apvA {
		t.Fatalf("begin = %d %s", code, body)
	}
	if code, body := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	rs := e.results(b, r.Begin)
	if o := outcomeOf(rs, apvB); o.Outcome != "sent" {
		t.Errorf("apvB: %+v", o)
	}
	if rec := e.record(apvA); rec.State != approval.StateAwaiting || rec.ApprovedBy != "" {
		t.Errorf("the changed one: %s by %q", rec.State, rec.ApprovedBy)
	}
}

// 受け入れ条件 2 (after the begin): a row changed between the begin and the passkey's
// answer leaves that one approval out; the other is approved.
func TestWebFinishLeavesChangedOut(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	_, r, body := e.begin(b, sa.Screen, sb.Screen)
	if len(r.Items) != 2 {
		t.Fatalf("begin = %s", body)
	}
	e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}' WHERE approval_id = ?`, apvA)
	if code, body := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	rs := e.results(b, r.Begin)
	if o := outcomeOf(rs, apvA); o.Outcome != "changed" {
		t.Errorf("apvA: %+v", o)
	}
	if o := outcomeOf(rs, apvB); o.Outcome != "sent" {
		t.Errorf("apvB: %+v", o)
	}
	if rec := e.record(apvA); rec.State != approval.StateAwaiting {
		t.Errorf("the changed one is %s", rec.State)
	}
}

// 受け入れ条件 3: an approval whose content this session did not open cannot be begun,
// nor one another session opened.
func TestWebBeginRefusesUnopened(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	other := e.browser()
	so := e.screen(other, apvA)
	for _, ids := range [][]string{{"made-up"}, {so.Screen}, {apvA}} {
		if code, _, body := e.begin(b, ids...); code != http.StatusBadRequest {
			t.Errorf("begin %v = %d %s", ids, code, body)
		}
	}
	// the same approval twice
	sa := e.screen(b, apvA)
	sa2 := e.screen(b, apvA)
	if code, _, body := e.begin(b, sa.Screen, sa2.Screen); code != http.StatusBadRequest {
		t.Errorf("twice = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.State != approval.StateAwaiting {
		t.Errorf("approved: %s", rec.State)
	}
}

// 受け入れ条件 4: one the TUI approved first is left out (it is sending).
func TestWebTUIFirstLeftOut(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	_, r, body := e.begin(b, sa.Screen, sb.Screen)
	if len(r.Items) != 2 {
		t.Fatalf("begin = %s", body)
	}
	// the TUI approves apvA meanwhile
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	sc, err := e.apv.Prepare(tui, apvA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Approve(tui, []app.Shown{app.ShownOf(sc)}); err != nil {
		t.Fatal(err)
	}
	if code, body := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	rs := e.results(b, r.Begin)
	if o := outcomeOf(rs, apvA); o.Outcome != "refused" {
		t.Errorf("apvA: %+v", o)
	}
	if rec := e.record(apvA); rec.ApprovedBy != string(approval.ByTUI) {
		t.Errorf("apvA approved by %q", rec.ApprovedBy)
	}
	if rec := e.record(apvB); rec.ApprovedBy != string(approval.ByWeb) {
		t.Errorf("apvB approved by %q", rec.ApprovedBy)
	}
	// and its content can no longer be opened to approve (it is not awaiting)
	if code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA}); code != http.StatusConflict {
		t.Errorf("screen of the TUI's = %d", code)
	}
}

// stopsAfterFirst approves the first of the approvals and then stops, as ApproveVerified
// does when the server's context is cancelled part way.
type stopsAfterFirst struct{ *app.Approvals }

func (a stopsAfterFirst) ApproveVerified(ctx context.Context, shown []app.Shown, p *app.WebProof) (app.ApproveResult, error) {
	res, err := a.Approvals.ApproveVerified(ctx, shown[:1], p)
	if err != nil {
		return res, err
	}
	return res, context.Canceled
}

// Stopped part way, what was approved is recorded and told as approved (waiting to be
// sent), the rest as left out.
func TestWebApproveStoppedPartWay(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start(func(o *Options) { o.Approvals = stopsAfterFirst{e.apv} })
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	_, r, body := e.begin(b, sa.Screen, sb.Screen)
	if len(r.Items) != 2 {
		t.Fatalf("begin = %s", body)
	}
	if code, body := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	rs := e.results(b, r.Begin)
	if o := outcomeOf(rs, apvA); o.Outcome != "queued" {
		t.Errorf("the approved one: %+v", o)
	}
	if o := outcomeOf(rs, apvB); o.Outcome != "refused" {
		t.Errorf("the other: %+v", o)
	}
	log, err := os.ReadFile(e.audit)
	if err != nil || !strings.Contains(string(log), `"approval":"`+apvA) || strings.Contains(string(log), `"approval":"`+apvB) {
		t.Errorf("the record of the writes: %s, %v", log, err)
	}
}

// The passkey's answer is used once, for its begin's session, from this origin.
func TestWebFinishRefusals(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	// another origin (a dashboard on another port)
	_, r, _ := e.begin(b, sa.Screen)
	if code, _ := e.finish(b, e.sign(r, "http://localhost:3000")); code != http.StatusBadRequest {
		t.Errorf("another origin = %d", code)
	}
	if e.record(apvA).State != approval.StateAwaiting {
		t.Fatal("approved with another origin")
	}
	// used once: the same answer again
	_, r, _ = e.begin(b, sa.Screen)
	req := e.sign(r, e.srv.Origin())
	other := e.browser()
	if code, _ := e.finish(other, req); code != http.StatusBadRequest {
		t.Errorf("another session's finish = %d", code)
	}
	if code, body := e.finish(b, req); code != http.StatusAccepted {
		t.Fatalf("finish = %d %s", code, body)
	}
	e.results(b, r.Begin)
	if code, _ := e.finish(b, req); code != http.StatusBadRequest {
		t.Errorf("the same answer twice = %d", code)
	}
	// a challenge older than ChallengeTTL
	sb := e.screen(b, apvB)
	_, r, _ = e.begin(b, sb.Screen)
	e.clock.add(ChallengeTTL + time.Second)
	if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusBadRequest {
		t.Errorf("an old challenge = %d", code)
	}
	if e.record(apvB).State != approval.StateAwaiting {
		t.Error("approved with an old challenge")
	}
}

// A body over 64 KiB is refused.
func TestWebBodyLimit(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	big := beginRequest{Screens: []string{strings.Repeat("x", MaxBody)}}
	if code, _, _ := b.do("POST", "/api/approve/begin", big); code != http.StatusBadRequest {
		t.Errorf("begin of %d bytes = %d", MaxBody, code)
	}
	if code, _, _ := b.do("POST", "/api/screens", map[string]string{"approval": strings.Repeat("x", MaxBody)}); code != http.StatusBadRequest {
		t.Errorf("screens of %d bytes = %d", MaxBody, code)
	}
	// unknown keys too
	if code, _, _ := b.do("POST", "/api/approve/begin", map[string]any{"screens": []string{"x"}, "fingerprint": "f"}); code != http.StatusBadRequest {
		t.Errorf("an unknown key = %d", code)
	}
}

// At most two screens are made a second.
func TestWebScreensRate(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	for i := range 3 {
		code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA})
		want := 200
		if i == 2 {
			want = http.StatusTooManyRequests
		}
		if code != want {
			t.Errorf("screen %d = %d", i, code)
		}
	}
	e.clock.add(time.Second)
	if code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA}); code != 200 {
		t.Errorf("a second later = %d", code)
	}
}

// 15 minutes with nothing done stop the server (its clock moved); reading the list does
// not count, a POST does.
func TestWebIdleStop(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	var goesOn func(*Server)
	s := e.start(func(o *Options) { goesOn = idleLooks(t, o) })
	b := e.browser()
	e.clock.add(14 * time.Minute)
	e.screen(b, apvA) // a POST
	e.clock.add(14 * time.Minute)
	if code, _, _ := b.do("GET", "/api/approvals", nil); code != 200 {
		t.Fatalf("list = %d", code)
	}
	goesOn(s)                    // within 15 minutes of a POST
	e.clock.add(2 * time.Minute) // the list's read did not count
	waitDone(t, s.Done(), "the idle stop")
}

// The server stops once the store's version changed.
func TestWebVersionStop(t *testing.T) {
	e := newWebEnv(t)
	changed := make(chan bool)
	s := e.start(func(o *Options) {
		o.VersionPoll = 5 * time.Millisecond
		o.VersionChanged = func(ctx context.Context) (bool, error) {
			select {
			case v := <-changed:
				return v, nil
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
	})
	for _, v := range []bool{false, false, true} { // (that it looks again says that it goes on)
		select {
		case changed <- v:
		case <-s.Done():
			t.Fatal("stopped before the version changed")
		case <-time.After(30 * time.Second):
			t.Fatal("the version is not looked at")
		}
	}
	waitDone(t, s.Done(), "the version's stop")
}

// An approval that waits for an earlier one is refused as a conflict that names it, not as a
// fault of the page's.
func TestWebScreenWaitsForEarlier(t *testing.T) {
	e := newWebEnv(t)
	for _, id := range []string{apvA, apvB} {
		e.queue(id, func(ctx context.Context) error {
			return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "named by " + id}, e.clock.Now())
		})
	}
	e.start()
	code, body, _ := e.browser().do("POST", "/api/screens", screenRequest{Approval: apvB})
	if code != http.StatusConflict || !bytes.Contains(body, []byte(apvA)) {
		t.Errorf("screen = %d %s, want %d that names %s", code, body, http.StatusConflict, apvA)
	}
}

// The list and the screen show an agent's hidden characters as their code; the page
// draws with textContent only.
func TestWebScreenVisible(t *testing.T) {
	e := newWebEnv(t)
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ok‮evil\x1b]52;c;AAAA\x07 a​b‏c"}, e.clock.Now())
	})
	e.start()
	b := e.browser()
	code, body, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA})
	if code != 200 {
		t.Fatalf("screen = %d %s", code, body)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	s, _ := json.Marshal(raw)
	for _, bad := range []string{"‮", "\x1b", "\x07"} {
		if bytes.Contains(s, []byte(bad)) {
			t.Errorf("the screen passes %q", bad)
		}
	}
	if bytes.Contains(s, []byte("\u200b")) || !bytes.Contains(s, []byte("⟨U+200F⟩")) {
		t.Errorf("an invisible character is not shown as its code: %s", s)
	}
	_, js, _ := b.do("GET", "/app.js", nil)
	if bytes.Contains(js, []byte("innerHTML")) || bytes.Contains(js, []byte("insertAdjacentHTML")) || bytes.Contains(js, []byte("eval(")) {
		t.Error("app.js draws HTML from text")
	}
}

// The digest of a screen does not depend on when its values were read, and changes with
// any value shown.
func TestWebScreenDigest(t *testing.T) {
	sc := webScreen{ID: apvA, Fingerprint: "f", Entries: []screenEntry{{Kind: "update_task", Fields: []screenField{{Label: "期日", Before: "a", After: "b"}}}}}
	d := webScreenDigest(sc)
	sc2 := sc
	sc2.Entries = []screenEntry{{Kind: "update_task", Fields: []screenField{{Label: "期日", Before: "a", After: "c"}}}}
	if webScreenDigest(sc2) == d {
		t.Error("the digest does not change with the value after")
	}
	if webScreenDigest(sc) != d {
		t.Error("the digest is not stable")
	}
}

// The list's GET needs the CSRF token, and does not touch the approvals.
func TestWebListGuards(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	if code, _, _ := b.do("GET", "/api/approvals", nil, func(r *http.Request) { r.Header.Del(csrfHeader) }); code != http.StatusForbidden {
		t.Errorf("without CSRF = %d", code)
	}
	code, body, _ := b.do("GET", "/api/approvals", nil)
	var l listResponse
	if code != 200 || json.Unmarshal(body, &l) != nil || len(l.Items) != 2 {
		t.Fatalf("list = %d %s", code, body)
	}
	for _, it := range l.Items {
		if !it.Approvable || it.Opened {
			t.Errorf("%+v", it)
		}
	}
	e.screen(b, apvA)
	_, body, _ = b.do("GET", "/api/approvals", nil)
	_ = json.Unmarshal(body, &l)
	if !l.Items[0].Opened && !l.Items[1].Opened {
		t.Errorf("the opened one is not marked: %s", body)
	}
	if code, _, _ := b.do("GET", "/a/"+apvA, nil); code != 200 {
		t.Errorf("the page of an approval = %d", code)
	}
	if code, _, _ := b.do("GET", "/a/../etc", nil); code == 200 {
		t.Errorf("a page that is not one = %d", code)
	}
}
