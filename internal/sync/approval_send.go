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

// ApprovalKey is the approvals' key (*approvalkey.Key).
type ApprovalKey = approval.Key

// (what the check of the approval itself says is approval.Check.Judge's, as for GitHub)
var (
	tApvAsanaChanged = i18n.New("承認した後に、Asana の「%s」が変わりました", "%s changed in Asana after it was approved")
	tApvConflict     = i18n.New("承認した後に、Asana の値が変わりました", "Asana's values changed after it was approved")
	tApvPartly       = i18n.New("Asana が一部を受け付けません: %s", "Asana does not take part of it: %s")
	tApvFileChanged  = i18n.New("承認した後に、添付のファイルが変わりました", "the attached file changed after it was approved")
	tApvGoneAsana    = i18n.New("Asana に対象がありません: %s", "what it changes is not in Asana: %s")
	tApvRefused      = i18n.New("Asana が断りました: %s", "Asana refused it: %s")
)

// approvalHeld is an error that stops the approval of the entry sent: what was sent
// would not be what was approved (a file changed). A part Asana does not take is a
// withdrawal; this is not one, as there is nothing to take out of the entry.
type approvalHeld struct{ reason string }

func (e *approvalHeld) Error() string { return e.reason }

// holdApproval holds the approval of op with reason (its entries not sent wait again).
func (s *Pusher) holdApproval(ctx context.Context, op outbox.Op, reason string) error {
	return s.Store.HoldApproval(context.WithoutCancel(ctx), op.ApprovalID, termsafe.String(reason))
}

// failApproval fails the approval of op with reason (its entries not sent wait again).
func (s *Pusher) failApproval(ctx context.Context, op outbox.Op, reason string) error {
	return s.Store.FailApproval(context.WithoutCancel(ctx), op.ApprovalID, termsafe.String(reason))
}

// checkApproved checks entry op of an approval before it is sent (design-send.md 1.1):
// send is false when it is not to be sent now (its approval was held or failed, or Asana
// could not be read: it waits). An error stops the push (offline, logged out, the store).
// withAsana is false for an entry that may have reached Asana already (verify): Asana's
// values are no longer the before then, and the check of what was sent finds it.
func (s *Pusher) checkApproved(ctx context.Context, op outbox.Op, withAsana bool, res *PushResult, drops *dropState) (send bool, err error) {
	rec, err := s.Store.GetApprovalRecord(ctx, op.ApprovalID)
	if errors.Is(err, readmodel.ErrNotFound) {
		res.Failed++
		return false, s.Store.MarkOpFailed(ctx, op.ID, approval.ErrNoRecord)
	}
	if err != nil {
		return false, err
	}
	me, err := s.Store.SyncedMeGID(ctx)
	if err != nil {
		return false, err
	}
	check := approval.Check{Key: s.Key, Now: s.clock(), Me: me, Unmarshal: termsafe.Unmarshal, Real: s.realOf(ctx)}
	switch verdict, why := check.Judge(rec.Checked(), op); verdict {
	case approval.VerdictSend:
	case approval.VerdictFail:
		return false, s.failApproval(ctx, op, why)
	default:
		return false, s.holdApproval(ctx, op, why)
	}
	c, _ := approval.ParseApproved(op.Approved, termsafe.Unmarshal) // (checked above)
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
		return false, s.failApproval(ctx, op, kept(tApvGoneAsana, err.Error()))
	case isRejected(err):
		if ferr := s.Store.MarkOpFailed(ctx, op.ID, err); ferr != nil {
			return false, ferr
		}
		res.Failed++
		return false, s.failApproval(ctx, op, kept(tApvRefused, err.Error()))
	default: // a 5xx: it waits for the next push
		return false, nil
	}
	// Asana has what it sets already (sent, the answer lost: the push queued it again):
	// sending it again, as approved, changes nothing and settles it
	if alreadyAfter(op, now) {
		return true, nil
	}
	if k := beforeChanged(op, c.Base, now); k != "" {
		return false, s.holdApproval(ctx, op, kept(tApvAsanaChanged, k))
	}
	return true, nil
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

// afterApprovedSend is what follows the send of an approval's entry op that gave out and
// err: a conflict holds the approval (Asana's value is not the before approved), a refusal
// fails it, and an entry Asana now has is revoked and read back.
func (s *Pusher) afterApprovedSend(ctx context.Context, op outbox.Op, out outcome, err error) error {
	wctx := context.WithoutCancel(ctx)
	switch {
	case err == nil && out == conflicted:
		return s.holdApproval(ctx, op, kept(tApvConflict))
	case err != nil && isNotFound(err):
		return s.failApproval(ctx, op, kept(tApvGoneAsana, err.Error()))
	case err != nil && isRejected(err):
		return s.failApproval(ctx, op, kept(tApvRefused, err.Error()))
	}
	now, gerr := s.Store.GetOp(wctx, op.ID)
	if gerr != nil || now.State != outbox.StateSent {
		return nil
	}
	approval.RevokeEntry(s.Key, op)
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
	approval.RevokeDone(s.Key, done)
	return nil
}
