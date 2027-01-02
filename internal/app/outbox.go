package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Resolving outbox entries (changes that could not be sent) is shared by the TUI, the CLI
// and the MCP server. Resolve does the local part; the caller then does the network part
// it asks for (push the requeued entry, refresh the task), each with its own plumbing.

// OutboxStore is the part of the local cache that resolving outbox entries needs.
// *store.Store satisfies it.
type OutboxStore interface {
	GetOp(ctx context.Context, id int64) (*outbox.Op, error)
	UnsentOps(ctx context.Context) ([]outbox.Op, error)
	ResolveKeepLocal(ctx context.Context, id int64) error
	RetryOp(ctx context.Context, id int64) error
	// The same of the entry shown, compared with it in the transaction that resolves it
	// (changed: it is not that one any more, nothing was done).
	KeepLocalShown(ctx context.Context, shown outbox.Op) (changed bool, err error)
	RetryShown(ctx context.Context, shown outbox.Op) (changed bool, err error)
	// CancelOp drops entry id, as shown (nil: whatever it is); ds is what it recorded of a
	// send of a local-only task, which went back to the desk. PreviewCancel says what
	// cancelling the entries shown in order would do, and does nothing.
	CancelOp(ctx context.Context, id int64, shown *outbox.Op) (ds []readmodel.Discard, changed bool, err error)
	PreviewCancel(ctx context.Context, shown []outbox.Op) ([]readmodel.CancelPreview, error)
	PendingDiscards(ctx context.Context) ([]readmodel.Discard, error)
	MarkDiscardsNotified(ctx context.Context, ids []int64) error
}

// Outbox is the use case on outbox entries: resolving one, or writing another value in it.
type Outbox struct {
	Store OutboxStore
	Text  Text // (Replace: a comment's Markdown)
	// GitHubViaGH: GitHub's token is gh's (how a send held for its scope is said, SendOnly).
	GitHubViaGH bool
}

// ResolveAction says what to do with an outbox entry.
type ResolveAction string

const (
	// KeepLocal overwrites Asana with the local value (conflicts only).
	KeepLocal ResolveAction = "keep_local"
	// KeepRemote drops the local change in favour of Asana's value (conflicts only).
	KeepRemote ResolveAction = "keep_remote"
	// Retry sends a failed entry again (failures only).
	Retry ResolveAction = "retry"
	// Discard drops the local change, whatever its state.
	Discard ResolveAction = "discard"
)

// ErrWrongState matches (errors.Is) a StateError.
var ErrWrongState = errors.New("action does not apply to the outbox entry's state")

// StateError is returned when an action does not apply to the entry's state: keep_local
// and keep_remote need a conflict, retry needs a failure.
type StateError struct {
	ID     int64
	State  outbox.State
	Action ResolveAction
}

func (e *StateError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *StateError) Localize(l i18n.Lang) string {
	t := tNotConflict
	if e.Action == Retry {
		t = tNotFailed
	}
	return t.F(l, e.ID, format.OpStateLabel(l, e.State), e.Action)
}

func (e *StateError) Is(target error) bool { return target == ErrWrongState }

// ParseResolveAction checks an action name.
func ParseResolveAction(s string) (ResolveAction, error) {
	switch a := ResolveAction(s); a {
	case KeepLocal, KeepRemote, Retry, Discard:
		return a, nil
	}
	return "", fmt.Errorf("action must be keep_local, keep_remote, retry or discard (got %q)", s)
}

// Resolution is what Resolve did and what the caller should do next.
type Resolution struct {
	Op     outbox.Op // the entry as it was before resolving
	Action ResolveAction
	// Push is true when the entry is back in the queue and should be sent now.
	Push bool
	// RefreshGID is the task whose Asana values should be fetched again after a local
	// change was dropped ("" when there is nothing to fetch: the entry created the task,
	// the task only exists locally, or the entry is about a section or project).
	RefreshGID string
	// Discards are what cancelling the send of a local-only task recorded: what went back to
	// the desk, and what it cannot hold (Issue #480). They are still to be announced.
	Discards []readmodel.Discard
}

// Returned reports whether what was cancelled went back to the desk.
func (r Resolution) Returned() bool { return len(r.Discards) > 0 }

// PreviewCancel says what cancelling the changes shown, one after the other, would do.
func (o *Outbox) PreviewCancel(ctx context.Context, shown []outbox.Op) ([]readmodel.CancelPreview, error) {
	if err := refuseWhenApproving(ctx); err != nil {
		return nil, err
	}
	return o.Store.PreviewCancel(ctx, shown)
}

// Resolve applies action to outbox entry id in the local store.
//
// The store records what it does (Issue #190, design-record.md 2.2): a discard is a
// discarded line (user_discarded), a retry or keep_local a queued line, by the entry point
// of ctx; one that says no tool (the TUI) gets resolve_outbox.
//
// A call whose writes wait for approval is refused before anything else (approval.ErrRequired):
// the outbox is the user's to resolve then, in the TUI (Issue #246, design.md 3.4), whatever
// the entry point. checks are the entry point's own, run in order after that and
// before the store is read: an error of one is Resolve's.
func (o *Outbox) Resolve(ctx context.Context, id int64, action ResolveAction, checks ...func() error) (Resolution, error) {
	if err := refuseWhenApproving(ctx); err != nil {
		return Resolution{}, err
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return Resolution{}, err
		}
	}
	op, err := o.Store.GetOp(ctx, id)
	if err != nil {
		return Resolution{}, err
	}
	r, _, err := resolve(ctx, *op, action, resolveBy{
		keepLocal: func(ctx context.Context) (bool, error) { return false, o.Store.ResolveKeepLocal(ctx, id) },
		retry:     func(ctx context.Context) (bool, error) { return false, o.Store.RetryOp(ctx, id) },
		cancel:    func(ctx context.Context) ([]readmodel.Discard, bool, error) { return o.Store.CancelOp(ctx, id, nil) },
	})
	return r, err
}

// ResolveShown is Resolve of the change shown, only while it is as it was on the screen:
// else (changed) nothing is done, and it is to be read again. A conflict whose value in
// Asana changed again, even just now, is not overwritten by a yes to the one before: the
// store compares it in the transaction that resolves it.
func (o *Outbox) ResolveShown(ctx context.Context, shown outbox.Op, action ResolveAction) (r Resolution, changed bool, err error) {
	if err := refuseWhenApproving(ctx); err != nil {
		return Resolution{}, false, err
	}
	return resolve(ctx, shown, action, resolveBy{
		keepLocal: func(ctx context.Context) (bool, error) { return o.Store.KeepLocalShown(ctx, shown) },
		retry:     func(ctx context.Context) (bool, error) { return o.Store.RetryShown(ctx, shown) },
		cancel: func(ctx context.Context) ([]readmodel.Discard, bool, error) {
			return o.Store.CancelOp(ctx, shown.ID, &shown)
		},
	})
}

// resolveBy is what the store does for each action, and whether it found another change
// than the one shown.
type resolveBy struct {
	keepLocal, retry func(context.Context) (changed bool, err error)
	cancel           func(context.Context) (ds []readmodel.Discard, changed bool, err error)
}

// resolve does action to op by by, when its state takes it.
func resolve(ctx context.Context, op outbox.Op, action ResolveAction, by resolveBy) (r Resolution, changed bool, err error) {
	if who, ok := audit.WhoFrom(ctx); ok && who.Tool == "" {
		who.Tool = audit.ToolResolveOutbox
		ctx = audit.WithWho(ctx, who)
	}
	r = Resolution{Op: op, Action: action}
	if op.State == outbox.StateSending { // Push has it now; the store would refuse too
		return r, false, fmt.Errorf("#%d: %w", op.ID, readmodel.ErrOpSending)
	}
	wrong := &StateError{op.ID, op.State, action}
	switch action {
	case KeepLocal:
		if op.State != outbox.StateConflict {
			return r, false, wrong
		}
		r.Push = true
		changed, err = by.keepLocal(ctx)
	case Retry:
		if op.State != outbox.StateFailed {
			return r, false, wrong
		}
		r.Push = true
		changed, err = by.retry(ctx)
	case KeepRemote, Discard:
		if action == KeepRemote && op.State != outbox.StateConflict {
			return r, false, wrong
		}
		if r.Discards, changed, err = by.cancel(ctx); err == nil {
			r.RefreshGID = refreshTarget(op)
		}
	default:
		_, err = ParseResolveAction(string(action))
	}
	if changed {
		return Resolution{}, true, err
	}
	return r, false, err
}

// OutboxEditStore is the store's part of writing another value in an unsent change: its
// parts of reading a value as its field takes it are those of changing an approval.
type OutboxEditStore interface {
	ApprovalEditStore
	ReplaceOp(ctx context.Context, shown outbox.Op, set map[string]any) (changed bool, err error)
}

var tReplaceNone = i18n.New("この変更は直せません。取り消して、変え直してください",
	"this change cannot be rewritten; cancel it and make it again")

// Replace writes value (as approval.OneField's type takes it: a date, a user, a name, an
// option, a text in Markdown) in the unsent change shown, as it was on the screen, and puts
// it back in the queue (Issue #326). changed: it is not as shown any more (nothing was
// written: read it again).
func (o *Outbox) Replace(ctx context.Context, shown outbox.Op, value string, now time.Time) (changed bool, err error) {
	if err := refuseWhenApproving(ctx); err != nil {
		return false, err
	}
	es, ok := o.Store.(OutboxEditStore)
	f, one := approval.OneField(shown)
	if !ok || !one {
		return false, i18n.Errorf(tReplaceNone)
	}
	if who, ok := audit.WhoFrom(ctx); ok && who.Tool == "" {
		who.Tool = audit.ToolResolveOutbox
		ctx = audit.WithWho(ctx, who)
	}
	set := map[string]any{}
	a := &Approvals{Clock: func() time.Time { return now }, Text: o.Text}
	if err := a.editField(ctx, es, shown, f, value, set); err != nil {
		return false, err
	}
	return es.ReplaceOp(ctx, shown, set)
}

// ReplaceOptions are the values to choose from for the one field of the unsent change shown
// (none: it is typed).
func (o *Outbox) ReplaceOptions(ctx context.Context, shown outbox.Op) ([]readmodel.EditOption, error) {
	es, ok := o.Store.(OutboxEditStore)
	f, one := approval.OneField(shown)
	if !ok || !one {
		return nil, i18n.Errorf(tReplaceNone)
	}
	str := func(k string) string { s, _ := shown.Payload[k].(string); return s }
	return es.ApprovalEditOptions(ctx, readmodel.EditOptionsQuery{Target: shown.TaskGID, Type: string(approval.TypeOf(shown.Kind, f)),
		Project: str("project"), FieldGID: str("field")})
}

// refreshTarget is the task to re-fetch after dropping op, or "".
func refreshTarget(op outbox.Op) string {
	if gid.IsLocal(op.TaskGID) {
		return "" // removed by DiscardOp, or never reached Asana
	}
	if !op.Kind.OnTask() {
		// A create's local task is gone; task_gid of the others is a section, a project, a
		// tag, a notification or an option.
		return ""
	}
	return op.TaskGID
}

// MarkDiscardsNotified marks the dropped changes ids as announced (a sync's own, which it
// reports itself).
func (o *Outbox) MarkDiscardsNotified(ctx context.Context, ids []int64) error {
	return o.Store.MarkDiscardsNotified(ctx, ids)
}

// TakenDiscards are the dropped changes not announced yet, taken by TakeDiscards.
type TakenDiscards struct {
	// All are every one of them; Announce those to tell the user about (a change deleted
	// by a reset was confirmed by the user, and is not).
	All, Announce []readmodel.Discard
	// MarkErr is why they could not be marked as announced: they come again next time.
	MarkErr error
}

// TakeDiscards reads the dropped changes not announced yet and marks them as announced
// (the TUI and the CLI each announce them once). When none are, nothing is marked.
func (o *Outbox) TakeDiscards(ctx context.Context) (TakenDiscards, error) {
	var t TakenDiscards
	all, err := o.Store.PendingDiscards(ctx)
	if err != nil || len(all) == 0 {
		return t, err
	}
	t.All = all
	ids := make([]int64, len(all))
	for i, d := range all {
		ids[i] = d.ID
		if !d.IsReset() {
			t.Announce = append(t.Announce, d)
		}
	}
	t.MarkErr = o.Store.MarkDiscardsNotified(ctx, ids)
	return t, nil
}
