package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Approving and discarding the approvals of the agents' writes (Issue #246 段 2a,
// design.md 4 章): only a human entry point does (the TUI; asagao web with #247), with
// what it showed the user. Prepare reads the before of each entry from Asana again and
// makes the fingerprint the screen shows; Approve approves what was shown, signed with
// the key, unless it changed since; Discard throws approvals away.

// ApprovalDecisionStore is the store's part of approving and discarding.
type ApprovalDecisionStore interface {
	GetApprovalRecord(ctx context.Context, id string) (readmodel.ApprovalRecord, error)
	ApprovalFingerprint(ctx context.Context, id string, before map[int]map[string]any) (string, error)
	ApproveApproval(ctx context.Context, r readmodel.ApproveRequest) (changed bool, err error)
	DiscardApproval(ctx context.Context, id string, now time.Time, pushHeld bool) error
	ApprovalWaitsFor(ctx context.Context, id string) error
	GetApproval(ctx context.Context, id string) (readmodel.ApprovalSource, error)
	ApprovalNames(ctx context.Context, gids []string) (map[string]string, error)
	ApprovalRefNames(ctx context.Context, people, places []string) (readmodel.ApprovalRefNames, error)
	SealStaleApprovals(ctx context.Context, now time.Time) error
	TryLockPush() (unlock func(), err error)
	TryLockGitHub() (unlock func(), err error)
	ListApprovals(ctx context.Context, all bool) ([]readmodel.ApprovalItem, error)
	ListBuildFailedApprovals(ctx context.Context) ([]readmodel.ApprovalItem, error)
	// What ListView says of the entries, for all of the approvals at once (Issue #338).
	ApprovalListOps(ctx context.Context, ids []string) (map[string][]outbox.Op, error)
	ApprovalListNames(ctx context.Context, g readmodel.ApprovalListGIDs) (readmodel.ApprovalListNames, error)
	ApprovalOutside(ctx context.Context, id string) ([]readmodel.ApprovalOutside, error)
	ApprovalResults(ctx context.Context, id string) ([]readmodel.ApprovalResult, bool, error)
	// The local-only tasks the creates send (Issue #296): their own assignee and links.
	DeskSendSources(ctx context.Context, placeholders []string) (map[string]readmodel.DeskSendSource, error)
}

// Sent is approval id once it was sent (done): its record as approved (each entry with the
// before it was approved with), and what was read back after each entry was sent. It only
// reads (Asana is not read again).
func (a *Approvals) Sent(ctx context.Context, id string) (readmodel.ApprovalScreen, []readmodel.ApprovalResult, error) {
	var sc readmodel.ApprovalScreen
	if a.Store == nil {
		return sc, nil, approval.ErrNotHuman
	}
	rec, err := a.Store.GetApprovalRecord(ctx, id)
	if err != nil {
		return sc, nil, err
	}
	results, _, err := a.Store.ApprovalResults(ctx, id)
	if err != nil {
		return sc, nil, err
	}
	sc.Approval, sc.Fingerprint = rec, rec.Fingerprint
	for _, op := range rec.Ops { // (a done approval's entries are removed: the results tell)
		e := readmodel.ApprovalEntry{Op: op, Before: op.Base}
		if c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal); err == nil {
			e.Before = c.Base
		}
		sc.Entries = append(sc.Entries, e)
	}
	return sc, results, nil
}

// List returns the approvals awaiting the user, being sent, held or failed (the oldest
// first); with all, also the last ones done or discarded. Those whose call never ended are
// seen as sealed (approval.SealAfter), not sealed: it only reads (any entry point may,
// --read-only too); the paths that write seal them (Prepare, ApprovalCounts).
func (a *Approvals) List(ctx context.Context, all bool) ([]readmodel.ApprovalItem, error) {
	if a.Store == nil {
		return nil, nil
	}
	items, err := a.Store.ListApprovals(ctx, all)
	now := a.now()
	for i := range items {
		items[i].Sealed = items[i].Sealed || approval.Stale(items[i].CreatedAt, now)
		items[i].WebPath = approval.WebPath(items[i].ID, items[i].State)
	}
	return items, err
}

// BuildFailed lists the batches that failed to be built (Issue #294, design-batch.md 3
// 章): the TUI shows them to be seen and discarded, never approved. Only a human entry
// point reads them (the agents' lists leave them out without all).
func (a *Approvals) BuildFailed(ctx context.Context) ([]readmodel.ApprovalItem, error) {
	if _, err := human(ctx); err != nil {
		return nil, err
	}
	if a.Store == nil {
		return nil, nil
	}
	items, err := a.Store.ListBuildFailedApprovals(ctx)
	for i := range items {
		items[i].Sealed = true // (never approved: whether its call ended does not matter)
	}
	return items, err
}

// Failed is the screen of a batch that failed to be built: its entries with the cache's
// before (Asana is not read: it is never approved), and what is not its own but would go
// with it when it is discarded.
func (a *Approvals) Failed(ctx context.Context, id string) (readmodel.ApprovalScreen, []readmodel.ApprovalOutside, error) {
	var sc readmodel.ApprovalScreen
	if _, err := human(ctx); err != nil {
		return sc, nil, err
	}
	if a.Store == nil {
		return sc, nil, approval.ErrNotHuman
	}
	rec, err := a.Store.GetApprovalRecord(ctx, id)
	if err != nil {
		return sc, nil, err
	}
	if rec.Building != approval.BuildFailed || rec.State != approval.StateAwaiting {
		return sc, nil, ErrApprovalNotReady
	}
	sc.Approval, sc.Fingerprint = rec, rec.Fingerprint
	for _, op := range rec.Ops {
		sc.Entries = append(sc.Entries, readmodel.ApprovalEntry{Op: op, Before: op.Base})
	}
	outside, err := a.Store.ApprovalOutside(ctx, id)
	return sc, outside, err
}

// DiscardPreview is what discarding the approvals ids takes with it that is not theirs
// (design-batch.md 3 章): the user's local subtasks and entries, other approvals' entries,
// that name a task one of them creates, each once. The TUI names them before it asks.
func (a *Approvals) DiscardPreview(ctx context.Context, ids []string) ([]readmodel.ApprovalOutside, error) {
	if _, err := human(ctx); err != nil {
		return nil, err
	}
	if a.Store == nil {
		return nil, nil
	}
	var out []readmodel.ApprovalOutside
	seen := map[string]int{} // where each is in out
	for _, id := range ids {
		outside, err := a.Store.ApprovalOutside(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, o := range outside {
			if slices.Contains(ids, o.ApprovalID) { // discarded too: not outside them
				continue
			}
			key := o.Key()
			i, twice := seen[key]
			if !twice {
				seen[key] = len(out)
				out = append(out, o)
				continue
			}
			// One of them may drop what goes back to the desk with another: the worst is told.
			if o.Fate == readmodel.FateGone || out[i].Fate == readmodel.FateReturned {
				out[i].Fate = o.Fate
			}
		}
	}
	return out, nil
}

// ApprovalLinks are the links of an entry's rich text (html) and whom it mentions, as a
// comment's dry run lists them (the approval's screen shows each link's text and where it
// goes, design-tui.md 3 章).
func ApprovalLinks(html string) ([]CommentLink, []CommentMention) { return commentLinks(html) }

// ApprovalSigner is the key that signs the approvals and the list of the revoked ones
// (*approvalkey.Key, which the wiring gives).
type ApprovalSigner interface {
	Sign(msg []byte) (string, error)
	Revoke(id string) error
}

// ApprovalReader reads in Asana the before of an entry of an approval (the sync's
// readers): Asana's values now when its kind has a reader (read), else its base.
type ApprovalReader interface {
	ApprovalBefore(ctx context.Context, op outbox.Op) (before map[string]any, read bool, err error)
}

// Approvals approves and discards the approvals (design.md 4 章).
type Approvals struct {
	Store  ApprovalDecisionStore
	Key    ApprovalSigner
	Remote ApprovalReaders // nil: offline (every before is the cache's)
	Clock  Clock
	// WebCreds are the passkeys asagao web approves with (NewWebProof; nil: none).
	WebCreds WebCredentials
	// Text converts what a person writes when changing an approval (Edit; nil: no
	// description nor text is changed).
	Text RichText
	// GitHub is the repositories watched, the ones a GitHub send's may be changed to (nil:
	// none).
	GitHub *GitHubScope
}

// ApprovalReaders gives the reader of the before in Asana (*Remote), or why it cannot be
// had (offline).
type ApprovalReaders interface {
	ApprovalReader(ctx context.Context) (ApprovalReader, error)
}

// Approvals is the approving and discarding of the approvals over r (a *Remote; nil:
// offline), with the key of the ports.
func (u *UseCases) Approvals(r ApprovalReaders, clock Clock) *Approvals {
	return &Approvals{Store: u.ports.ApprovalDecisions, Key: u.ports.ApprovalKey, Remote: r, Clock: clock,
		WebCreds: u.ports.WebCredentials, Text: u.text, GitHub: u.githubScope}
}

func (a *Approvals) now() time.Time {
	if a.Clock != nil {
		return a.Clock()
	}
	return time.Now()
}

// human is the approver of ctx, a human entry point (approval.ErrNotHuman for any other:
// the agents' entry points never approve nor discard, design-send.md 4 章).
func human(ctx context.Context) (approval.ApprovedBy, error) {
	if w, ok := audit.WhoFrom(ctx); ok && w.By == desk.ByTUI && !audit.IsInternal(ctx) {
		if _, decided := approval.DecisionFrom(ctx); !decided {
			return approval.ByTUI, nil
		}
	}
	return "", approval.ErrNotHuman
}

// Prepare is what the approval's screen shows of approval id: its entries with their
// before read from Asana again (a kind without a reader shows the cache's base; offline,
// every one does), and the fingerprint they make. Only a sealed approval awaiting, held
// or failed is shown for approving.
func (a *Approvals) Prepare(ctx context.Context, id string) (readmodel.ApprovalScreen, error) {
	var sc readmodel.ApprovalScreen
	if a.Store == nil {
		return sc, approval.ErrNotHuman
	}
	if err := a.Store.SealStaleApprovals(ctx, a.now()); err != nil {
		return sc, err
	}
	rec, err := a.Store.GetApprovalRecord(ctx, id)
	if err != nil {
		return sc, err
	}
	// a batch being built, or that failed to be, is never shown for approving (Issue #294)
	if !approval.Choosable(rec.State, rec.SealedAt != "") || rec.Building != approval.BuildDone {
		return sc, ErrApprovalNotReady
	}
	if len(rec.Ops) < rec.OpCount { // an entry was dropped: it would only fail when sent
		return sc, approval.ErrIncomplete
	}
	if err := a.Store.ApprovalWaitsFor(ctx, id); err != nil {
		return sc, err
	}
	sc.Approval = rec
	var reader ApprovalReader
	if a.Remote != nil {
		if r, err := a.Remote.ApprovalReader(ctx); err == nil {
			reader = r
		}
	}
	sc.Offline = reader == nil
	offline := map[string]bool{} // the places that cannot be reached now: their other entries are not read
	before := map[int]map[string]any{}
	for _, op := range rec.Ops {
		e := readmodel.ApprovalEntry{Op: op, Before: op.Base}
		switch {
		case op.State == outbox.StateSent:
			if c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal); err == nil {
				e.Before = c.Base
			}
		case reader != nil && !offline[approval.PlaceOf(op)]:
			b, read, err := reader.ApprovalBefore(ctx, op)
			switch {
			case err == nil:
				e.Before, e.BeforeRead = b, read
			case ctx.Err() != nil:
				return sc, ctx.Err()
			case errors.Is(err, errPlaceUnreachable):
				offline[approval.PlaceOf(op)], sc.Offline = true, true
			default:
				e.Unread = err.Error()
				if isOffline(err) {
					offline[approval.PlaceOf(op)], sc.Offline = true, true
				}
			}
		}
		if e.Before == nil {
			e.Before = map[string]any{}
		}
		before[op.ApprovalSeq] = e.Before
		sc.Entries = append(sc.Entries, e)
	}
	fp, err := a.Store.ApprovalFingerprint(ctx, id, before)
	if err != nil {
		return sc, err
	}
	sc.Fingerprint = fp
	return sc, nil
}

// isOffline reports whether err says Asana cannot be reached now (no connection, the
// login), as the Remote's errors say it.
func isOffline(err error) bool {
	var pe *readmodel.PlaceError
	return errors.As(err, &pe) || errors.Is(err, context.DeadlineExceeded)
}

// ErrApprovalNotReady is what approving or showing an approval that may not be approved
// gives (unsealed: its call goes on; sending, done or discarded).
var ErrApprovalNotReady = approval.ErrNotReady

// ErrApprovalNotHuman is what approving or discarding from an agent's entry point gives.
var ErrApprovalNotHuman = approval.ErrNotHuman

// Shown is an approval as the screen showed it (Prepare): its ID, the fingerprint and the
// before of each entry (seq → values).
type Shown struct {
	ID          string
	Fingerprint string
	Before      map[int]map[string]any
}

// ShownOf is the Shown of a screen Prepare made.
func ShownOf(sc readmodel.ApprovalScreen) Shown {
	before := map[int]map[string]any{}
	for _, e := range sc.Entries {
		before[e.Op.ApprovalSeq] = e.Before
	}
	return Shown{ID: sc.Approval.ID, Fingerprint: sc.Fingerprint, Before: before}
}

// ApproveResult is what Approve did: the approvals approved (to send now), and those
// left as they were because what they hold changed since they were shown.
type ApproveResult struct {
	Approved []string
	Changed  []string
	// Refused are those ApproveVerified did not approve, each with why (Approve stops at
	// the first error instead).
	Refused []RefusedApproval
}

// Approve approves the approvals shown, by the human entry point of ctx (the TUI): each
// is read again and its fingerprint made again with the before shown; one that is not
// the fingerprint shown is left (Changed). The others are signed with the key (made at
// the first approval) and sent by the next push. The agents' entry points cannot
// (approval.ErrNotHuman).
func (a *Approvals) Approve(ctx context.Context, shown []Shown) (ApproveResult, error) {
	var res ApproveResult
	by, err := human(ctx)
	if err != nil {
		return res, err
	}
	if a.Store == nil || a.Key == nil {
		return res, approval.ErrNotHuman
	}
	for _, s := range shown {
		changed, err := a.approveOne(ctx, by, s)
		if err != nil {
			return res, err
		}
		if changed {
			res.Changed = append(res.Changed, s.ID)
		} else {
			res.Approved = append(res.Approved, s.ID)
		}
	}
	return res, nil
}

// approveOne approves s as by, in one transaction of the store (what Approve and
// ApproveVerified share, once their entry point is checked): the entries are read again
// and the fingerprint made again with the before shown; changed when it is not s's
// (nothing is written), else each entry is signed with the key and made pending.
func (a *Approvals) approveOne(ctx context.Context, by approval.ApprovedBy, s Shown) (changed bool, err error) {
	return a.Store.ApproveApproval(ctx, readmodel.ApproveRequest{ID: s.ID, Fingerprint: s.Fingerprint,
		Before: s.Before, By: string(by), At: a.now(), Sign: a.Key.Sign})
}

// lockPushes takes the locks of Asana's push and of GitHub's (its sync and push) when both
// are free (held), else none; unlock gives back what it took.
func (a *Approvals) lockPushes() (held bool, unlock func()) {
	ua, err := a.Store.TryLockPush()
	if err != nil {
		return false, func() {}
	}
	ug, err := a.Store.TryLockGitHub()
	if err != nil {
		ua()
		return false, func() {}
	}
	return true, func() { ug(); ua() }
}

// Discard throws the approvals ids away, by the human entry point of ctx: their entries
// not sent are discarded (the cache goes back), and their IDs are revoked. One sending is
// discarded only while no push runs (the push lock is free); readmodel.ErrPushBusy else.
func (a *Approvals) Discard(ctx context.Context, ids []string) error {
	return a.discard(ctx, ids)
}

// DiscardShown discards ids as Discard does, when nothing more would go with them than
// shown (DiscardPreview's, which the person saw before saying yes): else none of the rest
// is discarded and approval.ErrOutsideChanged is returned (Issue #294).
func (a *Approvals) DiscardShown(ctx context.Context, ids []string, shown []readmodel.ApprovalOutside) error {
	s := approval.Shown{IDs: ids, Keys: map[string]bool{}}
	for _, o := range shown {
		s.Keys[o.Key()] = true
	}
	return a.discard(approval.WithShown(ctx, s), ids)
}

// newestFirst is ids, those whose first entry was queued last first: what one made under a
// local-only task another sends is turned down by itself, before that task goes back to the
// desk with what was made under it (Issue #480).
func (a *Approvals) newestFirst(ctx context.Context, ids []string) []string {
	if len(ids) < 2 {
		return ids
	}
	first := map[string]int64{}
	for _, id := range ids {
		if rec, err := a.Store.GetApprovalRecord(ctx, id); err == nil { // (else discarding it says so)
			for _, op := range rec.Ops {
				if first[id] == 0 || op.ID < first[id] {
					first[id] = op.ID
				}
			}
		}
	}
	ids = slices.Clone(ids)
	slices.SortStableFunc(ids, func(x, y string) int { return cmp.Compare(first[y], first[x]) })
	return ids
}

func (a *Approvals) discard(ctx context.Context, ids []string) error {
	if _, err := human(ctx); err != nil {
		return err
	}
	if a.Store == nil || a.Key == nil {
		return approval.ErrNotHuman
	}
	for _, id := range a.newestFirst(ctx, ids) {
		// whether it is sending is seen in the store's transaction (it may be approved
		// meanwhile): the push lock is taken when it is free, and one sending is refused
		// without it
		// Both pushes' locks: Asana's and GitHub's (an approval may have entries to either,
		// and GitHub's push sends them under its own lock, 段 4)
		held, unlock := a.lockPushes()
		err := a.Store.DiscardApproval(ctx, id, a.now(), held)
		unlock()
		if err != nil {
			return err
		}
		if err := a.Key.Revoke(id); err != nil {
			return err
		}
	}
	return nil
}
