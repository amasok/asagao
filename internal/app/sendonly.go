package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Sending some unsent changes alone, with what must go before them (Issue #331,
// openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md), for the TUI and the CLI.

// OnlyPusher sends some pending changes of its place, and what they need first, alone.
type OnlyPusher interface {
	PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error)
}

// SendPlan is what sending some changes alone comes to, as the outbox is now.
type SendPlan struct {
	// Chosen are the changes to send, and First those that must go before them.
	Chosen, First []outbox.Op
	// Blocked must go before them but wait for the user (in conflict, failed, awaiting
	// approval), Sending are being sent now: while there are any, nothing is sent.
	Blocked, Sending []outbox.Op
	// Left is how many other changes the next sync sends.
	Left int

	order []outbox.Op // Chosen and First, in the order they are sent
}

// PlanSend is the plan of sending the changes ids of ops alone: ops are the changes that
// are not in their place yet, whatever their state (Outbox.Unsent).
func PlanSend(ops []outbox.Op, ids []int64) SendPlan {
	n := outbox.Needs(ops, ids)
	p := SendPlan{Blocked: n.Blocked, Sending: n.Sending, order: n.Send}
	for _, op := range n.Send {
		if slices.Contains(ids, op.ID) {
			p.Chosen = append(p.Chosen, op)
		} else {
			p.First = append(p.First, op)
		}
	}
	p.Left = pendingOps(ops) - len(n.Send)
	return p
}

// Order are the changes to send, chosen and needed first, in the order they are sent.
func (p SendPlan) Order() []outbox.Op { return p.order }

func pendingOps(ops []outbox.Op) (n int) {
	for _, op := range ops {
		if op.State == outbox.StatePending {
			n++
		}
	}
	return n
}

// Unsent are the changes that are not in their place yet, whatever their state, the
// approvals' too, as they are shown (outbox.ShownOp).
func (o *Outbox) Unsent(ctx context.Context) ([]outbox.Op, error) {
	ops, err := o.Store.UnsentOps(ctx)
	for i := range ops {
		ops[i] = outbox.ShownOp(ops[i])
	}
	return ops, err
}

// NotSendableError refuses to send change ID alone: it is not in the outbox (Op nil), or
// not waiting to be sent.
type NotSendableError struct {
	ID int64
	Op *outbox.Op
}

func (e *NotSendableError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NotSendableError) Localize(l i18n.Lang) string {
	switch {
	case e.Op == nil:
		return tSendNoSuch.F(l, e.ID)
	case e.Op.State == outbox.StateConflict || e.Op.State == outbox.StateFailed:
		return tSendResolve.F(l, e.ID, format.OpLabel(l, *e.Op))
	}
	return tSendNotNow.F(l, e.ID, format.OpLabel(l, *e.Op))
}

// PlanSend is the plan of sending the changes ids alone, or a NotSendableError.
func (o *Outbox) PlanSend(ctx context.Context, ids []int64) (SendPlan, error) {
	ops, err := o.Unsent(ctx)
	if err != nil {
		return SendPlan{}, err
	}
	for _, id := range ids {
		i := opAt(ops, id)
		if i < 0 {
			return SendPlan{}, &NotSendableError{ID: id}
		}
		if ops[i].State != outbox.StatePending || ops[i].Verify {
			return SendPlan{}, &NotSendableError{ID: id, Op: &ops[i]}
		}
	}
	return PlanSend(ops, ids), nil
}

func opAt(ops []outbox.Op, id int64) int {
	return slices.IndexFunc(ops, func(op outbox.Op) bool { return op.ID == id })
}

// notSent are the changes of ids that cannot be sent any more, as they are in ops: gone
// (a sync sent them meanwhile), in conflict, being checked, …; and the others.
func notSent(ops []outbox.Op, ids, requeued []int64) (left []SentChange, send []int64) {
	for _, id := range slices.Concat(ids, requeued) {
		c := SentChange{SentOp: readmodel.SentOp{Op: outbox.Op{ID: id}, State: readmodel.SendGone}, Chosen: true, push: &PushReport{}}
		if i := opAt(ops, id); i >= 0 {
			op := ops[i]
			if op.State == outbox.StatePending && (!op.Verify || slices.Contains(requeued, id)) {
				send = append(send, id)
				continue
			}
			c.Op, c.label = op, true
			switch op.State {
			case outbox.StateConflict:
				c.State = readmodel.SendConflict
			case outbox.StateFailed:
				c.State, c.Reason = readmodel.SendFailed, op.LastError
			case outbox.StateAwaitingApproval:
				c.State = readmodel.SendHeld
			default:
				c.State = readmodel.SendWaiting
			}
		}
		left = append(left, c)
	}
	return left, send
}

// SentChange is what became of one change of a SendReport.
type SentChange struct {
	readmodel.SentOp
	Chosen bool
	push   *PushReport // of its place
	label  bool        // it was as its label says before the send, which left it out
}

// SendReport is what sending some changes alone did.
type SendReport struct {
	// Plan is what was to be sent. With Blocked or Sending, nothing was.
	Plan SendPlan
	// Changes are the chosen changes and those needed first, in the order they are sent.
	Changes []SentChange
	// Left is how many changes the next sync still sends.
	Left int
	// Asana and GitHub are the pushes to each place (nil: nothing was for it).
	Asana, GitHub *PushReport

	viaGH bool
}

// The bounds of a send of some changes: DefaultPushTimeout, and this more for each.
const sendOnlyEach = 3 * time.Second

// onlyPush is a Pusher that sends the changes ids alone, keeping what became of them.
type onlyPush struct {
	OnlyPusher
	ids []int64
	got readmodel.SendOnly
	ran bool
}

func (p *onlyPush) Push(ctx context.Context) (readmodel.PushResult, error) {
	var err error
	p.got, err = p.PushOnly(ctx, p.ids)
	p.ran = true
	return p.got.PushResult, err
}

// SendOnly sends the changes ids alone, with what must go before them, each to its place
// (by pushers: Remote.Pusher). What each needs is decided again by the push, under its
// lock. Not getting there is reported, not an error. A place that fails stops nothing of
// the other. requeued are changes the user just put back in the queue (a conflict settled, a
// failure sent again), chosen too: GitHub's may have to be looked for there first. A change
// that cannot be sent any more (a sync sent it meanwhile) is reported so, and stops none of
// the others: PlanSend refuses it.
func (o *Outbox) SendOnly(ctx context.Context, ids, requeued []int64, now PushNow, pushers func(context.Context, gid.Place) (Pusher, error)) (SendReport, error) {
	ops, err := o.Unsent(ctx)
	if err != nil {
		return SendReport{}, err
	}
	left, ids := notSent(ops, ids, requeued)
	plan := PlanSend(ops, ids)
	r := SendReport{Plan: plan, Changes: left, Left: plan.Left + len(plan.order), viaGH: o.GitHubViaGH}
	if len(plan.Blocked) > 0 {
		return r, nil
	}
	// The push says so if one is still being sent: it takes the lock, and what a process that
	// died left sending goes on.
	r.Plan.Sending = nil
	now.Timeout = DefaultPushTimeout + time.Duration(len(plan.order))*sendOnlyEach
	for _, place := range []gid.Place{gid.PlaceAsana, gid.PlaceGitHub} {
		var chosen []int64
		var order []outbox.Op
		for _, op := range plan.order {
			if (op.SentTo() == gid.PlaceGitHub) != (place == gid.PlaceGitHub) {
				continue
			}
			order = append(order, op)
			if slices.Contains(ids, op.ID) {
				chosen = append(chosen, op.ID)
			}
		}
		if len(chosen) == 0 {
			continue
		}
		only := &onlyPush{ids: chosen}
		rep := now.Run(ctx, func(ctx context.Context) (Pusher, error) {
			p, err := pushers(ctx, place)
			if err != nil {
				return nil, err
			}
			op, ok := p.(OnlyPusher)
			if !ok {
				return nil, fmt.Errorf("%T cannot send some changes alone", p)
			}
			only.OnlyPusher = op
			return only, nil
		}, PushTarget{})
		if place == gid.PlaceGitHub {
			r.GitHub = &rep
		} else {
			r.Asana = &rep
		}
		r.Plan.Blocked = append(r.Plan.Blocked, only.got.Blocked...)
		r.Plan.Sending = append(r.Plan.Sending, only.got.Sending...)
		got := only.got.Ops
		if len(got) == 0 { // it did not begin
			for _, op := range order {
				got = append(got, readmodel.SentOp{Op: op, State: readmodel.SendWaiting})
			}
		}
		for _, s := range got {
			if s.State == readmodel.SendWaiting && rep.Result != nil && rep.Result.Held != "" {
				s.State = readmodel.SendHeld
			}
			if i := slices.IndexFunc(plan.order, func(op outbox.Op) bool { return op.ID == s.Op.ID }); i >= 0 {
				s.Op = plan.order[i] // (as it is shown; one gone has only its id)
			} else {
				s.Op = outbox.ShownOp(s.Op)
			}
			r.Changes = append(r.Changes, SentChange{SentOp: s, Chosen: slices.Contains(ids, s.Op.ID), push: &rep})
		}
	}
	if ops, err := o.Store.UnsentOps(context.WithoutCancel(ctx)); err == nil {
		r.Left = pendingOps(ops)
	}
	return r, nil
}

// AllSent reports whether every chosen change arrived.
func (r SendReport) AllSent() bool {
	n := 0
	for _, c := range r.Changes {
		if c.Chosen {
			n++
			if c.State != readmodel.SendSent {
				return false
			}
		}
	}
	return n > 0
}

// Told are the ids of the dropped changes Why tells, one for each change: the others the
// send dropped (e.g. what the desk could not hold of a refused task, Issue #472) are still
// to be announced.
func (r SendReport) Told() []int64 {
	var ids []int64
	for _, c := range r.Changes {
		if d, ok := readmodel.DiscardOf(c.Op, c.Discards); ok && d.ID != 0 {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// Why says in l why change c did not arrive, or what of it did not ("": it did, whole).
func (r SendReport) Why(l i18n.Lang, c SentChange) string {
	if d, ok := readmodel.DiscardOf(c.Op, c.Discards); ok {
		return format.DiscardWhy(l, d)
	}
	if c.label && c.Reason == "" {
		return format.OpLabel(l, c.Op)
	}
	switch c.State {
	case readmodel.SendSent:
		return ""
	case readmodel.SendGone:
		return tSendGone.In(l)
	case readmodel.SendDiscarded:
		return tSendDropped.In(l)
	case readmodel.SendConflict:
		return tSendConflict.F(l, wherePlace(c.Op))
	case readmodel.SendHeld:
		if res := c.push.Result; res != nil && res.Held != "" {
			return readmodel.GitHubHeldMessage(l, res.Held, res.HeldUntil, r.viaGH)
		}
		return tSendApproval.In(l)
	}
	if c.State == readmodel.SendWaiting {
		switch rep := c.push; {
		case rep.Outcome == PushBusy:
			return tSendBusy.In(l)
		case rep.LoginHelp != "":
			return rep.LoginHelp
		case rep.Err != nil:
			return termsafe.String(format.OneLineValue(i18n.Message(l, rep.Err)))
		}
	}
	if c.Reason != "" {
		return termsafe.String(format.OneLineValue(c.Reason))
	}
	return tSendWaits.In(l)
}

func wherePlace(op outbox.Op) string {
	if op.SentTo() == gid.PlaceGitHub {
		return format.WhereGitHub
	}
	return format.WhereAsana
}

// Stopped says in l why nothing is sent as p is ("": it can be).
func (p SendPlan) Stopped(l i18n.Lang) string {
	switch {
	case len(p.Blocked) > 0:
		op := p.Blocked[0]
		t := tSendFirstResolve
		if op.State == outbox.StateAwaitingApproval {
			t = tSendFirstApprove
		}
		return t.F(l, format.DescribeOp(l, outbox.ShownOp(op)))
	case len(p.Sending) > 0:
		return tSendFirstSending.F(l, format.DescribeOp(l, outbox.ShownOp(p.Sending[0])))
	}
	return ""
}

// Summary says in l, on one line, what the send did (design-331.md 4 章): that a change was
// sent only when it arrived.
func (r SendReport) Summary(l i18n.Lang) string {
	anySent := slices.ContainsFunc(r.Changes, func(c SentChange) bool { return c.State == readmodel.SendSent })
	if s := r.Plan.Stopped(l); s != "" && !anySent { // (the other place's may have gone)
		return s
	}
	var chosen, sent, dropped, gone, first int
	why, part := "", ""
	for _, c := range r.Changes {
		arrived := c.State == readmodel.SendSent
		switch {
		case c.Chosen:
			chosen++
			if arrived {
				sent++
			}
			switch c.State {
			case readmodel.SendDiscarded:
				dropped++
			case readmodel.SendGone:
				gone++
			}
		case arrived:
			first++
		}
		switch {
		case arrived && part == "":
			part = r.Why(l, c)
		case !arrived && why == "" && c.Chosen:
			why = r.Why(l, c)
		case !arrived && why == "" && outbox.MustArrive(c.Op.Kind): // (what stopped the rest)
			why = tSendFirstNot.F(l, format.DescribeOp(l, c.Op), r.Why(l, c))
		}
	}
	var s string
	switch {
	case chosen > 0 && sent == chosen:
		if s = tSendDone.N(l, sent, sent); first > 0 {
			s = tSendDoneFirst.F(l, sent, first)
		}
		if part != "" {
			s = tSendPart.F(l, s, part)
		}
		if r.Left > 0 {
			s = tSendLeft.F(l, s, r.Left)
		}
		return s
	case sent > 0:
		s = tSendSome.F(l, chosen, sent, why)
	case gone > 0 && gone == chosen:
		s = tSendAllGone.In(l)
	case dropped > 0 && dropped == chosen:
		s = tSendDiscarded.F(l, why)
	case first > 0:
		s = tSendNoneFirst.F(l, first, why)
	default:
		s = tSendNone.F(l, why)
	}
	return s
}
