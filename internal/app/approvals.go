package app

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
)

// The approvals of the agents' writes (Issue #246, openspec/changes/agent-write-approval):
// the agents' entry points (MCP, the CLI) decide at each call whether its writes wait for
// the user's approval (DecideApproval), and seal its approval when it ends (EndApproval).
// The store queues them and keeps the rest away from them.

// ApprovalStore is the approvals of the store.
type ApprovalStore interface {
	SealApproval(ctx context.Context, id string, now time.Time) error
	ApprovalState(ctx context.Context, id string) (state approval.State, fingerprint string, ops int, err error)
	ApprovalCounts(ctx context.Context) (awaiting, held int, err error)
	SealStaleApprovals(ctx context.Context, now time.Time) error
}

// ApprovalCall is what a call of an agent's entry point queued awaiting approval.
type ApprovalCall struct {
	ID          string
	Fingerprint string
	Ops         int
	// Lane is the lane it was queued with ("" for none, Issue #303).
	Lane string
}

// DecideApproval puts in ctx the decision of one call of an agent's entry point, by (its
// writer) with tool: Queue, with a new approval ID and lane (Issue #303: "" for none;
// the entry point checked it), when required (the settings or the entry point's flag
// force), else Off (the lane is kept nowhere). When no ID can be made, no decision is
// put: the store refuses the call's writes (approval.ErrUndecided).
func DecideApproval(ctx context.Context, required bool, by, tool, lane string) context.Context {
	if !required {
		return approval.WithDecision(ctx, approval.Off())
	}
	id, err := approval.NewID(rand.Reader)
	if err != nil {
		return ctx
	}
	return approval.WithDecision(ctx, approval.Queue(id, by, tool).WithLane(lane))
}

// refuseWhenApproving is approval.ErrRequired for a call whose writes wait for approval:
// the agents' outbox tools (resolve, retry, discard) are the user's then (design.md 3.4).
// The use cases of the outbox ask it (Outbox.Resolve): no entry point has to.
func refuseWhenApproving(ctx context.Context) error {
	if _, ok := approval.QueueFrom(ctx); ok {
		return approval.ErrRequired
	}
	return nil
}

// ErrApprovalRequired is approval.ErrRequired (the outbox tools of an agent, refused).
var ErrApprovalRequired = approval.ErrRequired

// ErrApprovalDirect is approval.ErrDirect (a write sent at once, refused in a call whose
// writes wait for approval).
var ErrApprovalDirect = approval.ErrDirect

// ApprovalOf is what the call of ctx queued awaiting approval (false when its writes do
// not wait, or it queued nothing).
func (u *UseCases) ApprovalOf(ctx context.Context) (ApprovalCall, bool) {
	d, ok := approval.QueueFrom(ctx)
	if !ok || u.ports.Approvals == nil {
		return ApprovalCall{}, false
	}
	state, fp, n, err := u.ports.Approvals.ApprovalState(ctx, d.ID())
	if err != nil || n == 0 || state != approval.StateAwaiting {
		return ApprovalCall{}, false
	}
	return ApprovalCall{ID: d.ID(), Fingerprint: fp, Ops: n, Lane: d.Lane()}, true
}

// EndApproval seals the approval of the call of ctx, once it ended: nothing more is added
// to it (an approval left empty is removed).
func (u *UseCases) EndApproval(ctx context.Context, now time.Time) error {
	d, ok := approval.QueueFrom(ctx)
	if !ok || u.ports.Approvals == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	// a call that queued nothing (a read) has no approval: no write to seal it
	if _, _, _, err := u.ports.Approvals.ApprovalState(ctx, d.ID()); err != nil {
		return nil
	}
	return u.ports.Approvals.SealApproval(ctx, d.ID(), now)
}

// ApprovalCounts returns how many approvals await the user and how many are held,
// sealing first those whose call never ended (store.SealAfter).
func (u *UseCases) ApprovalCounts(ctx context.Context, now time.Time) (awaiting, held int, err error) {
	if u.ports.Approvals == nil {
		return 0, 0, nil
	}
	if err := u.ports.Approvals.SealStaleApprovals(ctx, now); err != nil {
		return 0, 0, err
	}
	return u.ports.Approvals.ApprovalCounts(ctx)
}
