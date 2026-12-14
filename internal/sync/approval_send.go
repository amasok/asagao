package sync

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The push of the entries of the approvals of the agents' writes (Issue #246,
// design-send.md 1 章): an entry of an approval is sent only once it is checked against
// what the user approved (checkApproved); one that does not pass holds its approval
// (held), for the user to approve again or discard. Once sent, it is kept (sent), revoked
// and read back; at the end of each pass, the approvals sending are settled (done,
// failed).

// ApprovalKey is the key that signs the approvals, and the list of the revoked ones
// (*approvalkey.Key). Without one, no approval's entry is sent.
type ApprovalKey interface {
	Verify(msg []byte, sig string) (bool, error)
	Revoke(id string) error
	Revoked(id string) (bool, error)
}

var (
	tApvNoRecord     = i18n.New("承認の記録がありません", "there is no record of the approval")
	tApvNotSending   = i18n.New("承認されていない行です", "the entry was not approved")
	tApvNoKey        = i18n.New("承認の鍵を使えません: %s", "the approval key cannot be used: %s")
	tApvRevoked      = i18n.New("取り消された承認です（済んだか捨てた承認は送り直しません）", "the approval was revoked (one done or discarded is not sent again)")
	tApvTooOld       = i18n.New("古い承認です。承認し直してください", "the approval is too old; approve it again")
	tApvAccount      = i18n.New("承認したときと違う Asana のアカウントです", "not the Asana account it was approved for")
	tApvFingerprint  = i18n.New("承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）", "the approval's entries changed after it was approved (added, removed or rewritten)")
	tApvSignature    = i18n.New("承認の署名が合いません", "the approval's signature does not match")
	tApvEntryChanged = i18n.New("承認した後に、行の中身が変わりました", "the entry changed after it was approved")
	tApvAsanaChanged = i18n.New("承認した後に、Asana の「%s」が変わりました", "%s changed in Asana after it was approved")
	tApvConflict     = i18n.New("承認した後に、Asana の値が変わりました", "Asana's values changed after it was approved")
	tApvPartly       = i18n.New("Asana が一部を受け付けません: %s", "Asana does not take part of it: %s")
	tApvFileChanged  = i18n.New("承認した後に、添付のファイルが変わりました", "the attached file changed after it was approved")
	tApvGoneAsana    = i18n.New("Asana に対象がありません: %s", "what it changes is not in Asana: %s")
	tApvRefused      = i18n.New("Asana が断りました: %s", "Asana refused it: %s")
)

// approvalHeld is an error that stops the approval of the entry sent: what was sent
// would not be what was approved (a file changed, a part Asana does not take).
type approvalHeld struct{ reason string }

func (e *approvalHeld) Error() string { return e.reason }

// holdApproval holds the approval of op with reason (its entries not sent wait again).
func (s *Pusher) holdApproval(ctx context.Context, op outbox.Op, reason string) error {
	return s.Store.HoldApproval(context.WithoutCancel(ctx), op.ApprovalID, termsafe.String(reason))
}

// checkApproved checks entry op of an approval before it is sent (design-send.md 1.1):
// send is false when it is not to be sent now (its approval was held or failed, or Asana
// could not be read: it waits). An error stops the push (offline, logged out, the store).
// withAsana is false for an entry that may have reached Asana already (verify): Asana's
// values are no longer the before then, and the check of what was sent finds it.
func (s *Pusher) checkApproved(ctx context.Context, op outbox.Op, withAsana bool, res *PushResult, drops *dropState) (send bool, err error) {
	hold := func(t i18n.Text, args ...any) (bool, error) { return false, s.holdApproval(ctx, op, kept(t, args...)) }
	rec, err := s.Store.GetApprovalRecord(ctx, op.ApprovalID)
	if errors.Is(err, readmodel.ErrNotFound) {
		res.Failed++
		return false, s.Store.MarkOpFailed(ctx, op.ID, i18n.Errorf(tApvNoRecord))
	}
	if err != nil {
		return false, err
	}
	if rec.State != approval.StateSending {
		return hold(tApvNotSending)
	}
	if s.Key == nil {
		return hold(tApvNoKey, "-")
	}
	if revoked, err := s.Key.Revoked(op.ApprovalID); err != nil {
		return hold(tApvNoKey, err.Error())
	} else if revoked {
		return hold(tApvRevoked)
	}
	if rec.ApprovedAt.IsZero() || s.clock().Sub(rec.ApprovedAt) > approval.MaxAge {
		return hold(tApvTooOld)
	}
	if me, err := s.Store.SyncedMeGID(ctx); err != nil {
		return false, err
	} else if me != "" && rec.Account != me {
		return hold(tApvAccount)
	}
	if len(rec.Ops) < rec.OpCount {
		return false, s.Store.FailApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvGoneAsana, "-"))
	}
	// every entry of the approval, as approved, makes the fingerprint approved
	copies := make([]approval.CopyRow, 0, len(rec.Ops))
	for _, o := range rec.Ops {
		c, err := approval.ParseApproved(o.Approved, termsafe.Unmarshal)
		if err != nil {
			return hold(tApvFingerprint)
		}
		copies = append(copies, approval.CopyRow{Seq: o.ApprovalSeq, Kind: string(o.Kind), Place: placeOf(o), Copy: c})
	}
	if fp, err := approval.Fingerprint(rec.Account, approval.FPRows(copies)); err != nil || fp != rec.Fingerprint || len(rec.Ops) != rec.OpCount {
		return hold(tApvFingerprint)
	}
	if revoked, err := s.Key.Revoked(approval.EntryID(op.ApprovalID, op.ApprovalSeq)); err != nil {
		return hold(tApvNoKey, err.Error())
	} else if revoked {
		return hold(tApvRevoked)
	}
	ok, err := s.Key.Verify(approval.SignedMessage(approval.Signed{ApprovalID: op.ApprovalID, Seq: op.ApprovalSeq, OutboxID: op.ID,
		Kind: string(op.Kind), Place: placeOf(op), Approved: op.Approved, Fingerprint: rec.Fingerprint,
		ApprovedBy: rec.ApprovedBy, ApprovedAt: rec.ApprovedAt}), op.Signature)
	if err != nil {
		return hold(tApvNoKey, err.Error())
	}
	if !ok || !approval.ApprovedBy(rec.ApprovedBy).Valid() {
		return hold(tApvSignature)
	}
	c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal)
	if err != nil || !approval.SameAsApproved(c, op.TaskGID, op.Payload, op.Base, s.realOf(ctx)) {
		return hold(tApvEntryChanged)
	}
	if !withAsana {
		return true, nil
	}
	if _, has := approvalReaders[op.Kind]; !has || localgid.IsLocal(op.TaskGID) {
		return true, nil // the conflict check compares Asana with the before approved (the base)
	}
	now, _, err := s.readBefore(ctx, op)
	switch {
	case err == nil:
	case isNetworkError(err) || isRateLimited(err) || model.IsUnauthorized(err):
		return false, err // offline or logged out: it waits, unchanged
	case isNotFound(err):
		if err := s.dropGone(ctx, op, err, drops); err != nil {
			return false, err
		}
		return false, s.Store.FailApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvGoneAsana, err.Error()))
	case isRejected(err):
		if ferr := s.Store.MarkOpFailed(ctx, op.ID, err); ferr != nil {
			return false, ferr
		}
		res.Failed++
		return false, s.Store.FailApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvRefused, err.Error()))
	default: // a 5xx: it waits for the next push
		return false, nil
	}
	// Asana has what it sets already (sent, the answer lost: the push queued it again):
	// sending it again, as approved, changes nothing and settles it
	if alreadyAfter(op, now) {
		return true, nil
	}
	if k := beforeChanged(op, c.Base, now); k != "" {
		return hold(tApvAsanaChanged, k)
	}
	return true, nil
}

// placeOf is an entry's place as its approval's fingerprint has it.
func placeOf(op outbox.Op) string {
	if op.Place == "" {
		return "asana" // the outbox's place column (store's placeColumn)
	}
	return op.Place
}

// realOf gives the gid a local gid became in Asana ("" when it did not): what the push
// put in place of the local gids an entry named once they were created.
func (s *Pusher) realOf(ctx context.Context) func(string) string {
	return func(g string) string {
		if !localgid.IsLocal(g) {
			return ""
		}
		for _, f := range []func(context.Context, string) (string, error){s.Store.RealGID, s.Store.RealSectionGID, s.Store.RealTagGID} {
			if r, err := f(ctx, g); err == nil && r != "" && r != g {
				return r
			}
		}
		return ""
	}
}

// isApprovalStop reports whether err, the outcome of sending an approval's entry, would
// make the push rewrite what it sends and send it again (design-send.md 1.2): the
// approval is held instead.
func isApprovalStop(err error) (string, bool) {
	var held *approvalHeld
	var ct *customTypeWithdrawn
	var ms *milestoneWithdrawn
	var so *startOnWithdrawn
	var fw fieldWaits
	var fb *fieldBeforeChanged
	switch {
	case errors.As(err, &held):
		return held.reason, true
	case errors.As(err, &ct), errors.As(err, &ms), errors.As(err, &so), errors.As(err, &fb):
		return kept(tApvPartly, err.Error()), true
	case errors.As(err, &fw):
		return "", false // not sent: compared with Asana again on the next push
	}
	return "", false
}

// afterApprovedSend is what follows the send of an approval's entry op that gave out and
// err: a conflict holds the approval (Asana's value is not the before approved), a refusal
// fails it, and an entry Asana now has is revoked and read back.
func (s *Pusher) afterApprovedSend(ctx context.Context, op outbox.Op, out outcome, err error) error {
	wctx := context.WithoutCancel(ctx)
	switch {
	case err == nil && out == conflicted:
		return s.holdApproval(ctx, op, kept(tApvConflict))
	case err != nil && isNotFound(err):
		return s.Store.FailApproval(wctx, op.ApprovalID, kept(tApvGoneAsana, err.Error()))
	case err != nil && isRejected(err):
		return s.Store.FailApproval(wctx, op.ApprovalID, kept(tApvRefused, err.Error()))
	}
	now, gerr := s.Store.GetOp(wctx, op.ID)
	if gerr != nil || now.State != outbox.StateSent {
		return nil
	}
	if s.Key != nil {
		_ = s.Key.Revoke(approval.EntryID(op.ApprovalID, op.ApprovalSeq)) // the entry's state (sent) keeps it from being sent too
	}
	if r := s.readBack(ctx, *now); r != nil {
		return s.Store.RecordApprovalResult(wctx, op.ApprovalID, *r)
	}
	return nil
}

// settleApprovals decides the approvals sending once a pass ended (store.SettleApprovals)
// and revokes those done.
func (s *Pusher) settleApprovals(ctx context.Context) error {
	done, err := s.Store.SettleApprovals(context.WithoutCancel(ctx), s.clock())
	if err != nil {
		return err
	}
	if s.Key != nil {
		for _, id := range done {
			_ = s.Key.Revoke(id) // its entries were removed with it
		}
	}
	return nil
}
