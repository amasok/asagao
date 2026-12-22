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

// linkedProjectsTx returns the local projects that task g, or one of its parents, is listed
// in by reference (desk_links), sorted, each once; nil for none (Issue #319,
// openspec/changes/archive/2026-12-22-local-project-gids design.md 4 章). Unlike taskProjectsTx, it gathers those of
// every task on the way up (maxProjectHops of them). A local task in a local project has
// none. The Asana task need not be in the cache.
func linkedProjectsTx(ctx context.Context, q dbQuerier, g string) ([]string, error) {
	hops := maxProjectHops
	for ; gid.IsDesk(g); hops-- {
		if hops == 0 {
			return nil, nil
		}
		var project, parent string
		err := q.QueryRowContext(ctx, "SELECT project_gid, parent_gid FROM desk_tasks WHERE gid = ?", g).Scan(&project, &parent)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && project != "") {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		g = parent
	}
	if g == "" || hops == 0 {
		return nil, nil
	}
	real, err := resolveLocal(ctx, q, g)
	if err != nil {
		return nil, err
	}
	return queryStrings(ctx, q, linkedProjectsSQL, real, hops)
}

// linkedProjectsSQL finds the local projects listing the Asana task ?1 or one above it, ?2
// tasks in all. A pull runs it for each task: CROSS JOIN keeps SQLite from reading
// desk_links whole, in the order of its projects, instead of looking up the few tasks of up
// (design 5.4).
const linkedProjectsSQL = `WITH RECURSIVE up(gid, hop) AS (
	VALUES(?1, 1)
	UNION SELECT t.parent_gid, hop + 1 FROM up CROSS JOIN tasks t ON t.gid = up.gid WHERE t.parent_gid <> '' AND hop < ?2)
	SELECT DISTINCT l.project_gid FROM up CROSS JOIN desk_links l ON l.task_gid = up.gid ORDER BY l.project_gid`

// anyLinksTx reports whether any Asana task is listed in a local project by reference: when
// none is, a pull does not look for them task by task (design 5.4).
func anyLinksTx(ctx context.Context, q dbQuerier) (bool, error) {
	var any bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM desk_links)").Scan(&any)
	return any, err
}

// subjectLinkedTx is linkedProjectsTx for what an outbox entry of kind k on g is about: nil
// for what is not a task.
func subjectLinkedTx(ctx context.Context, q dbQuerier, k outbox.Kind, g string) ([]string, error) {
	switch outbox.SubjectOf(k) {
	case outbox.SubjectTask, outbox.SubjectNewTask:
		return linkedProjectsTx(ctx, q, g)
	}
	return nil, nil
}

// rowLocalProjects decides the local_project_gids of an activity row (Issue #319, design 6
// 章), as rowProjects does its projects: a task's row without a project of its own has the
// linkedProjectsTx of the task, and a task sent those of the Asana task made. A row with
// project (link_task and the like, a task in a local project) has none of target's.
func rowLocalProjects(ctx context.Context, q dbQuerier, action desk.Action, target, project, sentTo string) ([]string, error) {
	if desk.ActivityTarget(action, target, project) != desk.TargetTask {
		return []string{}, nil
	}
	var out []string
	if project == "" {
		ps, err := linkedProjectsTx(ctx, q, target)
		if err != nil {
			return nil, err
		}
		out = ps
	}
	if sentTo != "" {
		ps, err := linkedProjectsTx(ctx, q, sentTo)
		if err != nil {
			return nil, err
		}
		out = mergeSorted(out, ps)
	}
	return nonNilStrings(out), nil
}

// mergeSorted is a and b as one sorted list, each gid once.
func mergeSorted(a, b []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b))))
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
