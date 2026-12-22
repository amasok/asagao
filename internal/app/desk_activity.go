package app

import (
	"context"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reading the local activity from outside (Issue #267, design 2・3・5.3 章): what was done to
// the local-only data, by seq (the activity row's id), so that a watcher passing next_after
// back reads every row once. The CLI (local activity) and MCP (list_local_activity) return
// LocalActivityPage as it is.

// The limits of a read of the local activity.
const (
	LocalActivityDefaultLimit = 100
	LocalActivityMaxLimit     = desk.ActivityKept
	// localActivityByRunes is the most characters of an item's by (an MCP client's name is
	// its own, of any length).
	localActivityByRunes = 64
)

// LocalActivityInput is what to read: after a seq (After), the rows written after a time
// (Since, for the first read only), or, with neither, the newest Limit rows. Limit is 1 to
// LocalActivityMaxLimit (the entry points default it to LocalActivityDefaultLimit).
// Projects (gids, from ResolveActivityProjects) keeps only the rows of one of them (Issue
// #292, design 6 章): with After, the rows read and not kept count as read (next_after
// goes past them, so a page may have fewer than Limit items and has_more); with Since or
// neither, the rows kept are cut to Limit.
type LocalActivityInput struct {
	After    *int64
	Since    *time.Time
	Limit    int
	Projects []string
}

// LocalActivityItem is an activity row as read from outside: its seq, when (as recorded),
// who, what (the store's action as it is) and the one gid it is about (desk.ActivityTarget)
// with its project, the projects it is of (Issue #292, design 5.1), where a send went, and
// an approval's id and kind. No name nor text (nor an approval's summary or reason).
type LocalActivityItem struct {
	Seq int64  `json:"seq"`
	At  string `json:"at,omitempty"`
	By  string `json:"by,omitempty"`
	// Lane is the lane of the TUI, MCP server or CLI that wrote it, an approval's row the
	// approval's (Issue #315); "" for none. An unchecked label: any agent may give any.
	Lane       string `json:"lane,omitempty"`
	Op         string `json:"op"`
	ApprovalID string `json:"approval_id,omitempty"`
	Kind       string `json:"kind,omitempty"`
	TaskGID    string `json:"task_gid,omitempty"`
	// CommentGID is the local comment (desk:) a comment's row is about (Issue #324): added,
	// changed, deleted or sent to Asana (never the Asana comment's gid); left out for others.
	CommentGID  string   `json:"comment_gid,omitempty"`
	SentTo      string   `json:"sent_to,omitempty"`
	SectionGID  string   `json:"section_gid,omitempty"`
	ProjectGID  string   `json:"project_gid,omitempty"`
	ProjectGIDs []string `json:"project_gids,omitzero"`
	// LocalProjectGIDs are the local projects that listed its Asana task, or one above its
	// task, by reference then (Issue #319), left out for none.
	LocalProjectGIDs []string `json:"local_project_gids,omitempty"`
	// Edited: an approval's row, of an approval a person changed before approving it
	// (Issue #294).
	Edited bool `json:"edited,omitempty"`
}

// LocalActivityPage is a read of the local activity: Items newest first, NextAfter to pass
// as the next After, HasMore when rows after those follow, Gap when rows after the After
// given were dropped before they were read (or the store was made again).
type LocalActivityPage struct {
	Items     []LocalActivityItem `json:"items"`
	NextAfter int64               `json:"next_after"`
	HasMore   bool                `json:"has_more"`
	Gap       bool                `json:"gap"`
}

// errActivityBoth refuses after and since given together.
var errActivityBoth = i18n.Errorf(tActivityBoth)

// Check refuses what LocalActivity cannot read: a limit out of 1 to LocalActivityMaxLimit,
// after and since together, a negative after. The entry points may call it before they
// open the store.
func (in LocalActivityInput) Check() error {
	switch {
	case in.Limit < 1 || in.Limit > LocalActivityMaxLimit:
		return i18n.Errorf(tActivityLimit, LocalActivityMaxLimit, in.Limit)
	case in.After != nil && in.Since != nil:
		return errActivityBoth
	case in.After != nil && *in.After < 0:
		return i18n.Errorf(tActivityAfterNeg, *in.After)
	}
	return CheckActivityProjects(in.Projects)
}

// ParseLocalActivitySince reads since as LocalActivityInput.Since takes it: an RFC 3339 time.
func ParseLocalActivitySince(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, i18n.Errorf(tActivitySinceBad, s)
	}
	return t, nil
}

// LocalActivity reads the local activity as in says (design 2 章). Nothing is read when in
// is wrong. Without the local-only data, there is no row and next_after is 0.
func (q Query) LocalActivity(ctx context.Context, in LocalActivityInput) (LocalActivityPage, error) {
	out := LocalActivityPage{Items: []LocalActivityItem{}}
	if err := in.Check(); err != nil {
		return out, err
	}
	if q.Desk == nil {
		return out, nil
	}
	var rows []readmodel.DeskActivity
	switch {
	case in.After != nil:
		after := *in.After
		page, err := q.Desk.DeskActivityAfter(ctx, after, in.Limit)
		if err != nil {
			return out, err
		}
		if after > page.MaxID { // the store was made again: from its start (design 2.4)
			after, out.Gap = 0, true
			if page, err = q.Desk.DeskActivityAfter(ctx, 0, in.Limit); err != nil {
				return out, err
			}
		} else {
			out.Gap = after < page.Dropped
		}
		out.HasMore, out.NextAfter = page.HasMore, after
		if len(page.Rows) > 0 { // (past the rows not kept too, Issue #292 design 6 章)
			out.NextAfter = page.Rows[len(page.Rows)-1].ID
		}
		for _, a := range page.Rows {
			if rowIn(activityProjects(a), a.LocalProjectGIDs, in.Projects) {
				rows = append(rows, a)
			}
		}
	case in.Since != nil:
		// every row kept, those written after since by their time (design 2.2)
		page, err := q.Desk.DeskActivityAfter(ctx, 0, 0)
		if err != nil {
			return out, err
		}
		for _, a := range page.Rows {
			if at, err := time.Parse(time.RFC3339Nano, a.At); err == nil && at.After(*in.Since) && rowIn(activityProjects(a), a.LocalProjectGIDs, in.Projects) {
				rows = append(rows, a)
			}
		}
		out.NextAfter = page.MaxID
		if len(rows) > in.Limit {
			rows, out.HasMore = rows[:in.Limit], true
			out.NextAfter = rows[len(rows)-1].ID
		}
	default:
		// the newest rows and where to go on from (as the TUI opens)
		page, err := q.Desk.DeskActivityAfter(ctx, 0, 0)
		if err != nil {
			return out, err
		}
		for _, a := range page.Rows {
			if rowIn(activityProjects(a), a.LocalProjectGIDs, in.Projects) {
				rows = append(rows, a)
			}
		}
		rows = rows[max(0, len(rows)-in.Limit):]
		out.NextAfter = page.MaxID
	}
	for _, a := range slices.Backward(rows) {
		out.Items = append(out.Items, localActivityItem(a))
	}
	return out, nil
}

// activityProjects are the projects of activity row a, never nil: as written, or for a row
// written before they were, its project (design 5.1).
func activityProjects(a readmodel.DeskActivity) []string {
	switch {
	case len(a.ProjectGIDs) > 0:
		return a.ProjectGIDs
	case a.ProjectGID != "":
		return []string{a.ProjectGID}
	}
	return []string{}
}

// localActivityItem is activity row a as LocalActivity returns it.
func localActivityItem(a readmodel.DeskActivity) LocalActivityItem {
	it := LocalActivityItem{Seq: a.ID, At: a.At, By: cutRunes(a.By, localActivityByRunes), Lane: a.Lane, Op: a.Action,
		ApprovalID: a.ApprovalID, Kind: a.ApprovalKind, SentTo: a.SentTo, ProjectGIDs: activityProjects(a),
		LocalProjectGIDs: a.LocalProjectGIDs, Edited: a.Edited, CommentGID: a.CommentGID}
	if a.ApprovalID != "" { // (an approval's row: its task, and its projects only, design 3.1)
		it.TaskGID = a.TargetGID
		return it
	}
	switch desk.ActivityTarget(desk.Action(a.Action), a.TargetGID, a.ProjectGID) {
	case desk.TargetProject:
		it.ProjectGID = a.TargetGID
		if it.ProjectGID == "" {
			it.ProjectGID = a.ProjectGID
		}
	case desk.TargetSection:
		it.SectionGID, it.ProjectGID = a.TargetGID, a.ProjectGID
	default:
		it.TaskGID, it.ProjectGID = a.TargetGID, a.ProjectGID
	}
	return it
}
