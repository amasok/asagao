package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Waiting for something new (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-wait.md 1〜4
// 章): the requests made to the agent, the local activity and the record of the Asana
// changes, in one wait. MCP (wait_for_activity) and the CLI (agent wait) both use it; they
// record the watcher themselves, as each says in its own way that it is there. It reads
// only, never syncs, and holds neither a transaction nor a connection while it waits.

// The sources of a wait.
const (
	WaitRequests = "requests"
	WaitLocal    = "local"
	WaitAsana    = "asana"
)

// The statuses of a WaitResult.
const (
	WaitActivity = "activity"
	WaitTimeout  = "timeout"
	// WaitParentGone: the one waited for ended (WaitInput.Gone), and nothing was new.
	WaitParentGone = "parent_gone"
)

const (
	// waitLook is how often the revisions are read.
	waitLook = time.Second
	// waitMaxFailures reads failed in a row end the wait; waitStoreCheck is how often the
	// store's file is checked for being replaced (both as asagao watch).
	waitMaxFailures = 30
	waitStoreCheck  = time.Minute
	// waitMaxItems is the most rows of a source a wait returns.
	waitMaxItems   = 100
	waitCursorSize = 64
)

// ActivitySource is what a wait reads the activity from: Query.
type ActivitySource interface {
	DeskRev(ctx context.Context) (int64, error)
	LocalActivity(ctx context.Context, in LocalActivityInput) (LocalActivityPage, error)
	AsanaChangesRev(ctx context.Context) (int64, error)
	AsanaChanges(ctx context.Context, in AsanaChangesInput) (AsanaChangesPage, error)
}

// Activity waits for something new, for the agent By.
type Activity struct {
	Store  AgentWatchStore
	Source ActivitySource
	// Clock tells which requests have expired.
	Clock Clock
	By    string
	// Now and Sleep are what the time waited is measured and waited with (tests replace
	// them). Sleep waits d, or until ctx is done (its error then).
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// Activity is the waiting of the agent WithDesk said.
func (u *UseCases) Activity(clock Clock) *Activity {
	return &Activity{Store: u.ports.AgentWatch, Source: u.Query(), Clock: clock, By: u.deskBy, Now: time.Now, Sleep: sleepFor}
}

func sleepFor(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// NewWatcherID is a new watcher's id. It is what allows taking the watcher's requests:
// only agent wait says its own.
func NewWatcherID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "w:" + hex.EncodeToString(b)
}

// WaitInput is what to wait for.
type WaitInput struct {
	// Cursor is the last WaitResult's ("": from now).
	Cursor string
	// Wait is how long (0: only look). The entry points bound it.
	Wait time.Duration
	// Sources are WaitRequests, WaitLocal and WaitAsana (none: all of them).
	Sources []string
	// Projects keeps the local and Asana rows of one of them. Wait takes gids: the entry
	// points resolve the names (Query.ResolveActivityProjects). A request is never left out.
	Projects []string
	// Lane keeps the local rows written with this lane ("": all).
	Lane string
	// IncludeAgents: other agents' and the CLI's local rows count too.
	IncludeAgents bool

	// Watcher is the id of the agent's watcher ("": none, so there are no requests), OwnLane
	// its lane: the rows By wrote with it are its own.
	Watcher, OwnLane string
	// Each is called before each look (nil: nothing), Moved at the start and every minute:
	// its error (the store's file was replaced) ends the wait.
	Each  func()
	Moved func() error
	// Gone reports whether the agent the wait is for ended (nil: not looked at). It is asked
	// before each look; once it did, that look is the last one.
	Gone func() bool
}

// Check refuses what cannot be waited for. The entry points call it before anything else.
func (in WaitInput) Check() error {
	if _, _, err := parseWaitCursor(in.Cursor); err != nil {
		return err
	}
	if in.Wait < 0 {
		return i18n.Errorf(tWaitNegative)
	}
	for _, s := range in.Sources {
		if s != WaitRequests && s != WaitLocal && s != WaitAsana {
			return i18n.Errorf(tWaitSourceBad, cutRunes(s, waitCursorSize))
		}
	}
	if err := approval.CheckLane(in.Lane); err != nil {
		return err
	}
	return CheckActivityProjects(in.Projects)
}

// Waits reports whether in waits for source.
func (in WaitInput) Waits(source string) bool {
	return len(in.Sources) == 0 || slices.Contains(in.Sources, source)
}

// WaitingRequest is a request to the agent that waits to be taken: no name nor question.
type WaitingRequest struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	// TargetGID is what it is about, MarkedGIDs for the scope marked.
	TargetGID  string   `json:"target_gid,omitempty"`
	MarkedGIDs []string `json:"marked_gids,omitempty"`
	AskedAt    string   `json:"asked_at"`
	ExpiresAt  string   `json:"expires_at"`
}

// Waited is the new rows of a source, newest first. HasMore: more follow, a wait with the
// cursor returns them at once. Gap: rows after the cursor were dropped before they were
// read, or the store was made again.
type Waited[T any] struct {
	Items   []T  `json:"items"`
	HasMore bool `json:"has_more"`
	Gap     bool `json:"gap"`
}

func (w Waited[T]) found() bool { return len(w.Items) > 0 || w.Gap }

// WaitResult is what a wait found. Every row after Cursor comes at least once when it is
// given to the next wait; a request comes until it is taken, whatever the cursor.
type WaitResult struct {
	Status   string                    `json:"status"`
	Cursor   string                    `json:"cursor"`
	Requests []WaitingRequest          `json:"requests"`
	Local    Waited[LocalActivityItem] `json:"local"`
	Asana    Waited[AsanaChangeItem]   `json:"asana"`
}

// waitCursor is "l<seq>.a<seq>": the rows returned, or left out, up to.
func waitCursor(local, asana int64) string { return fmt.Sprintf("l%d.a%d", local, asana) }

// parseWaitCursor reads a cursor, -1 for both when s is "".
func parseWaitCursor(s string) (local, asana int64, err error) {
	if s == "" {
		return -1, -1, nil
	}
	if len(s) <= waitCursorSize {
		l, a, ok := strings.Cut(s, ".")
		l, okL := strings.CutPrefix(l, "l")
		a, okA := strings.CutPrefix(a, "a")
		if ok && okL && okA {
			local, errL := parseSeq(l)
			asana, errA := parseSeq(a)
			if errL == nil && errA == nil {
				return local, asana, nil
			}
		}
	}
	return 0, 0, i18n.Errorf(tWaitCursorBad)
}

func parseSeq(s string) (int64, error) {
	if s == "" || strings.Trim(s, "0123456789") != "" { // (ParseInt takes a sign)
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseInt(s, 10, 64)
}

// Wait waits as in says, until there is something to return, the agent is gone or the time
// is up (the first of these when several are so). The error is ctx's once it is done.
func (a *Activity) Wait(ctx context.Context, in WaitInput) (WaitResult, error) {
	if err := in.Check(); err != nil {
		return WaitResult{}, err
	}
	w := &activityWait{Activity: a, in: in, localRev: -1, asanaRev: -1}
	w.local, w.asana, _ = parseWaitCursor(in.Cursor)
	start, fails := a.Now(), 0
	var last WaitResult // the last look that read all (nothing was new)
	var checked time.Time
	for {
		if now := a.Now(); in.Moved != nil && (checked.IsZero() || now.Sub(checked) >= waitStoreCheck) {
			checked = now
			if err := in.Moved(); err != nil {
				return WaitResult{}, err
			}
		}
		if in.Each != nil {
			in.Each()
		}
		gone := in.Gone != nil && in.Gone() // (before the look: what came until then is read)
		res, err := w.look(ctx)
		left := in.Wait - a.Now().Sub(start)
		switch {
		case ctx.Err() != nil:
			return WaitResult{}, ctx.Err()
		case err != nil:
			fails++
			if in.Wait == 0 {
				return WaitResult{}, err
			}
			// (what it did not read comes after the cursor of last)
			if gone && last.Status != "" {
				last.Status = WaitParentGone
				return last, nil
			}
			if left <= 0 && fails < waitMaxFailures && last.Status != "" {
				return last, nil
			}
			if gone || fails >= waitMaxFailures || left <= 0 {
				return WaitResult{}, i18n.Errorf(tWaitGiveUp, fails, err)
			}
		case res.Status == WaitActivity:
			return res, nil
		case gone:
			res.Status = WaitParentGone
			return res, nil
		case left <= 0:
			return res, nil
		default:
			fails, last = 0, res
		}
		if err := a.Sleep(ctx, min(waitLook, left)); err != nil {
			return WaitResult{}, err
		}
	}
}

// activityWait is one wait: where it read up to.
type activityWait struct {
	*Activity
	in WaitInput
	// local and asana are the seqs read up to (-1: not known yet), localRev and asanaRev the
	// revisions the rows were last read at (-1: not read).
	local, asana, localRev, asanaRev int64
}

// fromNow sets the seqs not known yet to the newest ones (also of a source not waited for:
// its seq is in the cursor). One that was read stays, whatever fails after it: a later
// "now" would skip what was written meanwhile.
func (w *activityWait) fromNow(ctx context.Context) error {
	if w.local < 0 {
		page, err := w.Source.LocalActivity(ctx, LocalActivityInput{Limit: 1})
		if err != nil {
			return err
		}
		w.local = page.NextAfter
	}
	if w.asana < 0 {
		rev, err := w.Source.AsanaChangesRev(ctx) // (the newest seq ever)
		if err != nil {
			return err
		}
		w.asana = rev
	}
	return nil
}

// look reads once what is new. When any of it fails nothing counts as read.
func (w *activityWait) look(ctx context.Context) (WaitResult, error) {
	if err := w.fromNow(ctx); err != nil {
		return WaitResult{}, err
	}
	next := *w
	res := WaitResult{Status: WaitTimeout, Requests: []WaitingRequest{},
		Local: Waited[LocalActivityItem]{Items: []LocalActivityItem{}}, Asana: Waited[AsanaChangeItem]{Items: []AsanaChangeItem{}}}
	if w.in.Waits(WaitRequests) && w.in.Watcher != "" {
		rs, err := w.Store.WaitingRequestsFor(ctx, w.in.Watcher, w.Clock())
		if err != nil {
			return res, err
		}
		for _, r := range rs {
			res.Requests = append(res.Requests, waitingRequest(r))
		}
	}
	if err := next.lookLocal(ctx, &res.Local); err != nil {
		return res, err
	}
	if err := next.lookAsana(ctx, &res.Asana); err != nil {
		return res, err
	}
	*w = next
	if len(res.Requests) > 0 || res.Local.found() || res.Asana.found() {
		res.Status = WaitActivity
	}
	res.Cursor = waitCursor(w.local, w.asana)
	return res, nil
}

func waitingRequest(r agentwatch.Request) WaitingRequest {
	out := WaitingRequest{ID: r.ID, Scope: r.Scope, TargetGID: r.TargetGID,
		AskedAt: r.AskedAt.Format(time.RFC3339), ExpiresAt: r.ExpiresAt.Format(time.RFC3339)}
	if r.Scope == readmodel.AgentChatMarked {
		out.TargetGID, out.MarkedGIDs = "", r.MarkedGIDs
	}
	return out
}

func (w *activityWait) lookLocal(ctx context.Context, out *Waited[LocalActivityItem]) error {
	if !w.in.Waits(WaitLocal) {
		return nil
	}
	// the revision before the rows: what is written while they are read is seen next time
	rev, err := w.Source.DeskRev(ctx)
	if err != nil || rev == w.localRev {
		return err
	}
	*out, w.local, err = readOn(w.local, func(after int64) (waitPage[LocalActivityItem], error) {
		p, err := w.Source.LocalActivity(ctx, LocalActivityInput{After: &after, Limit: LocalActivityMaxLimit, Projects: w.in.Projects})
		return waitPage[LocalActivityItem](p), err
	}, w.wakes, func(it LocalActivityItem) int64 { return it.Seq })
	w.localRev = rev
	return err
}

func (w *activityWait) lookAsana(ctx context.Context, out *Waited[AsanaChangeItem]) error {
	if !w.in.Waits(WaitAsana) {
		return nil
	}
	rev, err := w.Source.AsanaChangesRev(ctx)
	if err != nil || rev == w.asanaRev {
		return err
	}
	*out, w.asana, err = readOn(w.asana, func(after int64) (waitPage[AsanaChangeItem], error) {
		p, err := w.Source.AsanaChanges(ctx, AsanaChangesInput{After: &after, Limit: AsanaChangesMaxLimit, Projects: w.in.Projects})
		return waitPage[AsanaChangeItem](p), err
	}, func(AsanaChangeItem) bool { return true }, func(it AsanaChangeItem) int64 { return it.Seq })
	if err == nil && !out.HasMore {
		// every row up to rev was read or is gone: with none kept (another account) the gap
		// is not told again and again
		w.asana = max(w.asana, rev)
	}
	w.asanaRev = rev
	return err
}

// waitPage is a page of either source.
type waitPage[T any] struct {
	Items     []T
	NextAfter int64
	HasMore   bool
	Gap       bool
}

// readOn reads the pages after seq after until there is none left, or there is more to
// return than waitMaxItems: the rows keep keeps, and the seq read up to. It does not stop
// at a page with no such row: the revision will not change again for those behind it.
func readOn[T any](after int64, read func(after int64) (waitPage[T], error), keep func(T) bool, seq func(T) int64) (Waited[T], int64, error) {
	out := Waited[T]{Items: []T{}}
	for {
		p, err := read(after)
		if err != nil {
			return out, after, err
		}
		out.Gap = out.Gap || p.Gap
		for _, it := range slices.Backward(p.Items) { // (oldest first)
			if !keep(it) {
				continue
			}
			if len(out.Items) == waitMaxItems {
				out.HasMore = true
				after = seq(out.Items[len(out.Items)-1])
				slices.Reverse(out.Items)
				return out, after, nil
			}
			out.Items = append(out.Items, it)
		}
		after = p.NextAfter
		if !p.HasMore {
			slices.Reverse(out.Items)
			return out, after, nil
		}
	}
}

// wakes is whether a local row ends the wait (design-wait.md 4 章): the user's and the
// outcomes of approvals; with IncludeAgents the other agents' and the CLI's, never the
// agent's own nor asagao's.
func (w *activityWait) wakes(it LocalActivityItem) bool {
	switch {
	case w.in.Lane != "" && it.Lane != w.in.Lane:
		return false
	case isApprovalOutcome(it.Op), desk.IsPerson(it.By): // (the Chrome extension too: Issue #436)
		return true
	case it.By == desk.BySystem:
		return false
	case it.By == cutRunes(w.By, localActivityByRunes) && it.Lane == w.in.OwnLane:
		return false
	}
	return w.in.IncludeAgents
}

func isApprovalOutcome(op string) bool {
	switch desk.Action(op) {
	case desk.ActionApprovalSent, desk.ActionApprovalRejected, desk.ActionApprovalFailed, desk.ActionApprovalHeld:
		return true
	}
	return false
}
