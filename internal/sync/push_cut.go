package sync

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// An entry whose answer is cut short every time (something between here and Asana breaks
// it) must not keep the others from being sent. The first time the push stops, as for any
// lost connection; the entry keeps tAnswerCut as its note. When its answer is cut again
// with that note still there, the push leaves the entry, and what needs it, for the next
// push, and goes on with the rest.

// answerCut is what becomes of the push when handling op (back in the queue by now) gave
// err: the error to stop with, nil to go on without op.
func (p *entryPass) answerCut(ctx context.Context, op outbox.Op, err error) error {
	if !errors.Is(err, model.ErrAnswerCut) || ctx.Err() != nil {
		return err
	}
	if herr := p.s.Store.HoldOp(context.WithoutCancel(ctx), op.ID, kept(tAnswerCut)); herr != nil {
		return herr
	}
	if !cutBefore(op) {
		return err
	}
	p.drops.left = append(p.drops.left, op)
	return nil
}

// cutBefore reports whether op (as read before it was sent) was left with its answer cut
// short. The note may be in either language.
func cutBefore(op outbox.Op) bool {
	return op.LastError == tAnswerCut.In(i18n.Ja) || op.LastError == tAnswerCut.In(i18n.En)
}

// needsLeft reports whether op needs an entry this push left (answerCut) to arrive first:
// one it depends on or must not overtake (outbox.NeedsFirst), or one of its approval.
func (p *entryPass) needsLeft(op outbox.Op) bool {
	for _, l := range p.drops.left {
		if outbox.NeedsFirst(op, l) || op.ApprovalID != "" && op.ApprovalID == l.ApprovalID {
			return true
		}
	}
	return false
}
