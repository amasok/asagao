package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The projects a row of the local activity, or of the record of the Asana changes, is of
// (Issue #292, openspec/changes/archive/2026-12-18-approval-events design.md 5 章): decided when the row is
// written, from the task's own project or, for a task in none (a subtask), from its
// parents'. They are gids only.

// maxProjectHops is how many tasks taskProjectsTx looks at, the task and its parents
// (design 5.2: 8 段まで).
const maxProjectHops = 8

// taskProjectsTx returns the projects of task g: a local task's (desk:) project, an Asana
// task's ("local:" as the gid Asana gave it, when known) memberships in the cache; for a
// task in none, those of the first of its parents that has some (a local task placed on an
// Asana task goes on to that task). nil when none is found (a task not there, no parent),
// an error only when the SQL fails.
func taskProjectsTx(ctx context.Context, q dbQuerier, g string) ([]string, error) {
	for i := 0; i < maxProjectHops && g != ""; i++ {
		if gid.IsDesk(g) {
			var project, parent string
			err := q.QueryRowContext(ctx, "SELECT project_gid, parent_gid FROM desk_tasks WHERE gid = ?", g).Scan(&project, &parent)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			} else if err != nil {
				return nil, err
			}
			if project != "" {
				return []string{project}, nil
			}
			g = parent
			continue
		}
		real, err := resolveLocal(ctx, q, g)
		if err != nil {
			return nil, err
		}
		g = real
		ps, err := queryStrings(ctx, q, "SELECT project_gid FROM task_memberships WHERE task_gid = ? ORDER BY project_gid", g)
		if err != nil || len(ps) > 0 {
			return ps, err
		}
		var parent string
		err = q.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", g).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		g = parent
	}
	return nil, nil
}

// subjectProjectsTx returns the projects of what an outbox entry of kind k on g (its
// task_gid) is about: a task's (taskProjectsTx), a project itself, a section's project;
// nil for anything else (a tag, a notification, a GitHub item).
func subjectProjectsTx(ctx context.Context, q dbQuerier, k outbox.Kind, g string) ([]string, error) {
	if g == "" {
		return nil, nil
	}
	switch outbox.SubjectOf(k) {
	case outbox.SubjectTask, outbox.SubjectNewTask:
		return taskProjectsTx(ctx, q, g)
	case outbox.SubjectProject:
		return []string{g}, nil
	case outbox.SubjectSection:
		return queryStrings(ctx, q, "SELECT project_gid FROM sections WHERE gid = ?", g)
	}
	return nil, nil
}

// rowProjects decides the projects of an activity row of action on target in project
// (design 5.1): project when there is one, else for a task's row the task's
// (taskProjectsTx); with those of where it was sent (sentTo: the Asana task made, or the
// project).
func rowProjects(ctx context.Context, q dbQuerier, action desk.Action, target, project, sentTo string) ([]string, error) {
	var out []string
	what := desk.ActivityTarget(action, target, project)
	switch {
	case project != "":
		out = append(out, project)
	case what == desk.TargetTask && target != "":
		ps, err := taskProjectsTx(ctx, q, target)
		if err != nil {
			return nil, err
		}
		out = append(out, ps...)
	}
	switch {
	case sentTo == "":
	case what == desk.TargetProject:
		out = addProjects(out, sentTo)
	default:
		ps, err := taskProjectsTx(ctx, q, sentTo)
		if err != nil {
			return nil, err
		}
		out = addProjects(out, ps...)
	}
	return nonNilStrings(out), nil
}

// addProjects adds to out those of ps it does not have yet.
func addProjects(out []string, ps ...string) []string {
	for _, p := range ps {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
