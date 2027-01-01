package webui

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/webauthn"
)

// The approval with a passkey (design.md 2.3, design-web.md 2.1・6 章): begin takes screen
// ids only (of screens this session made), makes each approval's screen again (one at a
// time, BeginReadTimeout in all) and compares it with what its id is bound to, then makes
// the challenge of those left (one in the server); finish checks the passkey's answer
// once, within ChallengeTTL, binds it (NewWebProof) and approves them (ApproveVerified)
// on the server's context, then pushes as the TUI does after it approves. The results
// are the begin's session's only.

var (
	tBusy          = i18n.New("ほかの承認を進めています。終わってからもう一度押してください", "another approval is going on; press again once it is over")
	tChooseCount   = i18n.New("選べるのは 1〜%d 件です", "choose 1 to %d")
	tTwice         = i18n.New("同じ承認を 2 回選んでいます", "the same approval is chosen twice")
	tNotOpened     = i18n.New("中身を開いていない承認は選べません。中身を開いてください", "an approval whose content was not opened cannot be chosen; open its content")
	tChanged       = i18n.New("中身が変わりました。見直してください", "its content changed; look at it again")
	tReadTimeout   = i18n.New("時間内に読めませんでした", "it could not be read in time")
	tReadFailed    = i18n.New("Asana を読めませんでした。あとでもう一度試してください", "Asana could not be read; try again later")
	tNoBegin       = i18n.New("本人確認ができませんでした。もう一度押してください", "the check could not be made; press again")
	tBadProof      = i18n.New("本人確認の結果が正しくありません", "the passkey's answer is not right")
	tCopiedKey     = i18n.New("鍵が写された疑いがあります。TUI の space w で鍵を確かめてください", "the key may have been copied; look at the keys with space w in the TUI")
	tStopped       = i18n.New("止まっています", "stopped")
	tNoResult      = i18n.New("その承認の結果はありません", "there is no result of that approval")
	tSent          = i18n.New("送りました", "sent")
	tQueuedOffline = i18n.New("承認しました (オフラインなので、つながったら送ります)", "approved (offline: sent once connected)")
	tQueued        = i18n.New("承認しました (送るのを待っています)", "approved (waiting to be sent)")
	tHeldAfter     = i18n.New("保留: %s", "held: %s")
	tFailedAfter   = i18n.New("失敗: %s", "failed: %s")
	tExcluded      = i18n.New("外しました: %s", "left out: %s")
	tChangedSince2 = i18n.New("承認のあとに変わりました", "it changed after it was shown")
	tAuditFailed   = i18n.New("%s: 書き込みの記録に書けません: %v", "%s: the record of the writes could not be written: %v")
	tPushFailed    = i18n.New("%s: 送れませんでした: %v", "%s: could not send: %v")
)

// begun is a begin's challenge waiting for its passkey.
type begun struct {
	id      string
	sess    *session
	input   app.ChallengeInput
	ch      []byte
	created time.Time
	items   []*bound
}

type beginRequest struct {
	Screens []string `json:"screens"`
}

type beginItem struct {
	Approval    string `json:"approval"`
	Screen      string `json:"screen"`
	Summary     string `json:"summary"`
	Fingerprint string `json:"fingerprint"`
	// Heads are how its entries' values start, a line each (headsOf).
	Heads []string `json:"heads"`
}

type excludedItem struct {
	Approval string `json:"approval"`
	Screen   string `json:"screen"`
	Message  string `json:"message"`
}

type beginResponse struct {
	Begin     string         `json:"begin,omitempty"`
	Challenge string         `json:"challenge,omitempty"`
	RPID      string         `json:"rp_id,omitempty"`
	Allow     []string       `json:"allow,omitempty"`
	TimeoutMS int64          `json:"timeout_ms,omitempty"`
	Items     []beginItem    `json:"items"`
	Excluded  []excludedItem `json:"excluded"`
}

func (s *Server) postBegin(w http.ResponseWriter, r *http.Request, sess *session) {
	var req beginRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return
	}
	if len(req.Screens) == 0 || len(req.Screens) > app.MaxWebApprovals {
		fail(w, http.StatusBadRequest, tChooseCount.F(s.lang, app.MaxWebApprovals))
		return
	}
	if !s.beginMu.TryLock() {
		fail(w, http.StatusConflict, tBusy.In(s.lang))
		return
	}
	defer s.beginMu.Unlock()
	// The screens are this session's: an id of another session, or of none, is refused.
	s.mu.Lock()
	if s.busy || (s.pending != nil && s.pending.sess != sess && s.live(s.pending)) {
		s.mu.Unlock()
		fail(w, http.StatusConflict, tBusy.In(s.lang))
		return
	}
	v := s.viewOf(sess)
	var chosen []*bound
	var why *i18n.Text
	seen := map[string]bool{}
	for _, id := range req.Screens {
		var b *bound
		if v != nil {
			for _, x := range v.screens {
				if equal(id, x.id) {
					b = x
				}
			}
		}
		switch {
		case b == nil:
			why = &tNotOpened
		case seen[b.approval]:
			why = &tTwice
		}
		if why != nil {
			break
		}
		seen[b.approval] = true
		chosen = append(chosen, b)
	}
	s.mu.Unlock()
	if why != nil {
		fail(w, http.StatusBadRequest, why.In(s.lang))
		return
	}
	// Each made again, one at a time, BeginReadTimeout in all, and compared with what its
	// id is bound to.
	resp := beginResponse{Items: []beginItem{}, Excluded: []excludedItem{}}
	rctx, cancel := context.WithTimeout(webCtx(r.Context()), BeginReadTimeout)
	defer cancel()
	var items []app.ChallengeItem
	var kept []*bound
	for _, b := range chosen {
		exclude := func(msg string) {
			resp.Excluded = append(resp.Excluded, excludedItem{Approval: b.approval, Screen: b.id, Message: msg})
		}
		if rctx.Err() != nil {
			exclude(tReadTimeout.In(s.lang))
			continue
		}
		sc, err := s.opt.Approvals.Prepare(rctx, b.approval)
		switch {
		case r.Context().Err() != nil:
			return // the browser went away
		case rctx.Err() != nil:
			exclude(tReadTimeout.In(s.lang))
			continue
		case errors.Is(err, app.ErrApprovalNotReady):
			exclude(tNotApprovable.F(s.lang, s.stateOf(rctx, b.approval)))
			continue
		case err != nil:
			s.logf("%s: %v", s.name, err)
			exclude(i18n.Message(s.lang, err))
			continue
		}
		content, _ := s.webScreenOf(rctx, sc)
		if sc.Fingerprint != b.fingerprint || webScreenDigest(content) != b.digest || sc.Approval.State != b.state {
			// Prepare puts the cache's before in place of what Asana did not give: told
			// apart from a change, which is to be looked at again.
			if unread(sc) {
				exclude(tReadFailed.In(s.lang))
			} else {
				exclude(tChanged.In(s.lang))
			}
			continue
		}
		items = append(items, app.ChallengeItem{ID: b.approval, Fingerprint: b.fingerprint})
		kept = append(kept, b)
		resp.Items = append(resp.Items, beginItem{Approval: b.approval, Screen: b.id, Summary: b.summary, Fingerprint: fpHead(b.fingerprint),
			Heads: headsOf(s.lang, content)})
	}
	if len(items) == 0 {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	creds, err := s.opt.WebCredentials.Load()
	if err != nil {
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusInternalServerError, i18n.Message(s.lang, err))
		return
	}
	if len(creds) == 0 {
		fail(w, http.StatusConflict, i18n.Message(s.lang, app.ErrNoWebCredentials))
		return
	}
	in, err := s.opt.Approvals.NewChallenge(s.origin, items)
	if err != nil {
		fail(w, http.StatusBadRequest, i18n.Message(s.lang, err))
		return
	}
	ch, err := in.Challenge()
	if err != nil {
		fail(w, http.StatusInternalServerError, i18n.Message(s.lang, err))
		return
	}
	bg := &begun{id: s.newID(16), sess: sess, input: in, ch: ch, created: s.opt.Now(), items: kept}
	s.mu.Lock()
	if s.stopped || s.busy || (s.pending != nil && s.pending.sess != sess && s.live(s.pending)) {
		s.mu.Unlock()
		fail(w, http.StatusConflict, tBusy.In(s.lang))
		return
	}
	s.pending = bg // the session's earlier challenge, if any, is dropped
	s.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp.Begin, resp.Challenge, resp.RPID, resp.TimeoutMS = bg.id, enc(ch), "localhost", 60_000
	for _, c := range creds {
		resp.Allow = append(resp.Allow, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

// live reports whether bg's challenge may still be answered (s.mu held).
func (s *Server) live(bg *begun) bool { return s.liveAt(bg.created) }

// liveAt reports whether a challenge made at created may still be answered.
func (s *Server) liveAt(created time.Time) bool {
	age := s.opt.Now().Sub(created)
	return age >= 0 && age <= ChallengeTTL
}

// stateOf is the word of approval id's state now.
func (s *Server) stateOf(ctx context.Context, id string) string {
	items, err := s.opt.Approvals.List(ctx, true)
	if err == nil {
		for _, it := range items {
			if it.ID == id {
				if !it.Sealed && it.State == approval.StateAwaiting {
					return tStateOpen.In(s.lang)
				}
				return s.stateWord(it.State)
			}
		}
	}
	return tStateUnknown.In(s.lang)
}

type cancelRequest struct {
	Begin string `json:"begin"`
}

// postCancel drops the session's challenge (the dialog or Touch ID was cancelled). The
// answer is the same whatever the begin was.
func (s *Server) postCancel(w http.ResponseWriter, r *http.Request, sess *session) {
	var req cancelRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return
	}
	s.mu.Lock()
	if bg := s.pending; bg != nil && bg.sess == sess && equal(req.Begin, bg.id) {
		s.pending = nil
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, struct{}{})
}

type finishRequest struct {
	Begin             string `json:"begin"`
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
}

type finishResponse struct {
	Begin string `json:"begin"`
}

// result is one approval's outcome.
type result struct {
	Approval string `json:"approval"`
	Summary  string `json:"summary"`
	Outcome  string `json:"outcome"` // sent, queued, held, failed, changed, refused
	Message  string `json:"message"`
}

// outcome is a begin's results, filled on the server's context.
type outcome struct {
	id      string
	done    chan struct{}
	results []result
}

type resultsResponse struct {
	Done    bool     `json:"done"`
	Results []result `json:"results"`
}

func (s *Server) postFinish(w http.ResponseWriter, r *http.Request, sess *session) {
	var req finishRequest
	if err := decode(w, r, &req); err != nil {
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return
	}
	// The challenge is used once, whatever comes of it.
	s.mu.Lock()
	bg := s.pending
	if bg == nil || bg.sess != sess || !equal(req.Begin, bg.id) {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, tNoBegin.In(s.lang))
		return
	}
	s.pending = nil
	if !s.live(bg) || s.busy || s.stopped {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, tNoBegin.In(s.lang))
		return
	}
	s.busy = true
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}
	proof, key, err := s.check(req, bg)
	if err != nil {
		release()
		s.logf("%s: %v", s.name, err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, tCopiedKey.In(s.lang))
			return
		}
		fail(w, http.StatusBadRequest, tBadProof.In(s.lang))
		return
	}
	out := &outcome{id: bg.id, done: make(chan struct{})}
	s.mu.Lock()
	v := s.viewOf(sess)
	if v == nil || s.stopped {
		s.mu.Unlock()
		release()
		fail(w, http.StatusServiceUnavailable, tStopped.In(s.lang))
		return
	}
	v.results = append(v.results, out)
	if len(v.results) > maxResults {
		v.results = slices.Clone(v.results[len(v.results)-maxResults:])
	}
	s.work.Go(func() { // under mu: the stop waits for it once it has dropped the views
		defer release()
		s.approve(bg, proof, key, out)
	})
	s.mu.Unlock()
	writeJSON(w, http.StatusAccepted, finishResponse{Begin: bg.id})
}

// check is the passkey's answer checked against the begin's challenge and the passkeys
// read again now, bound to the challenge's input; key is the passkey's label (its id's
// first 8 hex digits).
func (s *Server) check(req finishRequest, bg *begun) (proof *app.WebProof, key string, err error) {
	in, err := assertion(regProofRequest{CredentialID: req.ID, ClientDataJSON: req.ClientDataJSON,
		AuthenticatorData: req.AuthenticatorData, Signature: req.Signature}, bg.ch)
	if err != nil {
		return nil, "", err
	}
	creds, err := s.opt.WebCredentials.Load()
	if err != nil {
		return nil, "", err
	}
	res, err := webauthn.VerifyAssertion(webauthn.Config{RPID: "localhost", Origin: s.origin}, creds, in)
	if err != nil {
		return nil, "", err
	}
	proof, err = s.opt.Approvals.NewWebProof(res, bg.input)
	return proof, webauthn.KeyLabel(res.CredentialID()), err
}

// approve approves bg's approvals with proof (each in its own transaction: one left out,
// the others go on), records each approved in the record of the writes, pushes, and tells
// how each went. It runs on the server's context: closing the browser does not stop it.
func (s *Server) approve(bg *begun, proof *app.WebProof, key string, out *outcome) {
	defer close(out.done)
	ctx := webCtx(s.ctx)
	shown := make([]app.Shown, 0, len(bg.items))
	for _, b := range bg.items {
		shown = append(shown, b.shown)
	}
	res, err := s.opt.Approvals.ApproveVerified(ctx, shown, proof)
	results := make([]result, 0, len(bg.items))
	byID := map[string]*result{}
	for _, b := range bg.items {
		results = append(results, result{Approval: b.approval, Summary: b.summary})
	}
	for i := range results {
		byID[results[i].Approval] = &results[i]
	}
	if err != nil {
		// stopped part way (ctrl+c, the store's version): what was approved before stays
		// approved, so it is recorded and told as waiting to be sent; the rest is left out.
		s.logf("%s: %v", s.name, err)
		done := map[string]bool{}
		for _, id := range res.Approved {
			done[id] = true
			s.record(id, key, bg.ch)
		}
		for i := range results {
			if done[results[i].Approval] {
				results[i].Outcome, results[i].Message = "queued", tQueuedOffline.In(s.lang)
				continue
			}
			results[i].Outcome, results[i].Message = "refused", tExcluded.F(s.lang, i18n.Message(s.lang, err))
		}
		out.results = results
		return
	}
	for _, id := range res.Changed {
		if r := byID[id]; r != nil {
			r.Outcome, r.Message = "changed", tExcluded.F(s.lang, tChangedSince2.In(s.lang))
		}
	}
	for _, rf := range res.Refused {
		if r := byID[rf.ID]; r != nil {
			s.logf("%s: %s: %v", s.name, rf.ID, rf.Err)
			msg := i18n.Message(s.lang, rf.Err)
			if errors.Is(rf.Err, app.ErrApprovalNotReady) {
				msg = tNotApprovable.F(s.lang, s.stateOf(ctx, rf.ID))
			}
			r.Outcome, r.Message = "refused", tExcluded.F(s.lang, one(msg))
		}
	}
	for _, id := range res.Approved {
		s.record(id, key, bg.ch)
	}
	if len(res.Approved) > 0 {
		s.push(ctx, res.Approved, byID)
	}
	out.results = results
}

// record writes the line of an approval made with a passkey (design.md 2.3).
func (s *Server) record(id, key string, ch []byte) {
	if s.opt.Audit == nil {
		return
	}
	err := s.opt.Audit.Write(webCtx(s.ctx), audit.Record{Event: audit.EventApproved, By: audit.ByWeb, Tool: audit.ToolApprove,
		Approval: id, Passkey: key, Challenge: hex.EncodeToString(ch)})
	if err != nil {
		s.logf(tAuditFailed.In(s.lang), s.name, err)
	}
}

// unread reports whether Prepare could not read Asana for some of sc's befores (it gave
// the cache's in their place).
func unread(sc readmodel.ApprovalScreen) bool {
	if sc.Offline {
		return true
	}
	for _, e := range sc.Entries {
		if e.Unread != "" {
			return true
		}
	}
	return false
}

// push sends what was approved, as the TUI does after it approves (a sync, which pushes
// first), on the server's context with no writer; then tells how each approved went.
func (s *Server) push(webctx context.Context, approved []string, byID map[string]*result) {
	var perr error
	if s.opt.Push != nil {
		if _, perr = s.opt.Push.Sync(s.ctx, readmodel.SyncOptions{DeferCompleted: true}); perr != nil {
			s.logf(tPushFailed.In(s.lang), s.name, perr)
		}
	}
	// The desk is put right after the push, as the TUI does after its sync (settleDesk):
	// the tasks that may be in Asana are looked for there when the sync reached it.
	if s.opt.Desk != nil {
		var check app.DeskChecker
		if c, ok := s.opt.Push.(DeskChecker); ok && s.opt.Push != nil && perr == nil {
			if ch, err := c.Checker(s.ctx); err == nil {
				check = ch
			}
		}
		_, _ = s.opt.Desk.Settle(s.ctx, check) // best effort: the next sync settles what is left
	}
	states := map[string]readmodel.ApprovalItem{}
	if items, err := s.opt.Approvals.List(webctx, true); err == nil {
		for _, it := range items {
			states[it.ID] = it
		}
	}
	for _, id := range approved {
		r := byID[id]
		if r == nil {
			continue
		}
		it := states[id]
		switch it.State {
		case approval.StateDone:
			r.Outcome, r.Message = "sent", tSent.In(s.lang)
		case approval.StateHeld:
			r.Outcome, r.Message = "held", tHeldAfter.F(s.lang, one(it.Reason))
		case approval.StateFailed:
			r.Outcome, r.Message = "failed", tFailedAfter.F(s.lang, one(it.Reason))
		default:
			r.Outcome, r.Message = "queued", tQueued.In(s.lang)
			if s.opt.Push == nil || perr != nil {
				r.Message = tQueuedOffline.In(s.lang)
			}
		}
	}
}

// getResults is a begin's results, for the session that began it only.
func (s *Server) getResults(w http.ResponseWriter, sess *session, id string) {
	var out *outcome
	s.mu.Lock()
	if v := s.viewOf(sess); v != nil && id != "" {
		for _, o := range v.results {
			if equal(id, o.id) {
				out = o
			}
		}
	}
	s.mu.Unlock()
	if out == nil {
		fail(w, http.StatusNotFound, tNoResult.In(s.lang))
		return
	}
	select {
	case <-out.done:
		writeJSON(w, http.StatusOK, resultsResponse{Done: true, Results: out.results})
	default:
		writeJSON(w, http.StatusOK, resultsResponse{Done: false, Results: []result{}})
	}
}
