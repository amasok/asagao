package sync

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// withdrawal is what sending an entry gave when a part of it is not to be sent (Asana does
// not take it, or would do something else with it): the part is taken out of the entry and
// the rest sent. Not for an entry of an approval: it is sent as approved or not at all, so
// the approval is held (entryPass.takeOut).
//
// Errors that look alike and are not one, each for a reason its type says: startOnIgnored,
// fieldWaits, approvalHeld. One must not wrap an answer handleOutcome handles before it (no
// answer, a 401, 404 or 429): it would not be taken for a withdrawal there.
type withdrawal interface {
	error
	// approvalReason is why the approval of the entry is held.
	approvalReason() string
	// withdraw takes the part out of op, which is not of an approval, and reports it in the
	// push's result. again: the rest is to be sent right away. Only takeOut calls it.
	withdraw(ctx context.Context, p *entryPass, op outbox.Op) (again bool, err error)
}

// takeOut handles w, what sending op gave. It is the one place that decides between
// rewriting an entry and holding its approval.
func (p *entryPass) takeOut(ctx context.Context, op outbox.Op, w withdrawal) (again bool, err error) {
	if op.ApprovalID != "" {
		return false, p.holdUnsent(ctx, op, w.approvalReason())
	}
	return w.withdraw(ctx, p, op)
}

// holdUnsent puts op (marked "sending", of an approval) back unsent and holds its approval
// with reason; the push goes on.
func (p *entryPass) holdUnsent(ctx context.Context, op outbox.Op, reason string) error {
	if err := p.s.Store.ReleaseNotSent(context.WithoutCancel(ctx), op.ID); err != nil {
		return err
	}
	return p.s.holdApproval(ctx, op, reason)
}

// holdsApproval reports whether err, what sending an approval's entry gave, held the
// approval (handleOutcome): there is nothing more to record of it.
func holdsApproval(err error) bool {
	var w withdrawal
	return errors.As(err, new(*approvalHeld)) || errors.As(err, &w)
}
