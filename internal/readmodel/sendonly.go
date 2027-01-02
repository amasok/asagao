package readmodel

import (
	"slices"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// SendState is what became of one change of a send of some changes alone (Issue #331).
type SendState string

const (
	SendSent     SendState = "sent"
	SendConflict SendState = "conflict"
	SendFailed   SendState = "failed"
	// SendWaiting: not sent, and pending still (offline, after a change that did not
	// arrive, being checked in Asana, …).
	SendWaiting SendState = "waiting"
	// SendHeld: it waits for the user: its approval is held, or GitHub's changes are
	// (PushResult.Held).
	SendHeld SendState = "held"
	// SendDiscarded: dropped without being sent, with why (Discards).
	SendDiscarded SendState = "discarded"
	// SendGone: no longer in the outbox when the send began: another process sent it or
	// dropped it.
	SendGone SendState = "gone"
)

// SentOp is one change of such a send: a chosen one, or one needed before it.
type SentOp struct {
	Op    outbox.Op
	State SendState
	// Reason is the change's last error (kept with it, in the language of then; "" none).
	Reason string
	// Discards are what was dropped of the change: all of it (SendDiscarded), or the part
	// Asana did not take of one that arrived.
	Discards []Discard
}

// SendOnly is what a send of some changes alone did.
type SendOnly struct {
	// PushResult counts every change it sent, those queued while it was sending too.
	PushResult
	// Ops are the changes chosen and those needed first, in the order they are sent.
	Ops []SentOp
	// Blocked and Sending are why nothing was sent (outbox.Needed).
	Blocked, Sending []outbox.Op
}

// SendRecord is what a send saw of each change, by its outbox id.
type SendRecord struct {
	Sent     map[int64]bool
	Discards map[int64][]Discard
}

// NewSendRecord is an empty record.
func NewSendRecord() SendRecord {
	return SendRecord{Sent: map[int64]bool{}, Discards: map[int64][]Discard{}}
}

// DiscardOf is the one of ds that says what became of change op: the last of its own kind
// and task, else the last that is not about what the desk could not hold of a refused task
// (Discard.NotKept, recorded after the others: Issue #472), else the last.
func DiscardOf(op outbox.Op, ds []Discard) (Discard, bool) {
	for _, is := range []func(Discard) bool{
		func(d Discard) bool { return d.Kind == op.Kind && d.TaskGID == op.TaskGID },
		func(d Discard) bool { return !d.NotKept() },
		func(Discard) bool { return true },
	} {
		for _, d := range slices.Backward(ds) {
			if is(d) {
				return d, true
			}
		}
	}
	return Discard{}, false
}

// Settle is what became of each of ops, and of the chosen ids that are not among them:
// left are the changes not in their place yet after the send, all are the ones it dropped.
// A change is sent only when the send saw it arrive and nothing of it is left: one that is
// gone may have been dropped.
func (r SendRecord) Settle(ops []outbox.Op, ids []int64, left []outbox.Op, all []Discard) []SentOp {
	var out []SentOp
	at := map[int64]outbox.Op{}
	for _, op := range left {
		at[op.ID] = op
	}
	settle := func(op outbox.Op) SentOp {
		s := SentOp{Op: op, Discards: r.Discards[op.ID]}
		now, still := at[op.ID]
		switch {
		case !still && r.Sent[op.ID]:
			s.State = SendSent
			return s
		case !still:
			s.State = SendDiscarded
			if len(s.Discards) == 0 && op.TaskGID != "" { // it went with another change (its task was gone)
				ofTask := slices.DeleteFunc(slices.Clone(all), func(d Discard) bool { return d.TaskGID != op.TaskGID })
				if d, ok := DiscardOf(op, ofTask); ok {
					s.Discards = []Discard{d}
				}
			}
			return s
		}
		s.Reason = now.LastError
		switch now.State {
		case outbox.StateConflict:
			s.State = SendConflict
		case outbox.StateFailed:
			s.State = SendFailed
		case outbox.StateAwaitingApproval:
			s.State = SendHeld
		default:
			s.State = SendWaiting
		}
		return s
	}
	for _, op := range ops {
		out = append(out, settle(op))
	}
	for _, id := range ids {
		if slices.ContainsFunc(ops, func(op outbox.Op) bool { return op.ID == id }) {
			continue
		}
		if now, ok := at[id]; ok { // no longer pending when the send began
			out = append(out, settle(now))
		} else {
			out = append(out, SentOp{Op: outbox.Op{ID: id}, State: SendGone})
		}
	}
	return out
}
