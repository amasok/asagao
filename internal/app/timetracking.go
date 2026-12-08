package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/timetrack"
	"github.com/amasok/asagao/internal/readmodel"
)

// TimeTrackingStore is the part of the local cache that the time tracking use case needs.
// *store.Store satisfies it.
type TimeTrackingStore interface {
	Me(ctx context.Context) (readmodel.UserRef, error)
	PlanRefusedAt(ctx context.Context, feature, workspaceGID string) (time.Time, bool, error)
	TaskWorkspace(ctx context.Context, taskGID string) (string, error)
	WorkspaceGIDs(ctx context.Context) ([]string, error)
	TimeEntries(ctx context.Context, taskGID string) (readmodel.TimeEntries, error)
	TimeEntryTask(ctx context.Context, gid string) (string, error)
	AddTimeEntryLocal(ctx context.Context, taskGID string, minutes int, enteredOn string, me readmodel.UserRef, now time.Time) (string, error)
	UpdateTimeEntryLocal(ctx context.Context, gid string, minutes int, enteredOn string, now time.Time) error
	DeleteTimeEntryLocal(ctx context.Context, gid string, now time.Time) error
}

// TimeTracking is the use case of the time tracking entries of tasks (#6): the time worked
// on a task, recorded per day. Asana offers it on paid plans only: for plan.RecheckAfter after it
// refused it in a workspace (402) the writes there return an *ErrPlanUnavailable, and
// while it is refused in every workspace Available is false.
type TimeTracking struct {
	Store TimeTrackingStore
	Clock Clock
}

// Available reports whether time tracking can be offered: it is unless Asana refused it
// (recently) in every workspace.
func (t *TimeTracking) Available(ctx context.Context) bool {
	return planAnywhere(ctx, t.Store, plan.TimeTracking, t.Clock())
}

// AvailableFor returns an *ErrPlanUnavailable while Asana's 402 for time tracking in the
// workspace of taskGID still hides it.
func (t *TimeTracking) AvailableFor(ctx context.Context, taskGID string) error {
	if err := needOp(capability.OpTimeTracking, "time tracking", taskGID); err != nil {
		return err
	}
	ws, err := t.Store.TaskWorkspace(ctx, taskGID)
	if err != nil {
		return err
	}
	return t.off(ctx, ws)
}

func (t *TimeTracking) off(ctx context.Context, ws string) error {
	return planOffered(ctx, t.Store, plan.TimeTracking, ws, t.Clock())
}

// List returns a task's entries in the cache (fetching them is the sync engine's).
func (t *TimeTracking) List(ctx context.Context, taskGID string) (readmodel.TimeEntries, error) {
	if err := needOp(capability.OpTimeTracking, "time tracking", taskGID); err != nil {
		return readmodel.TimeEntries{}, err
	}
	return t.Store.TimeEntries(ctx, taskGID)
}

// ParseDuration reads a duration as the entry points accept it ("90", "1h30m", "1.5h",
// "1:30") in minutes.
func ParseDuration(s string) (int, error) { return timetrack.ParseDuration(s) }

// FormatDuration writes minutes as "1h30m".
func FormatDuration(minutes int) string { return timetrack.Format(minutes) }

func (t *TimeTracking) day(s string) (string, error) {
	if s == "" {
		s = "today"
	}
	d, err := dates.Parse(s, t.Clock())
	if err != nil {
		return "", &FieldError{Field: "date", Err: err}
	}
	return d, nil
}

// Add records the time duration (as ParseDuration reads it) on taskGID for day (as the due
// dates are written; "" is today), as me, locally and queued in the outbox. It returns the
// entry's local gid.
func (t *TimeTracking) Add(ctx context.Context, taskGID, duration, day string) (string, error) {
	if err := t.AvailableFor(ctx, taskGID); err != nil {
		return "", err
	}
	minutes, err := timetrack.ParseDuration(duration)
	if err != nil {
		return "", &FieldError{Field: "duration", Err: err}
	}
	on, err := t.day(day)
	if err != nil {
		return "", err
	}
	me, err := t.Store.Me(ctx)
	if err != nil {
		return "", err
	}
	return t.Store.AddTimeEntryLocal(ctx, taskGID, minutes, on, me, t.Clock())
}

// Edit changes an entry's duration and/or day ("" keeps it), locally and queued.
func (t *TimeTracking) Edit(ctx context.Context, entryGID, duration, day string) error {
	cur, err := t.entry(ctx, entryGID)
	if err != nil {
		return err
	}
	if err := t.AvailableFor(ctx, cur.TaskGID); err != nil {
		return err
	}
	minutes, on := cur.DurationMinutes, cur.EnteredOn
	if duration != "" {
		if minutes, err = timetrack.ParseDuration(duration); err != nil {
			return &FieldError{Field: "duration", Err: err}
		}
	}
	if day != "" {
		if on, err = t.day(day); err != nil {
			return err
		}
	}
	return t.Store.UpdateTimeEntryLocal(ctx, entryGID, minutes, on, t.Clock())
}

// Delete deletes an entry, locally and queued (an entry not sent yet is just dropped).
func (t *TimeTracking) Delete(ctx context.Context, entryGID string) error {
	task, err := t.Store.TimeEntryTask(ctx, entryGID)
	if err != nil {
		return err
	}
	if err := t.AvailableFor(ctx, task); err != nil {
		return err
	}
	return t.Store.DeleteTimeEntryLocal(ctx, entryGID, t.Clock())
}

// PlanDelete is Delete without the delete (a dry run): the entry, or the error Delete
// would return (one not in the cache, the plan not offering time tracking). It writes
// nothing.
func (t *TimeTracking) PlanDelete(ctx context.Context, entryGID string) (readmodel.TimeEntryView, error) {
	e, err := t.entry(ctx, entryGID)
	if err != nil {
		return readmodel.TimeEntryView{}, err
	}
	if err := t.AvailableFor(ctx, e.TaskGID); err != nil {
		return readmodel.TimeEntryView{}, err
	}
	return e, nil
}

// Entry returns one entry in the cache (readmodel.ErrNotFound if it is not there).
func (t *TimeTracking) Entry(ctx context.Context, entryGID string) (readmodel.TimeEntryView, error) {
	return t.entry(ctx, entryGID)
}

func (t *TimeTracking) entry(ctx context.Context, gid string) (readmodel.TimeEntryView, error) {
	task, err := t.Store.TimeEntryTask(ctx, gid)
	if err != nil {
		return readmodel.TimeEntryView{}, err
	}
	es, err := t.Store.TimeEntries(ctx, task)
	if err != nil {
		return readmodel.TimeEntryView{}, err
	}
	for _, e := range es.Entries {
		if e.GID == gid {
			return e, nil
		}
	}
	return readmodel.TimeEntryView{}, readmodel.ErrNotFound
}
