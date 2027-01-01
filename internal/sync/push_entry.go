package sync

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// One entry of a push (Issue #387), in stages: begin takes it to be sent, look looks for
// it in Asana when it may have arrived already, send sends it and records what came of it.

// entryPass is what the entries of one pass share.
type entryPass struct {
	s        *Pusher
	res      *PushResult
	drops    *dropState
	verified map[int64]bool // looked for in Asana during this push (at most once each)
}

// next is what follows a stage of an entry.
type next int

const (
	nextDone  next = iota // nothing more now: what is left of it waits for the next push
	nextAgain             // from the start, once more
	nextSend              // the next stage
)

// maxStepsPerEntry bounds how often Push handles one entry, whatever happens: send, check +
// send again, the follow-up move of a create, and that move's retry. What is left over
// waits for the next push.
const maxStepsPerEntry = 4

// entry handles one entry (snapshot as listed when the pass began), from step first on (a
// step already taken by pushBatch counts). An error stops the push.
func (p *entryPass) entry(ctx context.Context, snapshot outbox.Op, first int) error {
	for step := first; step < maxStepsPerEntry; step++ {
		op, n, err := p.begin(ctx, snapshot.ID)
		if err != nil && op != nil {
			return p.answerCut(ctx, *op, err)
		}
		if err != nil || n == nextDone {
			return err
		}
		if n == nextAgain {
			continue
		}
		follow := op.Kind != snapshot.Kind
		if n, err = p.look(ctx, *op, follow); err == nil && n == nextSend {
			n, err = p.send(ctx, *op, follow)
		}
		if err != nil || n == nextDone {
			return p.answerCut(ctx, *op, err)
		}
	}
	return nil
}

// begin reads entry id, checks that it can be sent now, and marks it as being sent. The
// order of the checks matters (each says why). With an error of a check that asked Asana,
// the entry (still queued) is returned too.
func (p *entryPass) begin(ctx context.Context, id int64) (*outbox.Op, next, error) {
	s := p.s
	if err := ctx.Err(); err != nil {
		return nil, nextDone, err
	}
	// Re-read: sending an earlier entry may have rewritten this one (a create replaces
	// the local gid that later comments/updates refer to).
	op, err := s.Store.GetOp(ctx, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return nil, nextDone, nil
	}
	if err != nil {
		return nil, nextDone, err
	}
	if op.State != outbox.StatePending || (op.Verify && p.verified[op.ID]) {
		return nil, nextDone, nil // sent again during this push already: verify on the next one
	}
	if held, err := s.holdUnreadable(ctx, *op); err != nil || held {
		return nil, nextDone, err
	}
	// An entry naming a gid that is not Asana's (a local-only one, Issue #99; an id of
	// another service, #107) is never sent: the store does not queue one, and one that
	// got in anyway (an older build, a bug) fails here. An entry this build cannot read (a
	// newer one's) is held first, unsent: its text cannot be told from its gids.
	if derr := outbox.CheckAsanaOnly(*op); derr != nil {
		if err := s.Store.MarkOpFailed(ctx, op.ID, derr); err != nil {
			return nil, nextDone, err
		}
		p.res.Failed++
		return nil, nextDone, nil
	}
	if p.needsLeft(*op) {
		p.drops.left = append(p.drops.left, *op) // (and what needs this one waits too)
		return nil, nextDone, nil
	}
	wait, err := s.waitsForCreate(ctx, *op)
	p.res.Discarded = append(p.res.Discarded, s.withdrawn...) // (a delete, instead of waiting)
	s.withdrawn = nil
	if err != nil || wait {
		return op, nextDone, err
	}
	// An entry of an approval is sent only as the user approved it (Issue #246,
	// design-send.md 1.1). The move that follows a create it approved is an entry of
	// its own, outside the approval (store's CompleteCreate).
	if op.ApprovalID != "" {
		if send, err := s.checkApproved(ctx, *op, !op.Verify, p.res, p.drops); err != nil || !send {
			return op, nextDone, err
		}
	}
	if ok, err := s.Store.BeginSend(ctx, op.ID, s.clock()); err != nil || !ok {
		return nil, nextDone, err
	}
	// Read it once more now that it is "sending" (an edit made from now on gets an entry of
	// its own): an edit may have been joined to it since it was read above. What is sent is
	// what was checked, or else nothing, and the entry as it is now is checked from the start.
	// (The entry goes on as read above: a sent_at just set is not when it was first sent.)
	switch now, err := s.Store.GetOp(ctx, op.ID); {
	case errors.Is(err, readmodel.ErrNotFound):
		return nil, nextDone, nil // discarded
	case err != nil:
		return nil, nextDone, errors.Join(err, s.Store.CancelSend(context.WithoutCancel(ctx), op.ID, op.SentAt))
	case now.State != outbox.StateSending:
		return nil, nextDone, nil // its approval was stopped
	case !outbox.SameChange(*op, *now):
		return nil, nextAgain, s.Store.CancelSend(context.WithoutCancel(ctx), op.ID, op.SentAt)
	}
	return op, nextSend, nil
}

// look looks in Asana for what op (marked "sending") would do, when it may have arrived
// already; any other entry goes on to be sent. follow: op is what follows an entry counted
// already (a create's move).
func (p *entryPass) look(ctx context.Context, op outbox.Op, follow bool) (next, error) {
	if !op.Verify {
		return nextSend, nil
	}
	s := p.s
	p.verified[op.ID] = true
	l := lookOf(s.reconcile(ctx, op))
	var again bool
	var err error
	switch l.kind {
	case lookMissing: // send it again
		// Not cleared: its approval was stopped while Asana was asked (or it was dropped): it
		// is not sent, and is checked again once approved again.
		if cleared, err := s.Store.ClearVerify(ctx, op.ID); err != nil || !cleared {
			return nextDone, err
		}
		return nextSend, nil
	case lookFound: // recorded without sending it again
		if !follow {
			p.res.Sent++
		}
		again = l.out == followUp
	case lookFoundPart: // recorded as after sending it
		again, err = p.handleOutcome(ctx, op, l.out, l.err, follow)
	case lookTooEarly: // check again on the next push
		err = s.Store.MarkOpVerify(ctx, op.ID, kept(tWaitingAsana))
	case lookGone:
		err = s.dropGone(ctx, op, l.err, p.drops)
	case lookRefused:
		if err = s.Store.MarkOpFailed(withFailCode(ctx, audit.ReasonRejected), op.ID, i18n.Errorf(tCheckRefused, l.err)); err == nil {
			p.res.Failed++
		}
	case lookLoggedOut, lookUnknown: // keep it for after a new login, or for the next push
		if err := s.Store.MarkOpVerify(context.WithoutCancel(ctx), op.ID, kept(tNotChecked, l.err.Error())); err != nil {
			return nextDone, err
		}
		if l.kind == lookLoggedOut || isNetworkError(l.err) || isRateLimited(l.err) {
			return nextDone, l.err
		}
	default: // lookAmbiguous
		if err = s.Store.MarkOpFailed(withFailCode(ctx, audit.ReasonAmbiguous), op.ID, i18n.Errorf(tAmbiguous)); err == nil {
			p.res.Failed++
		}
	}
	if err != nil {
		return nextDone, err
	}
	if op.ApprovalID != "" { // found in Asana: sent
		if err := s.afterApprovedSend(ctx, op, sent, nil); err != nil {
			return nextDone, err
		}
	}
	return nextIf(again), nil
}

// send sends op (marked "sending") and records what came of it. follow: see look.
func (p *entryPass) send(ctx context.Context, op outbox.Op, follow bool) (next, error) {
	s := p.s
	if err := s.Store.CountAttempt(ctx, op.ID, s.clock()); err != nil {
		return nextDone, err
	}
	op.Attempts++
	var out outcome
	var err error
	if h := handlers[op.Kind]; h.sendAlong != nil && op.ApprovalID == "" {
		var batched int // entries sent along with this one, whatever happened to it
		out, batched, err = h.sendAlong(s, ctx, op)
		p.res.Sent += batched
	} else {
		out, err = s.send(ctx, op)
	}
	again, stop := p.handleOutcome(ctx, op, out, err, follow)
	if stop != nil {
		return nextDone, stop
	}
	if op.ApprovalID != "" && !holdsApproval(err) {
		if err := s.afterApprovedSend(ctx, op, out, err); err != nil {
			return nextDone, err
		}
	}
	return nextIf(again), nil
}

// nextIf is nextAgain or nextDone.
func nextIf(again bool) next {
	if again {
		return nextAgain
	}
	return nextDone
}

// lookKind is what looking for an entry in Asana came to.
type lookKind int

const (
	lookAmbiguous lookKind = iota // several may be it: left to the user (the zero value is not sent)
	lookMissing                   // not in Asana: to be sent
	lookFound                     // Asana has it
	lookFoundPart                 // Asana has it, without its start date (*startOnIgnored, #62)
	lookTooEarly                  // not there, but Asana may not show it yet
	lookGone                      // 404: what it changes was deleted in Asana
	lookLoggedOut                 // 401: the token is rejected
	lookRefused                   // another 4xx, e.g. not ours (403)
	lookUnknown                   // could not be looked for (a 5xx, 429, no answer)
)

// lookResult is lookKind with the outcome of an entry found and the error of one that could
// not be looked for (or was found in part).
type lookResult struct {
	kind lookKind
	out  outcome
	err  error
}

// lookOf is the one place that says what an answer of reconcile means. An entry is missing,
// and sent, only when it says so without an error.
func lookOf(out outcome, m match, err error) lookResult {
	kind := lookAmbiguous
	switch {
	case isNotFound(err):
		kind = lookGone
	case m == matched && errors.As(err, new(*startOnIgnored)):
		kind = lookFoundPart
	case model.IsUnauthorized(err):
		kind = lookLoggedOut
	case isRejected(err):
		kind = lookRefused
	case err != nil:
		kind = lookUnknown
	case m == tooEarly:
		kind = lookTooEarly
	case m == matched:
		kind = lookFound
	case m == notFound:
		kind = lookMissing
	}
	return lookResult{kind: kind, out: out, err: err}
}
