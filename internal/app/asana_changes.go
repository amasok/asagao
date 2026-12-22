package app

import (
	"context"
	"math"
	"slices"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reading the record of the changes to my Asana tasks from outside (Issue #279,
// openspec/changes/archive/2026-12-16-watch-jsonl design-asana.md 3.1・6 章): what a sync found changed in my
// tasks (and in anyone's listed in a local project by reference, Issue #319) and the Asana
// writes dropped, by seq, so that a watcher passing next_after back reads every row once.
// The entry points (watch, task changes, list_task_changes) return
// AsanaChangesPage as it is.

// The limits of a read of the record.
const (
	AsanaChangesDefaultLimit = 100
	AsanaChangesMaxLimit     = 500
)

// AsanaChangesInput is what to read: the rows after a seq (After), or, without it, the
// newest Limit rows. Limit is 1 to AsanaChangesMaxLimit (the entry points default it to
// AsanaChangesDefaultLimit). Projects (gids) keeps only the rows of one of them, as
// LocalActivityInput.Projects does (Issue #292).
type AsanaChangesInput struct {
	After    *int64
	Limit    int
	Projects []string
}

// AsanaChangeItem is a row of the record as read from outside (3.1 章): gids, times and
// fixed names only. ProjectGIDs and Changed are of task_added・task_changed; WriteKind and
// DiscardID of write_dropped (the discard's id in outbox discarded). LocalProjectGIDs are
// the local projects that listed the task, or one above it, by reference then (Issue
// #319), left out for none: always there for a task not mine.
type AsanaChangeItem struct {
	Seq              int64    `json:"seq"`
	At               string   `json:"at"`
	Op               string   `json:"op"`
	TaskGID          string   `json:"task_gid,omitempty"`
	ProjectGIDs      []string `json:"project_gids,omitzero"` // ([] for task_added・task_changed in no project)
	LocalProjectGIDs []string `json:"local_project_gids,omitempty"`
	Changed          []string `json:"changed,omitempty"`
	ModifiedAt       string   `json:"modified_at,omitempty"`
	WriteKind        string   `json:"write_kind,omitempty"`
	DiscardID        int64    `json:"discard_id,omitempty"`
}

// AsanaChangesPage is a read of the record, in the form of LocalActivityPage: Items newest
// first, NextAfter to pass as the next After, HasMore when rows after those follow, Gap
// when rows after the After given were dropped before they were read (more than
// store.AsanaChangesKept, another account, or the store made again).
type AsanaChangesPage struct {
	Items     []AsanaChangeItem `json:"items"`
	NextAfter int64             `json:"next_after"`
	HasMore   bool              `json:"has_more"`
	Gap       bool              `json:"gap"`
}

// Check refuses what AsanaChanges cannot read: a limit out of 1 to AsanaChangesMaxLimit, a
// negative after. The entry points may call it before they open the store.
func (in AsanaChangesInput) Check() error {
	switch {
	case in.Limit < 1 || in.Limit > AsanaChangesMaxLimit:
		return i18n.Errorf(tActivityLimit, AsanaChangesMaxLimit, in.Limit)
	case in.After != nil && *in.After < 0:
		return i18n.Errorf(tActivityAfterNeg, *in.After)
	}
	return CheckActivityProjects(in.Projects)
}

// AsanaChanges reads the record as in says. Nothing is read when in is wrong.
func (q Query) AsanaChanges(ctx context.Context, in AsanaChangesInput) (AsanaChangesPage, error) {
	out := AsanaChangesPage{Items: []AsanaChangeItem{}}
	if err := in.Check(); err != nil {
		return out, err
	}
	var rows []readmodel.AsanaChange
	if in.After != nil {
		after := *in.After
		page, err := q.AsanaChangesAfter(ctx, after, in.Limit)
		if err != nil {
			return out, err
		}
		if after > page.MaxID { // the store was made again: from its start
			after, out.Gap = 0, true
			if page, err = q.AsanaChangesAfter(ctx, 0, in.Limit); err != nil {
				return out, err
			}
		} else {
			out.Gap = after < page.Dropped
		}
		out.HasMore, out.NextAfter = page.HasMore, after
		if len(page.Rows) > 0 { // (past the rows not kept too)
			out.NextAfter = page.Rows[len(page.Rows)-1].ID
		}
		for _, c := range page.Rows {
			if rowIn(c.ProjectGIDs, c.LocalProjectGIDs, in.Projects) {
				rows = append(rows, c)
			}
		}
	} else {
		// the newest rows and where to go on from
		page, err := q.AsanaChangesAfter(ctx, 0, 0)
		if err != nil {
			return out, err
		}
		for _, c := range page.Rows {
			if rowIn(c.ProjectGIDs, c.LocalProjectGIDs, in.Projects) {
				rows = append(rows, c)
			}
		}
		rows = rows[max(0, len(rows)-in.Limit):]
		out.NextAfter = page.MaxID
	}
	for _, c := range slices.Backward(rows) {
		out.Items = append(out.Items, AsanaChangeItem{Seq: c.ID, At: c.At, Op: c.Op, TaskGID: c.TaskGID,
			ProjectGIDs: itemProjects(c), LocalProjectGIDs: c.LocalProjectGIDs, Changed: c.Changed, ModifiedAt: c.ModifiedAt, WriteKind: c.WriteKind,
			DiscardID: c.DiscardID})
	}
	return out, nil
}

// itemProjects are c's project gids as AsanaChangeItem gives them: always there for
// task_added・task_changed ([] for a task in no project, 3.1 章), only when there are some
// for the other ops.
func itemProjects(c readmodel.AsanaChange) []string {
	switch {
	case c.Op == readmodel.AsanaChangeTaskAdded || c.Op == readmodel.AsanaChangeTaskChanged:
		if c.ProjectGIDs == nil {
			return []string{}
		}
		return c.ProjectGIDs
	case len(c.ProjectGIDs) == 0:
		return nil
	}
	return c.ProjectGIDs
}

// AsanaChangesRev is the newest seq the record ever gave (0: none), to look cheaply for
// new rows (watch, 3.2 章): it changes when a row is recorded.
func (q Query) AsanaChangesRev(ctx context.Context) (int64, error) {
	page, err := q.AsanaChangesAfter(ctx, math.MaxInt64, 1)
	if err != nil {
		return 0, err
	}
	return page.MaxID, nil
}
