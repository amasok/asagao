package sync

import (
	"context"
	"errors"
	"slices"

	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending some entries of the outbox alone (Issue #331,
// openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md 3 章).

// aloneKey marks a push of chosen entries: one that would take others along does not.
type aloneKey struct{}

func sendsAlone(ctx context.Context) bool { return ctx.Value(aloneKey{}) != nil }

// PushOnly sends the pending entries ids and what they need first (outbox.Needs), and no
// other: as Push does (its lock, account check, conflict checks and verification), but one
// at a time. What is needed is decided under the lock, from the outbox of then. When an
// entry needed first is one that must arrive (outbox.MustArrive) and does not, what is left
// is not sent. While it sends, the entries queued meanwhile are sent too, with what they
// need (their process was told this one sends them).
func (s *Pusher) PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error) {
	var out readmodel.SendOnly
	err := s.locked(context.WithValue(ctx, aloneKey{}, true), &out.PushResult, func(ctx context.Context) error {
		return s.pushOnlyLocked(ctx, ids, &out)
	})
	return out, err
}

func (s *Pusher) pushOnlyLocked(ctx context.Context, ids []int64, out *readmodel.SendOnly) (err error) {
	res := &out.PushResult
	o := onlyPass{s: s, res: res, drops: &dropState{res: res}, verified: map[int64]bool{}, tried: map[int64]outbox.Op{}, rec: readmodel.NewSendRecord()}
	var needed outbox.Needed
	defer func() {
		after := context.WithoutCancel(ctx) // (what was sent before it stopped counts)
		serr := s.settleApprovals(after)
		left, lerr := s.unsentAsanaOps(after)
		if lerr == nil && !needed.Stopped() {
			out.Ops = o.rec.Settle(needed.Send, ids, left, res.Discarded)
		}
		res.Remaining, _, _, _ = s.Store.AsanaOutboxCounts(after)
		if err == nil {
			err = errors.Join(serr, lerr)
		}
	}()
	if err := s.beforePass(ctx); err != nil {
		return err
	}
	ops, err := s.unsentAsanaOps(ctx)
	if err != nil {
		return err
	}
	needed = outbox.Needs(ops, ids)
	if needed.Stopped() {
		out.Blocked, out.Sending = needed.Blocked, needed.Sending
		return nil
	}
	var last int64
	for _, op := range ops {
		last = max(last, op.ID)
	}
	if err := o.send(ctx, needed.Send); err != nil {
		return err
	}
	return o.catchUp(ctx, last)
}

// unsentAsanaOps are Asana's entries of the outbox that are not in Asana, whatever their
// state.
func (s *Pusher) unsentAsanaOps(ctx context.Context) ([]outbox.Op, error) {
	ops, err := s.Store.UnsentOps(ctx)
	return slices.DeleteFunc(ops, func(op outbox.Op) bool { return op.SentTo() != localgid.PlaceAsana }), err
}

// onlyPass is one PushOnly's sending.
type onlyPass struct {
	s        *Pusher
	res      *PushResult
	drops    *dropState
	verified map[int64]bool
	tried    map[int64]outbox.Op // the entries handled, as they were before
	rec      readmodel.SendRecord
}

// send sends plan in its order, up to the first entry that needs one that must arrive and
// did not.
func (o *onlyPass) send(ctx context.Context, plan []outbox.Op) error {
	for _, op := range plan {
		if _, done := o.tried[op.ID]; done {
			continue
		}
		if o.missesOne(op) {
			return nil
		}
		o.tried[op.ID] = op
		sentBefore, dropsBefore := o.res.Sent, len(o.res.Discarded)
		readOnly := o.res.InboxReadOnly
		o.res.InboxReadOnly = false
		err := o.s.pushEntry(ctx, op, 0, o.verified, o.res, o.drops)
		if o.res.InboxReadOnly { // (no record of it is kept: every one queued is dropped at once)
			o.rec.Discards[op.ID] = []readmodel.Discard{{Kind: op.Kind, TaskGID: op.TaskGID, TaskName: op.TaskName,
				Reason: readmodel.InboxReadOnlyMessage(i18n.Default(), nil), Payload: op.Payload}}
		}
		o.res.InboxReadOnly = o.res.InboxReadOnly || readOnly
		arrived := o.res.Sent > sentBefore
		if ds := o.res.Discarded[dropsBefore:]; len(ds) > 0 {
			o.rec.Discards[op.ID] = slices.Clone(ds)
		}
		if err != nil {
			o.rec.Sent[op.ID] = arrived
			return err
		}
		if arrived { // and nothing of it is left (a create's move)
			now, err := o.s.Store.GetOp(ctx, op.ID)
			switch {
			case errors.Is(err, readmodel.ErrNotFound):
				o.rec.Sent[op.ID] = true
			case err != nil:
				return err
			default:
				o.rec.Sent[op.ID] = now.State == outbox.StateSent
			}
		}
	}
	return nil
}

// missesOne reports whether op needs an entry handled before that must arrive and did not.
func (o *onlyPass) missesOne(op outbox.Op) bool {
	for id, e := range o.tried {
		if !o.rec.Sent[id] && outbox.MustArrive(e.Kind) && outbox.NeedsFirst(op, e) {
			return true
		}
	}
	return false
}

// catchUp sends the entries queued after last, each with what it needs.
func (o *onlyPass) catchUp(ctx context.Context, last int64) error {
	ops, err := o.s.unsentAsanaOps(ctx)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.ID <= last || op.State != outbox.StatePending {
			continue
		}
		now, err := o.s.unsentAsanaOps(ctx) // (as the ones sent before it left it)
		if err != nil {
			return err
		}
		if needed := outbox.Needs(now, []int64{op.ID}); !needed.Stopped() {
			if err := o.send(ctx, needed.Send); err != nil {
				return err
			}
		}
	}
	return nil
}
