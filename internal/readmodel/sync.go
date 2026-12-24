package readmodel

import (
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// What one sync, one project opened or a fetch of a task's details did, and the errors and
// messages of Asana that the entry points show (Issue #121): they are here, not in
// internal/sync, so that the entry points read them without knowing the sync.

// SyncOptions is what one sync is asked to do (app.Remote.Sync).
type SyncOptions struct {
	// ForceFull fetches everything in the retention window (a full sync).
	ForceFull bool
	// DeferCompleted leaves the completed tasks of what is fetched for the first time to
	// FetchCompleted (SyncResult.CompletedPending), so the incomplete ones are shown first.
	DeferCompleted bool
	// PullOnly only fetches: queued changes stay in the outbox.
	PullOnly bool
	// Interactive is a sync the user asked for (TUI r, asagao sync): GitHub is synced even
	// less than a minute after the last (the automatic syncs and MCP's sync skip it then).
	Interactive bool
	// Progress receives human-readable progress messages (nil: none).
	Progress func(format string, args ...any)
	// BeginSend is asked before anything is sent (nil: it always may be): ok false means
	// that asagao is ending, and nothing is sent any more (ErrEnding); end is called once
	// that sending is over (Issue #368).
	BeginSend func() (end func(), ok bool)
}

// Sending asks BeginSend before something is sent: ErrEnding when nothing may be, else end,
// to call once it is over (never nil).
func (o SyncOptions) Sending() (end func(), err error) {
	if o.BeginSend == nil {
		return func() {}, nil
	}
	end, ok := o.BeginSend()
	if !ok {
		return func() {}, ErrEnding
	}
	return end, nil
}

// PlaceError is an error of a place's service (app.Remote): its text is the error's, and
// errors.Is and errors.As look at the error.
type PlaceError struct {
	Place gid.Place
	Err   error
}

func (e *PlaceError) Error() string { return e.Err.Error() }
func (e *PlaceError) Unwrap() error { return e.Err }

// ErrorIn reports whether err is target (errors.Is) and of which place: the place of the
// PlaceError it is wrapped in, or PlaceUnknown when it is not wrapped in one.
func ErrorIn(err, target error) (gid.Place, bool) {
	if !errors.Is(err, target) {
		return gid.PlaceUnknown, false
	}
	var pe *PlaceError
	if errors.As(err, &pe) {
		return pe.Place, true
	}
	return gid.PlaceUnknown, true
}

// IsErrorIn reports whether err is target (ErrorIn), of whichever place.
func IsErrorIn(err, target error) bool {
	_, ok := ErrorIn(err, target)
	return ok
}

// SyncResult is what one sync did.
type SyncResult struct {
	Full bool `json:"full"`
	// Poll: every project was fetched with modified_since (see PollInterval). Otherwise
	// projects were brought up to date from their events.
	Poll       bool       `json:"poll"`
	Events     int        `json:"events"`              // events read
	Fallbacks  int        `json:"fallbacks,omitempty"` // projects fetched again because their events could not be used
	Push       PushResult `json:"push"`
	Workspaces int        `json:"workspaces"`
	Projects   int        `json:"projects"` // projects whose tasks were synced
	// Listed is the projects only listed: their tasks are fetched once opened (#54).
	Listed int `json:"listed"`
	// LinkProjects is the Asana projects synced for the tasks listed in local projects by
	// reference; LinkProjectsOver how many more they would need, not synced (over the
	// limit; Issue #313, design.md 7 章).
	LinkProjects     int `json:"link_projects,omitempty"`
	LinkProjectsOver int `json:"link_projects_over,omitempty"`
	// CompletedPending: completed tasks of what was fetched for the first time are still to
	// fetch (Syncer.DeferCompleted): call FetchCompleted.
	CompletedPending bool `json:"completed_pending,omitempty"`
	// Requests is how many HTTP requests were sent to Asana (if the client counts them).
	Requests int64 `json:"requests"`
	Tasks    int   `json:"tasks"`
	Pruned   int64 `json:"pruned"`
	// OrderPending: sections and parents whose order (#51) Asana could not give: the
	// next sync lists them again.
	OrderPending int `json:"order_pending,omitempty"`
	// Skipped is the projects this sync could not bring up to date (#222): Asana refused
	// them (403), no longer has them (404), or did not answer for them (5xx, 429 after the
	// retries). The others were synced; the next sync tries these again.
	Skipped  []SkippedProject `json:"skipped,omitempty"`
	Duration time.Duration    `json:"duration_ns"`
	// Providers is what the places other than Asana did (GitHub, #104); none when no
	// other place is in use.
	Providers []PlaceSyncResult `json:"providers,omitempty"`
}

// Remaining is how many changes the sync left queued, of every place: Asana's
// (Push.Remaining) and the other places' (Providers[].Push.Remaining). A sync that only
// pulls says with it what it did not send (Issue #272).
func (r SyncResult) Remaining() int {
	n := r.Push.Remaining
	for _, p := range r.Providers {
		if p.Push != nil {
			n += p.Push.Remaining
		}
	}
	return n
}

// Why a sync skipped a project (SkippedProject.Reason).
const (
	SkipForbidden   = "forbidden"    // 403: not ours to see any more
	SkipNotFound    = "not_found"    // 404: gone
	SkipRateLimited = "rate_limited" // 429 after the retries
	SkipServerError = "server_error" // 5xx after the retries
)

// SkippedProject is a project a sync skipped (SyncResult.Skipped).
type SkippedProject struct {
	GID    string `json:"gid"`
	Name   string `json:"name"`
	Status int    `json:"status"` // the HTTP status Asana answered
	Reason string `json:"reason"` // Skip*
}

// OpenResult is what OpenProject did.
type OpenResult struct {
	// State is the project's tasks state afterwards (Tasks*).
	State string `json:"state"`
	// Fetched: tasks were fetched now (otherwise they were cached already).
	Fetched bool `json:"fetched"`
	// Tasks is how many tasks (and subtasks) were fetched, each counted once.
	Tasks    int   `json:"tasks"`
	Requests int64 `json:"requests"`
}

// AttachmentsError means a task's details were refreshed except for its attachments.
type AttachmentsError struct{ Err error }

func (e *AttachmentsError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the message in l.
func (e *AttachmentsError) Localize(l i18n.Lang) string {
	return i18n.Message(l, i18n.Errorf(tAttachments, e.Err))
}
func (e *AttachmentsError) Unwrap() error { return e.Err }

// TemplatePlanError is a 402 for templates: the workspace's plan lacks them.
type TemplatePlanError struct {
	Feature string
	Err     error
}

func (e *TemplatePlanError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the message in l.
func (e *TemplatePlanError) Localize(l i18n.Lang) string {
	return tTemplatePlan.F(l, planFeatures[e.Feature].In(l))
}
func (e *TemplatePlanError) Unwrap() error { return e.Err }

// InboxUnavailableMessage explains in l why the inbox shows recent updates
// instead, and what to do about it. scopes is config auth.scopes (empty: full permissions).
// sync's output has an English copy (internal/cli/sync.go inboxUnavailableLine): change both.
func InboxUnavailableMessage(l i18n.Lang, st InboxState, scopes []string) string {
	switch st.Status {
	case InboxOK:
		return ""
	case "":
		return tInboxNotYet.In(l)
	case InboxForbidden:
		if len(scopes) > 0 && !slices.Contains(scopes, "notifications:read") {
			return tInboxNoScope.In(l)
		}
		return tInboxForbidden.In(l)
	case InboxPayment:
		return tInboxPayment.In(l)
	}
	return tInboxFailed.F(l, st.Error)
}

// InboxReadOnlyMessage explains in l that notifications cannot be marked read / unread,
// and what to do about it. scopes is config auth.scopes.
func InboxReadOnlyMessage(l i18n.Lang, scopes []string) string {
	if len(scopes) > 0 && !slices.Contains(scopes, "notifications:write") {
		return tInboxRONoScope.In(l)
	}
	return tInboxROForbid.In(l)
}
