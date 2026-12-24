package ghsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Sending GitHub's entries of the outbox (Issue #106, design 5・6 章): changes of items'
// fields, read first (an entry GitHub already has is not sent again, one whose field
// GitHub changed meanwhile is a conflict), sent 10 to a request at least a second apart,
// within GitHub's secondary rate limit.

// The bounds of one send (design 6 章).
const (
	PushWrites       = 20 // write requests in one send
	PushReads        = 10 // read requests (the values first) in one send
	FieldsPerMinute  = 60 // fields set in a minute, by every process
	WriteGap         = time.Second
	SecondaryPause   = 60 * time.Second // the first pause for a secondary limit without a time
	MaxSecondaryWait = 15 * time.Minute
	MaxMessage       = 200 // runes of GitHub's message kept as an entry's error
)

// The sender's keys of gh_state.
const (
	keyPushPause     = "push:pause_until"
	keyPushNextPause = "push:next_pause" // the next secondary pause without a time (doubles)
	keyPushBlocked   = "push:blocked"    // scope or account
	keyPushBlockGen  = "push:blocked_gen"
	keyPushBlockTop  = "push:blocked_top" // the newest entry when it was blocked
	keyPushLastAt    = "push:last_at"
	keyPushWindowAt  = "push:window_at"
	keyPushWindowN   = "push:window_n"
)

// The reasons a send is held (readmodel.PushResult.Held).
const (
	HeldScope   = readmodel.HeldScope
	HeldAccount = readmodel.HeldAccount
	HeldPause   = readmodel.HeldPause
)

// The reasons of GitHub's dropped changes (readmodel.Discard.Reason).
const (
	ReasonItemGone   = "github_item_gone"
	ReasonOptionGone = "github_option_gone"
)

// Push sends GitHub's entries now (app.Pusher): readmodel.ErrPushBusy when another
// process holds GitHub's lock (it is sending, or syncing and will send).
func (p *Provider) Push(ctx context.Context) (readmodel.PushResult, error) {
	ctx = audit.Internal(ctx) // the push's own rewrites of the outbox are not writes queued
	unlock, err := p.st.TryLockGitHub()
	if errors.Is(err, readmodel.ErrGitHubBusy) {
		return readmodel.PushResult{Busy: true}, readmodel.ErrPushBusy
	}
	if err != nil {
		return readmodel.PushResult{}, err
	}
	defer unlock()
	return p.push(ctx, false, nil)
}

// pushInSync sends GitHub's changes in a sync, adding what it did to res: only a refused
// token, or asagao ending (nothing is sent: readmodel.ErrEnding), stops the sync (the rest
// is said in its warnings).
func (p *Provider) pushInSync(ctx context.Context, o readmodel.SyncOptions, b *pushBudget, res *readmodel.PlaceSyncResult) error {
	end, err := o.Sending()
	if err != nil {
		return err
	}
	defer end()
	got, err := p.push(ctx, o.Interactive, b)
	if res.Push == nil {
		res.Push = &readmodel.PushResult{}
	}
	sum := res.Push
	sum.Sent += got.Sent
	sum.Conflicts += got.Conflicts
	sum.Failed += got.Failed
	sum.Remaining = got.Remaining
	sum.Discarded = append(sum.Discarded, got.Discarded...)
	for _, w := range got.Warnings {
		sum.Warnings = append(sum.Warnings, w)
		if !readmodel.HasWarning(res.Warnings, w) {
			res.Warnings = append(res.Warnings, w)
		}
	}
	if got.Held != "" {
		sum.Held, sum.HeldUntil = got.Held, got.HeldUntil
		h := heldWhy{got.Held, got.HeldUntil, p.cfg.TokenFromGH}
		if w := warn(tPlain, h); h.Localize(i18n.Ja) != "" && !readmodel.HasWarning(res.Warnings, w) {
			res.Warnings = append(res.Warnings, w)
		}
	}
	if errors.Is(err, readmodel.ErrTokenRefused) {
		return err
	}
	if err != nil {
		res.Warnings = append(res.Warnings, warn(tPushFailed, gitHubMessage(err)))
	}
	return nil
}

// heldWhy is why GitHub's changes are held (readmodel.GitHubHeldMessage), as an argument of
// a warning: an error only so that it is written in the warning's language.
type heldWhy struct {
	held, until string
	tokenFromGH bool
}

func (h heldWhy) Error() string { return h.Localize(i18n.Default()) }

func (h heldWhy) Localize(l i18n.Lang) string {
	return readmodel.GitHubHeldMessage(l, h.held, h.until, h.tokenFromGH)
}

// sender is one send.
type sender struct {
	p     *Provider
	state map[string]string
	set   map[string]string
	res   readmodel.PushResult
	*pushBudget
	interactive bool
	failedProj  map[string]string // projects refused (FORBIDDEN) in this send, and why
	// The account read before the sends of desk tasks, GitHub's time of that answer and
	// this computer's then (serverNow).
	viewer            ghmodel.Viewer
	serverAt, localAt time.Time
	// sentApproved are the fields of the approvals sent in this send, to read back.
	sentApproved []sentField
	// waits are the issues with a comment that may be there, still looked for: the later
	// comments on them wait for it.
	waits map[string]bool
}

// pushBudget is what one send (or the sends of one sync) may ask: PushWrites and
// PushReads requests.
type pushBudget struct{ writes, reads int }

// push sends GitHub's entries, holding GitHub's lock, within b (nil: a send's own).
func (p *Provider) push(ctx context.Context, interactive bool, b *pushBudget) (readmodel.PushResult, error) {
	if b == nil {
		b = &pushBudget{}
	}
	if _, err := p.st.RecoverInterruptedGitHubOps(ctx); err != nil {
		return readmodel.PushResult{}, err
	}
	// approvals a send that stopped left sending are decided first (design-send.md 1.3)
	if err := p.settleApprovals(ctx); err != nil {
		return readmodel.PushResult{}, err
	}
	ops, err := p.st.PendingGitHubOps(ctx)
	if err != nil || len(ops) == 0 {
		return readmodel.PushResult{}, err
	}
	state, err := p.st.GitHubState(ctx)
	if err != nil {
		return readmodel.PushResult{}, err
	}
	s := &sender{p: p, state: state, set: map[string]string{}, pushBudget: b, interactive: interactive, failedProj: map[string]string{},
		waits: map[string]bool{}}
	runErr := s.run(ctx, ops)
	// what was sent counts, whether the send ended or stopped
	if err := s.readBack(ctx); err != nil && runErr == nil {
		runErr = err
	}
	if err := p.settleApprovals(ctx); err != nil && runErr == nil {
		runErr = err
	}
	if err := p.st.SetGitHubPushState(ctx, s.set); err != nil && runErr == nil {
		runErr = err
	}
	left, err := p.st.PendingGitHubOps(ctx)
	if err != nil && runErr == nil {
		runErr = err
	}
	s.res.Remaining = len(left)
	return s.res, runErr
}

func (s *sender) now() time.Time { return s.p.cfg.Now() }

func (s *sender) run(ctx context.Context, ops []outbox.Op) error {
	now := s.now()
	if until := parseTime(s.state[keyPushPause]); now.Before(until) {
		s.res.Held, s.res.HeldUntil = HeldPause, until.UTC().Format(time.RFC3339)
		return nil
	}
	top := slices.MaxFunc(ops, func(a, b outbox.Op) int { return int(a.ID - b.ID) }).ID
	if s.state[keyPushBlocked] == HeldScope && !s.interactive {
		gen, err := s.p.st.GitHubGeneration(ctx)
		if err != nil {
			return err
		}
		// Tried again once at a sync asked for, a login since, or a change queued since.
		blockedTop, _ := strconv.ParseInt(s.state[keyPushBlockTop], 10, 64)
		if strconv.FormatInt(gen, 10) == s.state[keyPushBlockGen] && top <= blockedTop {
			s.res.Held = HeldScope
			return nil
		}
	}
	// The sends of desk tasks first (a draft, an issue): the fields set on what they make wait
	// for them, and are sent with the others once re-pointed. The comments go with them.
	if slices.ContainsFunc(ops, func(op outbox.Op) bool { return isSend(op.Kind) || isComment(op.Kind) }) {
		stop, err := s.runSends(ctx, ops)
		if err != nil || stop {
			return err
		}
		if ops, err = s.p.st.PendingGitHubOps(ctx); err != nil {
			return err
		}
	}
	fields := map[int64]outbox.GitHubSetField{}
	var items []string
	for _, op := range ops {
		if op.Kind != outbox.KindGitHubSetField || gid.IsGitHubNew(op.TaskGID) {
			// a kind of a newer version (left as it is), or a field of an item being made
			continue
		}
		f, err := outbox.PayloadOf[outbox.GitHubSetField](op)
		if err != nil {
			continue
		}
		if op.ApprovalID != "" { // checked as approved before GitHub is read (design-send.md 1.1)
			ok, err := s.checkApproved(ctx, op)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		fields[op.ID] = f
		if id := nodeID(op.TaskGID); !slices.Contains(items, id) {
			items = append(items, id)
		}
	}
	if len(items) == 0 {
		return nil
	}
	// The values first: 50 items to a request.
	values := map[string]ghmodel.ItemValues{}
	missing := map[string]bool{}
	var viewer string
	for chunk := range slices.Chunk(items, 50) {
		if s.reads >= PushReads {
			break
		}
		s.reads++
		a, err := s.p.c.ItemValues(ctx, chunk)
		if err != nil {
			return s.stopped(err)
		}
		if a.Viewer.ID == "" {
			return errors.New("GitHub did not say whose the token is")
		}
		viewer = a.Viewer.ID
		for id, v := range a.Items {
			values[id] = v
		}
		for _, id := range a.Missing {
			missing[id] = true
		}
	}
	if viewer == "" { // nothing read in this send (the reads spent): nothing to decide on
		return nil
	}
	// Only the account the changes were queued for sends them (design 7 章); one queued
	// before the account was known ("") is the account's now.
	for _, op := range ops {
		if f, ok := fields[op.ID]; ok && f.Viewer != "" && f.Viewer != viewer {
			s.res.Held = HeldAccount
			s.set[keyPushBlocked] = HeldAccount
			return nil
		}
	}
	if s.state[keyPushBlocked] == HeldAccount {
		s.set[keyPushBlocked] = ""
	}
	var send []outbox.Op
	for _, op := range ops {
		f, ok := fields[op.ID]
		if !ok {
			continue
		}
		id := nodeID(op.TaskGID)
		v, read := values[id]
		switch {
		case missing[id] || (read && (v.Archived || "gh:"+v.Project != f.Project)):
			if err := s.gone(ctx, op, ReasonItemGone, true); err != nil {
				return err
			}
		case !read: // not read in this send (the reads spent)
		default:
			cur := v.Values[f.Field].Of(f.Type)
			switch {
			// Each is done only if the entry still asks f.Value: a change queued while
			// GitHub was read is left for the next send.
			case outbox.SameGitHubValue(cur, f.Value): // GitHub has it
				done, err := s.p.st.SettleGitHubField(ctx, op.ID, f.Value, s.now())
				if err != nil {
					return err
				}
				if done {
					s.res.Sent++
					if op.ApprovalID != "" {
						s.approvedSent(op, f)
					}
				}
			case op.ApprovalID != "":
				// GitHub's value must still be the before approved: else the approval is
				// held (approved again over what GitHub has now), not a conflict
				// (the before was kept through termsafe: GitHub's value is compared so too)
				if !outbox.GitHubBaseHas(approvedBefore(op), cleanValue(cur)) {
					if err := s.fieldChanged(ctx, op, f); err != nil {
						return err
					}
					continue
				}
				send = append(send, op)
			case outbox.GitHubBaseHas(op.Base, cur):
				send = append(send, op)
			default:
				if err := s.p.st.MarkGitHubOpConflict(ctx, op.ID, f.Value, map[string]any{"value": cur}); err != nil {
					return err
				}
				s.res.Conflicts++
			}
		}
	}
	for batch := range slices.Chunk(send, 10) {
		stop, err := s.sendBatch(ctx, batch, fields)
		if err != nil || stop {
			return err
		}
	}
	return nil
}

// sendBatch sends batch (up to 10 entries) in one request. stop: nothing more is sent in
// this send.
func (s *sender) sendBatch(ctx context.Context, batch []outbox.Op, fields map[int64]outbox.GitHubSetField) (stop bool, err error) {
	if s.writes >= PushWrites {
		return true, nil
	}
	now := s.now()
	windowAt := parseTime(s.get(keyPushWindowAt))
	n, _ := strconv.Atoi(s.get(keyPushWindowN))
	if windowAt.IsZero() || now.Sub(windowAt) >= time.Minute || now.Before(windowAt) {
		windowAt, n = now, 0
	}
	if n+len(batch) > FieldsPerMinute { // the next send has them (no wait here)
		return true, nil
	}
	if last := parseTimeNano(s.get(keyPushLastAt)); !last.IsZero() && now.Sub(last) < WriteGap && !now.Before(last) {
		if err := s.p.cfg.Sleep(ctx, WriteGap-now.Sub(last)); err != nil {
			return true, err
		}
	}
	var sets []ghmodel.FieldSet
	var begun []outbox.Op
	// Those of a refused project fail first: that stops their approvals, whose other entries
	// (awaiting approval then) are not begun (Issue #387).
	var rest []outbox.Op
	for _, op := range batch {
		why, ok := s.failedProj[nodeID(fields[op.ID].Project)]
		if !ok {
			rest = append(rest, op)
			continue
		}
		if err := s.failOp(ctx, op, why); err != nil {
			return true, err
		}
		s.res.Failed++
	}
	for _, op := range rest {
		f := fields[op.ID]
		project := nodeID(f.Project)
		ok, err := s.p.st.BeginGitHubSend(ctx, op.ID, f.Value, s.now())
		if err != nil {
			return true, err
		}
		if !ok {
			continue
		}
		begun = append(begun, op)
		sets = append(sets, ghmodel.FieldSet{Project: project, Item: nodeID(op.TaskGID), Field: f.Field, Type: f.Type, Value: f.Value})
	}
	if len(sets) == 0 {
		return false, nil
	}
	s.writes++
	errs, err := s.p.c.SetFields(ctx, sets)
	at := s.now()
	s.set[keyPushLastAt] = at.UTC().Format(time.RFC3339Nano)
	s.set[keyPushWindowAt], s.set[keyPushWindowN] = windowAt.UTC().Format(time.RFC3339Nano), strconv.Itoa(n+len(sets))
	if err != nil {
		return true, s.requestFailed(ctx, begun, fields, err)
	}
	s.set[keyPushNextPause] = ""
	for i, op := range begun {
		if stop, err := s.answered(ctx, op, fields[op.ID], errs[i]); err != nil || stop {
			// The ones after it are put back unsent.
			for _, rest := range begun[i+1:] {
				if err := s.p.st.ReleaseGitHubOp(ctx, rest.ID); err != nil {
					return true, err
				}
			}
			return true, err
		}
	}
	return false, nil
}

// answered handles GitHub's answer for one entry (e nil: done).
func (s *sender) answered(ctx context.Context, op outbox.Op, f outbox.GitHubSetField, e error) (stop bool, err error) {
	if e == nil {
		if err := s.p.st.CompleteGitHubField(ctx, op.ID, s.now()); err != nil {
			return true, err
		}
		s.res.Sent++
		if op.ApprovalID != "" {
			s.approvedSent(op, f)
		}
		if s.state[keyPushBlocked] == HeldScope {
			s.set[keyPushBlocked], s.set[keyPushBlockGen], s.set[keyPushBlockTop] = "", "", ""
		}
		return false, nil
	}
	switch errType(e) {
	case "INSUFFICIENT_SCOPES":
		return true, s.blockScope(ctx, op)
	case "FORBIDDEN":
		why := kept(tNoWriteProject)
		if strings.Contains(strings.ToLower(e.Error()), "saml") {
			why = kept(tSAML)
		}
		s.failedProj[nodeID(f.Project)] = why
		if err := s.p.st.SetGitHubProjectCannotUpdate(ctx, f.Project); err != nil {
			return true, err
		}
		if err := s.failOp(ctx, op, why); err != nil {
			return true, err
		}
		s.res.Failed++
	case "NOT_FOUND":
		// Only GitHub's text says what was not found (the path is the alias): the item (or
		// its project) is gone with the item; a field, an option or an iteration as for
		// another check of the value; anything else fails the entry, the item kept (Issue #139).
		msg := gitHubMessage(e)
		// The item first, then a field or a value, then the project: a text naming a field
		// and its project ("F is not in P") keeps the item.
		switch {
		case mentions(msg, nodeID(op.TaskGID)):
			return false, s.gone(ctx, op, ReasonItemGone, true)
		case namesFieldOrValue(msg, f):
			return false, s.gone(ctx, op, ReasonOptionGone, false)
		case mentions(msg, nodeID(f.Project)):
			return false, s.gone(ctx, op, ReasonItemGone, true)
		}
		if err := s.failOp(ctx, op, kept(tNotFoundBy, msg)); err != nil {
			return true, err
		}
		s.res.Failed++
	default:
		msg := gitHubMessage(e)
		if namesFieldOrValue(msg, f) {
			return false, s.gone(ctx, op, ReasonOptionGone, false)
		}
		if err := s.failOp(ctx, op, kept(tRefusedBy, msg)); err != nil {
			return true, err
		}
		s.res.Failed++
	}
	return false, nil
}

// namesFieldOrValue reports whether GitHub's message msg names f's field, or the option or
// iteration f sets (design 14 章 6: GitHub's errors have no type for them).
func namesFieldOrValue(msg string, f outbox.GitHubSetField) bool {
	if mentions(msg, f.Field) {
		return true
	}
	v, _ := f.Value.(string)
	return f.Type != outbox.FieldText && f.Type != outbox.FieldDate && mentions(msg, v)
}

// mentions reports whether msg holds id (never for no id).
func mentions(msg, id string) bool { return id != "" && strings.Contains(msg, id) }

// requestFailed handles a request GitHub did not answer as asked: a pause, a token
// refused, the scope, or no answer (the entries are read again first next time).
func (s *sender) requestFailed(ctx context.Context, begun []outbox.Op, fields map[int64]outbox.GitHubSetField, err error) error {
	release := func() error {
		for _, op := range begun {
			if e := s.p.st.ReleaseGitHubOp(ctx, op.ID); e != nil {
				return e
			}
		}
		return nil
	}
	var rl *ghmodel.RateLimitedError
	switch {
	case errors.As(err, &rl):
		s.pause(rl.Until)
		return release()
	case secondaryLimit(err):
		wait, _ := time.ParseDuration(s.get(keyPushNextPause))
		if wait <= 0 {
			wait = SecondaryPause
		}
		s.pause(s.now().Add(wait))
		s.set[keyPushNextPause] = min(2*wait, MaxSecondaryWait).String()
		return release()
	case errors.Is(err, ghmodel.ErrUnauthorized):
		if e := release(); e != nil {
			return e
		}
		return fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	case errType(err) == "INSUFFICIENT_SCOPES":
		return s.blockScope(ctx, begun...)
	case refused(err): // GitHub answered, refusing the whole request: each entry as it says
		for i, op := range begun {
			stop, e := s.answered(ctx, op, fields[op.ID], err)
			if e != nil || stop {
				for _, rest := range begun[i+1:] {
					if e2 := s.p.st.ReleaseGitHubOp(ctx, rest.ID); e2 != nil && e == nil {
						e = e2
					}
				}
				return e
			}
		}
		return nil
	}
	for _, op := range begun {
		if e := s.p.st.MarkGitHubOpVerify(ctx, op.ID, kept(tNoAnswer)); e != nil {
			return e
		}
	}
	return s.stopped(err)
}

// stopped is a read's error: a pause, the token refused, or else the send's error.
func (s *sender) stopped(err error) error {
	var rl *ghmodel.RateLimitedError
	switch {
	case errors.As(err, &rl):
		s.pause(rl.Until)
		return nil
	case secondaryLimit(err):
		s.pause(s.now().Add(SecondaryPause))
		return nil
	case errors.Is(err, ghmodel.ErrUnauthorized):
		return fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	}
	return err
}

func (s *sender) pause(until time.Time) {
	now := s.now()
	if until.Before(now) {
		until = now.Add(SecondaryPause)
	}
	if until.After(now.Add(MaxPause)) {
		until = now.Add(MaxPause)
	}
	s.set[keyPushPause] = until.UTC().Format(time.RFC3339)
	s.res.Held, s.res.HeldUntil = HeldPause, s.set[keyPushPause]
}

// blockScope stops GitHub's writes until the token may write: the entries stay pending.
func (s *sender) blockScope(ctx context.Context, ops ...outbox.Op) error {
	for _, op := range ops {
		if err := s.p.st.ReleaseGitHubOp(ctx, op.ID); err != nil {
			return err
		}
	}
	gen, err := s.p.st.GitHubGeneration(ctx)
	if err != nil {
		return err
	}
	st := s.p.st
	if only, ok := st.(*onlyStore); ok { // the newest of all, chosen or not (PushOnly)
		st = only.Store
	}
	all, err := st.PendingGitHubOps(ctx)
	if err != nil {
		return err
	}
	var top int64
	for _, op := range all {
		top = max(top, op.ID)
	}
	s.set[keyPushBlocked], s.set[keyPushBlockGen], s.set[keyPushBlockTop] = HeldScope, strconv.FormatInt(gen, 10), strconv.FormatInt(top, 10)
	s.res.Held = HeldScope
	return nil
}

// gone drops an entry whose item (or field, option) is gone.
func (s *sender) gone(ctx context.Context, op outbox.Op, reason string, forgetItem bool) error {
	d, err := s.p.st.DiscardGitHubGoneOp(ctx, op.ID, reason, forgetItem, s.now())
	if err != nil {
		return err
	}
	s.res.Discarded = append(s.res.Discarded, d)
	if op.ApprovalID != "" { // its approval fails now: none of its other entries is sent (design-send.md 1.4)
		return s.p.st.FailGitHubApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvItemGone, op.TaskGID))
	}
	return nil
}

// get is the state as this send left it.
func (s *sender) get(k string) string {
	if v, ok := s.set[k]; ok {
		return v
	}
	return s.state[k]
}

func nodeID(id string) string { return strings.TrimPrefix(id, "gh:") }

func parseTimeNano(v string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}
	}
	return t
}

// errType is the GraphQL type of err ("" for none).
func errType(err error) string {
	var e interface{ GraphQLType() string }
	if errors.As(err, &e) {
		return e.GraphQLType()
	}
	return ""
}

// refused reports whether GitHub answered and refused what was asked (sending it again
// gets the same answer): not a request that may or may not have been done.
func refused(err error) bool {
	var e interface{ Answered() bool }
	return errors.As(err, &e) && e.Answered()
}

func secondaryLimit(err error) bool {
	var e interface{ SecondaryLimit() bool }
	return errors.As(err, &e) && e.SecondaryLimit()
}

// gitHubMessage is GitHub's message of e, safe to show and cut to MaxMessage runes.
func gitHubMessage(e error) string {
	msg := e.Error()
	var m interface{ GraphQLMessage() string }
	if errors.As(e, &m) {
		msg = m.GraphQLMessage()
	}
	r := []rune(termsafe.String(strings.ReplaceAll(msg, "\n", " ")))
	if len(r) > MaxMessage {
		r = r[:MaxMessage]
	}
	return string(r)
}

// sleep waits d, or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
