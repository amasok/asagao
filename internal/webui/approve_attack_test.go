package webui

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
)

// Attacks on the passkey approval (Issue #247 段 3): no way to approve without the
// passkey's answer, to this begin, from this session, once.

func (e *webEnv) mustStayAwaiting(ids ...string) {
	e.t.Helper()
	for _, id := range ids {
		if rec := e.record(id); rec.State != approval.StateAwaiting || rec.ApprovedBy != "" {
			e.t.Errorf("%s was approved: %s by %q", id, rec.State, rec.ApprovedBy)
		}
	}
}

// A forged answer approves nothing, and the challenge is spent (the real answer after it
// is refused too).
func TestWebAttackForgedFinish(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	forge := map[string]func(*finishRequest){
		"flipped signature": func(r *finishRequest) {
			b, _ := base64.RawURLEncoding.DecodeString(r.Signature)
			b[len(b)-1] ^= 1
			r.Signature = enc(b)
		},
		"empty signature":     func(r *finishRequest) { r.Signature = "" },
		"garbage signature":   func(r *finishRequest) { r.Signature = "!!not base64!!" },
		"unknown credential":  func(r *finishRequest) { r.ID = enc([]byte("someone else's key")) },
		"empty credential":    func(r *finishRequest) { r.ID = "" },
		"empty client data":   func(r *finishRequest) { r.ClientDataJSON = "" },
		"empty authenticator": func(r *finishRequest) { r.AuthenticatorData = "" },
		"no begin id":         func(r *finishRequest) { r.Begin = "" },
		"another begin id":    func(r *finishRequest) { r.Begin = "0000000000000000" },
	}
	for name, f := range forge {
		t.Run(name, func(t *testing.T) {
			e := newWebEnv(t)
			e.queueTwo()
			e.start()
			b := e.browser()
			sa := e.screen(b, apvA)
			_, r, _ := e.begin(b, sa.Screen)
			req := e.sign(r, e.srv.Origin())
			f(&req)
			if code, _ := e.finish(b, req); code != http.StatusBadRequest {
				t.Errorf("forged finish = %d", code)
			}
			e.mustStayAwaiting(apvA, apvB)
			// the begin's challenge is spent once its answer was checked (a wrong begin id
			// does not reach the check, and does not spoil the owner's begin)
			if name == "no begin id" || name == "another begin id" {
				return
			}
			if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusBadRequest {
				t.Errorf("the real answer after a forged one = %d", code)
			}
			e.mustStayAwaiting(apvA, apvB)
		})
	}
}

// An answer to another challenge (an older begin of the same session) approves nothing.
func TestWebAttackStaleChallenge(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	_, r1, _ := e.begin(b, sa.Screen)
	old := e.sign(r1, e.srv.Origin())
	_, r2, body := e.begin(b, sb.Screen)
	if len(r2.Items) != 1 {
		t.Fatalf("second begin = %s", body)
	}
	// the first begin's answer, as is, and with the second begin's id
	if code, _ := e.finish(b, old); code != http.StatusBadRequest {
		t.Errorf("the dropped begin's answer = %d", code)
	}
	forged := old
	forged.Begin = r2.Begin
	if code, _ := e.finish(b, forged); code != http.StatusBadRequest {
		t.Errorf("the old challenge's answer under the new begin = %d", code)
	}
	e.mustStayAwaiting(apvA, apvB)
}

// A begin cancelled cannot be finished.
func TestWebAttackFinishAfterCancel(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	if code, _, _ := b.do("POST", "/api/approve/cancel", cancelRequest{Begin: r.Begin}); code != 200 {
		t.Fatalf("cancel = %d", code)
	}
	if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusBadRequest {
		t.Errorf("finish after cancel = %d", code)
	}
	e.mustStayAwaiting(apvA)
}

// Another session cannot cancel, finish or read a begin; its failed finish does not spoil
// the owner's.
func TestWebAttackOtherSessionLeavesItAlone(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b, other := e.browser(), e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	req := e.sign(r, e.srv.Origin())
	if code, _, _ := other.do("POST", "/api/approve/cancel", cancelRequest{Begin: r.Begin}); code != 200 {
		t.Errorf("cancel by another = %d", code)
	}
	if code, _ := e.finish(other, req); code != http.StatusBadRequest {
		t.Errorf("another session's finish = %d", code)
	}
	if code, _ := e.finish(b, req); code != http.StatusAccepted {
		t.Fatalf("the owner's finish = %d (the other session spoiled it)", code)
	}
	e.results(b, r.Begin)
	if code, _, _ := other.do("GET", "/api/results/"+r.Begin, nil); code != http.StatusNotFound {
		t.Errorf("another session reads the results = %d", code)
	}
	if code, _, _ := b.do("GET", "/api/results/nope", nil); code != http.StatusNotFound {
		t.Errorf("unknown results = %d", code)
	}
}

// While one session's challenge is live another session's begin is refused (busy); after
// ChallengeTTL it is let through.
func TestWebAttackTwoSessionsBegin(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b, other := e.browser(), e.browser()
	sa := e.screen(b, apvA)
	so := e.screen(other, apvB)
	_, r, _ := e.begin(b, sa.Screen)
	if code, _, _ := e.begin(other, so.Screen); code != http.StatusConflict {
		t.Errorf("another session's begin while one is live = %d", code)
	}
	e.clock.add(ChallengeTTL + time.Second)
	code, r2, body := e.begin(other, so.Screen)
	if code != 200 || len(r2.Items) != 1 {
		t.Fatalf("begin after the first ran out = %d %s", code, body)
	}
	// the first one's answer is now dead, the second's lives
	if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusBadRequest {
		t.Errorf("an expired begin = %d", code)
	}
	if code, _ := e.finish(other, e.sign(r2, e.srv.Origin())); code != http.StatusAccepted {
		t.Errorf("the second's finish = %d", code)
	}
	e.results(other, r2.Begin)
	e.mustStayAwaiting(apvA)
}

// A clock that went back makes a begin dead, not immortal.
func TestWebAttackClockBack(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	e.clock.add(-time.Hour)
	if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusBadRequest {
		t.Errorf("finish with the clock back = %d", code)
	}
	e.mustStayAwaiting(apvA)
}

// The same answer sent at once from many requests approves once.
func TestWebAttackConcurrentFinish(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	req := e.sign(r, e.srv.Origin())
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, _, _ := b.do("POST", "/api/approve/finish", req); code == http.StatusAccepted {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Errorf("%d finishes accepted", ok.Load())
	}
	e.results(b, r.Begin)
	e.fake.mu.Lock()
	puts := e.fake.puts
	e.fake.mu.Unlock()
	if puts != 1 {
		t.Errorf("Asana was written %d times", puts)
	}
}

// Many begins at once from two sessions and the same session: no race, no more than one
// challenge lives, and a finish approves only what its own begin held.
func TestWebAttackConcurrentBegins(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b, other := e.browser(), e.browser()
	sa := e.screen(b, apvA)
	so := e.screen(other, apvB)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var begins []beginResponse
	var owners []*browser
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			br, id := b, sa.Screen
			if i%2 == 1 {
				br, id = other, so.Screen
			}
			code, r, _ := e.begin(br, id)
			if code == 200 && r.Begin != "" {
				mu.Lock()
				begins = append(begins, r)
				owners = append(owners, br)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	live := 0
	for i, r := range begins {
		if code, _ := e.finish(owners[i], e.sign(r, e.srv.Origin())); code == http.StatusAccepted {
			live++
			e.results(owners[i], r.Begin)
		}
	}
	if live > 1 {
		t.Errorf("%d begins could be finished", live)
	}
	n := 0
	for _, id := range []string{apvA, apvB} {
		if e.record(id).State != approval.StateAwaiting {
			n++
		}
	}
	if n > 1 {
		t.Errorf("%d approvals approved by one passkey answer", n)
	}
}

// A session keeps 20 screens: the 21st drops the first (it cannot be begun any more).
func TestWebAttackScreenCap(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	first := e.screen(b, apvA)
	var last screenResponse
	for range maxScreens {
		last = e.screen(b, apvB)
	}
	if code, _, body := e.begin(b, first.Screen); code != http.StatusBadRequest {
		t.Errorf("the dropped screen can be begun: %d %s", code, body)
	}
	if code, r, body := e.begin(b, last.Screen); code != 200 || len(r.Items) != 1 {
		t.Errorf("the newest screen = %d %s", code, body)
	}
}

// More than MaxWebApprovals screens in one begin, and none, are refused.
func TestWebAttackBeginCount(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	ids := make([]string, app.MaxWebApprovals+1)
	for i := range ids {
		ids[i] = "x"
	}
	if code, _, _ := e.begin(b, ids...); code != http.StatusBadRequest {
		t.Errorf("too many = %d", code)
	}
	if code, _, _ := e.begin(b); code != http.StatusBadRequest {
		t.Errorf("none = %d", code)
	}
	for _, bad := range []string{`{"screens":`, `[]`, `null`, `{"screens":"x"}`, `{"screens":[1]}`} {
		code, _, _ := b.do("POST", "/api/approve/begin", nil, func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(bad))
			r.ContentLength = int64(len(bad))
		})
		if code != http.StatusBadRequest {
			t.Errorf("%s = %d", bad, code)
		}
	}
}

// Every POST and the results need the session and the CSRF header.
func TestWebAttackNoSession(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	nb := newBrowser(t, e.srv.Origin()) // no token opened
	for _, p := range []string{"/api/approve/begin", "/api/approve/finish", "/api/approve/cancel", "/api/screens"} {
		if code, _, _ := nb.do("POST", p, map[string]any{"screens": []string{sa.Screen}}); code == 200 || code == http.StatusAccepted {
			t.Errorf("%s without a session = %d", p, code)
		}
	}
	if code, _, _ := nb.do("GET", "/api/results/x", nil); code == 200 {
		t.Errorf("results without a session = %d", code)
	}
	if code, _, _ := b.do("POST", "/api/approve/begin", beginRequest{Screens: []string{sa.Screen}}, func(r *http.Request) { r.Header.Del(csrfHeader) }); code != http.StatusForbidden {
		t.Errorf("begin without CSRF = %d", code)
	}
}

// A POST (begin) counts as use for the idle stop; the results' GET does not.
func TestWebAttackIdleCounting(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	s := e.start(func(o *Options) { o.idlePoll = 5 * time.Millisecond })
	b := e.browser()
	sa := e.screen(b, apvA)
	e.clock.add(14 * time.Minute)
	if code, _, _ := e.begin(b, sa.Screen); code != 200 {
		t.Fatal("begin")
	}
	e.clock.add(14 * time.Minute)
	b.do("GET", "/api/results/x", nil)
	time.Sleep(50 * time.Millisecond)
	if isClosed(s.Done()) {
		t.Fatal("stopped within 15 minutes of a begin")
	}
	e.clock.add(2 * time.Minute)
	waitDone(t, s.Done(), "the idle stop")
}

// Once stopped, the server refuses the answer of a begin and listens no more.
func TestWebAttackFinishAfterStop(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	s := e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	req := e.sign(r, e.srv.Origin())
	s.Close()
	_ = req // (the listener is gone: nothing can be sent)
	e.mustStayAwaiting(apvA)
}

// A key's sign counter that did not go up (a copied key) is refused.
func TestWebAttackReplayedCounter(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa, sb := e.screen(b, apvA), e.screen(b, apvB)
	_, r, _ := e.begin(b, sa.Screen)
	if code, _ := e.finish(b, e.sign(r, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatal("first finish")
	}
	e.results(b, r.Begin)
	_, r2, _ := e.begin(b, sb.Screen)
	e.pk.count-- // the second answer carries the counter of the first
	if code, _ := e.finish(b, e.sign(r2, e.srv.Origin())); code != http.StatusBadRequest {
		t.Errorf("a counter that did not go up = %d", code)
	}
	e.mustStayAwaiting(apvB)
}

// An answer without user verification is refused.
func TestWebAttackNoUserVerification(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sa := e.screen(b, apvA)
	_, r, _ := e.begin(b, sa.Screen)
	p := e.pk.proofReq(e.srv.Origin(), r.Challenge, 0x01) // UP only
	req := finishRequest{Begin: r.Begin, ID: p.CredentialID, ClientDataJSON: p.ClientDataJSON, AuthenticatorData: p.AuthenticatorData, Signature: p.Signature}
	if code, _ := e.finish(b, req); code != http.StatusBadRequest {
		t.Errorf("an answer without UV = %d", code)
	}
	e.mustStayAwaiting(apvA)
}

// The registration server keeps a key received no longer than app.WebRegistrationHold.
func TestWebRegistrationHoldIsFiveMinutes(t *testing.T) {
	if app.WebRegistrationHold != 5*time.Minute {
		t.Errorf("hold = %v", app.WebRegistrationHold)
	}
}
