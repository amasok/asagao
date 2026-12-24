package ghsync

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending some entries of the outbox alone (Issue #331,
// openspec/changes/archive/2026-12-23-tui-leftovers/design-331.md 3 章): the send is Push's, over a store that shows it the chosen entries
// only, however often it reads them, and that keeps what became of each.

// PushOnly sends GitHub's pending entries ids and what they need first (outbox.Needs,
// decided under the lock), and no other. An issue made is added to its project too.
func (p *Provider) PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error) {
	var out readmodel.SendOnly
	ctx = audit.Internal(ctx) // the push's own rewrites of the outbox are not writes queued
	unlock, err := p.st.TryLockGitHub()
	if errors.Is(err, readmodel.ErrGitHubBusy) {
		out.Busy = true
		return out, readmodel.ErrPushBusy
	}
	if err != nil {
		return out, err
	}
	defer unlock()
	if _, err := p.st.RecoverInterruptedGitHubOps(ctx); err != nil {
		return out, err
	}
	ops, err := p.st.UnsentGitHubOps(ctx)
	if err != nil {
		return out, err
	}
	needed := outbox.Needs(ops, ids)
	if needed.Stopped() {
		out.Blocked, out.Sending = needed.Blocked, needed.Sending
		out.Remaining, err = p.st.GitHubOutboxRemaining(ctx)
		return out, err
	}
	st := &onlyStore{Store: p.st, only: map[int64]int64{}, rec: readmodel.NewSendRecord()}
	for _, op := range needed.Send {
		st.only[op.ID] = op.ID
	}
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	res, err := (&Provider{c: p.c, st: st, cfg: cfg}).push(ctx, true, nil)
	out.PushResult = res
	after := context.WithoutCancel(ctx) // (what was sent before it stopped counts)
	left, lerr := p.st.UnsentGitHubOps(after)
	if lerr == nil {
		out.Ops = st.rec.Settle(needed.Send, ids, st.asChosen(left), res.Discarded)
		out.Remaining, lerr = p.st.GitHubOutboxRemaining(after)
	}
	if err == nil {
		err = lerr
	}
	return out, err
}

// onlyStore is a Store whose pending entries are those of only, for a send of them alone.
type onlyStore struct {
	Store
	// only are the entries the send sees, with the chosen (or needed) one each belongs to:
	// itself, or for the entry that adds an approval's issue to its project, the issue's.
	only map[int64]int64
	rec  readmodel.SendRecord
}

func (o *onlyStore) PendingGitHubOps(ctx context.Context) ([]outbox.Op, error) {
	ops, err := o.Store.PendingGitHubOps(ctx)
	return slices.DeleteFunc(ops, func(op outbox.Op) bool { _, ok := o.only[op.ID]; return !ok }), err
}

// asChosen is left with an entry that goes on with a chosen one under that one's id.
func (o *onlyStore) asChosen(left []outbox.Op) []outbox.Op {
	out := slices.Clone(left)
	for i := range out {
		if id, ok := o.only[out[i].ID]; ok {
			out[i].ID = id
		}
	}
	return out
}

func (o *onlyStore) sent(id int64, err error) error {
	if err == nil {
		o.rec.Sent[o.only[id]] = true
	}
	return err
}

func (o *onlyStore) CompleteGitHubField(ctx context.Context, id int64, now time.Time) error {
	return o.sent(id, o.Store.CompleteGitHubField(ctx, id, now))
}

func (o *onlyStore) SettleGitHubField(ctx context.Context, checked outbox.Op, now time.Time) (bool, error) {
	done, err := o.Store.SettleGitHubField(ctx, checked, now)
	if done {
		err = o.sent(checked.ID, err)
	}
	return done, err
}

func (o *onlyStore) GitHubCommentMade(ctx context.Context, id int64) error {
	return o.sent(id, o.Store.GitHubCommentMade(ctx, id))
}

// GitHubCreateMade: the entry that adds an approval's issue to its project is a new one,
// queued here: the send goes on with it.
func (o *onlyStore) GitHubCreateMade(ctx context.Context, id int64, made ghmodel.Made, now time.Time) error {
	before, err := o.Store.PendingGitHubOps(ctx)
	if err != nil {
		return err
	}
	if err := o.sent(id, o.Store.GitHubCreateMade(ctx, id, made, now)); err != nil {
		return err
	}
	after, err := o.Store.PendingGitHubOps(ctx)
	if err != nil {
		return err
	}
	for _, op := range after {
		p, _ := outbox.BestEffortPayload[outbox.GitHubAddToProject](op)
		if op.Kind == outbox.KindGitHubAddToProject && p.Content == gid.GitHubPrefix+made.ID &&
			!slices.ContainsFunc(before, func(b outbox.Op) bool { return b.ID == op.ID }) {
			o.only[op.ID] = o.only[id]
		}
	}
	return nil
}

func (o *onlyStore) DiscardGitHubGoneOp(ctx context.Context, id int64, reason string, forgetItem bool, now time.Time) (readmodel.Discard, error) {
	d, err := o.Store.DiscardGitHubGoneOp(ctx, id, reason, forgetItem, now)
	if err == nil {
		o.rec.Discards[o.only[id]] = []readmodel.Discard{d}
	}
	return d, err
}
