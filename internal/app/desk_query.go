package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reading the desk with the cache (design.md 1 章 "読み取りの合わせ方"): Query decides by the
// gid's prefix and by where whether it reads the cache, the desk or both. The entry points
// call these instead of the cache's reads when the desk may be in what they show.

// DeskQueryStore is the part of the store the reads of the desk need. *store.Store
// satisfies it.
type DeskQueryStore interface {
	DeskTasks(ctx context.Context, f readmodel.TaskFilter) ([]readmodel.TaskSummary, error)
	DeskTask(ctx context.Context, g string) (readmodel.TaskDetail, error)
	DeskTaskRecord(ctx context.Context, g string) (readmodel.DeskTaskRow, error)
	DeskMemoTask(ctx context.Context, g string) (string, error)
	DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error)
	DeskProject(ctx context.Context, g string) (readmodel.ProjectView, error)
	DeskProjectOverview(ctx context.Context, g string) (readmodel.ProjectOverview, error)
	DeskActivity(ctx context.Context, afterID int64, limit int) ([]readmodel.DeskActivity, error)
	DeskRev(ctx context.Context) (int64, error)
	DeskCounts(ctx context.Context) (readmodel.DeskCounts, error)
}

// Where says which tasks a list or a search reads: Asana's (the cache), the local-only
// ones (the desk), or both.
type Where string

const (
	WhereAsana Where = "asana"
	WhereLocal Where = "local"
	WhereAll   Where = "all"
)

// Defaults of where: a list shows Asana's tasks as it did before the desk (its output does
// not change), a search finds the local-only ones too.
const (
	ListWhere   = WhereAsana
	SearchWhere = WhereAll
)

// ParseWhere reads where as the entry points take it ("" is def).
func ParseWhere(s string, def Where) (Where, error) {
	switch w := Where(strings.ToLower(strings.TrimSpace(s))); w {
	case "":
		return def, nil
	case WhereAsana, WhereLocal, WhereAll:
		return w, nil
	}
	return "", &FieldError{Field: "where", Err: fmt.Errorf("asana, local, all のどれかです: %q", s)}
}

// TaskList is a list or a search of tasks: the filter (as the cache reads it), where, and
// whether the filter's assignee is only the entry point's default (me), not one asked for.
// The local-only tasks have no assignee: a default one does not filter them, one asked for
// leaves them all out (as a tag or a custom field does).
type TaskList struct {
	Filter            readmodel.TaskFilter
	Where             Where
	AssigneeDefaulted bool
}

// ListTasksWhere reads the tasks of in: the cache's (ListTasks), the desk's, or both (the
// cache's first; by change time when the filter sorts by it), at most Filter.Limit of
// them. A filter on a local-only project, section or parent reads the desk only, whatever
// where says (it has no Asana tasks).
func (q Query) ListTasksWhere(ctx context.Context, in TaskList) ([]readmodel.TaskSummary, error) {
	f, where := in.Filter, in.Where
	if where == "" {
		where = ListWhere
	}
	if gid.IsDesk(f.ProjectGID) || gid.IsDesk(f.SectionGID) || gid.IsDesk(f.ParentGID) {
		where = WhereLocal
	}
	var asana, local []readmodel.TaskSummary
	var err error
	if where != WhereLocal {
		if asana, err = q.ListTasks(ctx, f); err != nil {
			return nil, err
		}
	}
	if where != WhereAsana && q.Desk != nil {
		df := f
		if in.AssigneeDefaulted {
			df.AssigneeGID = ""
		}
		if local, err = q.Desk.DeskTasks(ctx, df); err != nil {
			return nil, err
		}
	}
	out := append(asana, local...)
	if f.SortByModified && len(asana) > 0 && len(local) > 0 {
		slices.SortStableFunc(out, func(a, b readmodel.TaskSummary) int {
			return modifiedTime(b).Compare(modifiedTime(a)) // newest first
		})
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func modifiedTime(t readmodel.TaskSummary) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, t.ModifiedAt)
	return at
}

// TaskRead is a task as get_task shows it, by any gid: the cache's task, a local-only one,
// or, for the gid of a local-only task that was sent to Asana, the Asana task it became.
type TaskRead struct {
	// Task is the task (nil when the gid was sent to Asana as MovedTo and that task is not
	// in the cache: the entry point fetches it, or says where it went).
	Task *readmodel.TaskDetail
	// MovedTo is the Asana task a local-only task was sent as ("" otherwise).
	MovedTo string
	// MemoTask is the local-only task that holds the comments left on the desk when the
	// task was sent ("" for none).
	MemoTask string
	// Note says what the entry point shows next to the task: that the gid was sent to
	// Asana, or is being sent.
	Note string
}

// ReadTask reads the task g. A desk: gid is read from the desk only (never asked of
// Asana); one sent to Asana reads the Asana task it became, with a note.
func (q Query) ReadTask(ctx context.Context, g string) (TaskRead, error) {
	if !gid.IsDesk(g) {
		d, err := q.GetTask(ctx, g)
		return TaskRead{Task: d}, err
	}
	if q.Desk == nil {
		return TaskRead{}, errNoDesk
	}
	row, err := q.Desk.DeskTaskRecord(ctx, g)
	if err != nil {
		return TaskRead{}, err
	}
	var out TaskRead
	if out.MemoTask, err = q.Desk.DeskMemoTask(ctx, g); err != nil {
		return TaskRead{}, err
	}
	switch {
	case row.SentTo == "":
	case gid.IsLocal(row.SentTo):
		out.Note = fmt.Sprintf("%s is being sent to Asana as %s; it is no longer local-only (changes to it wait for the sync)", g, row.SentTo)
	default:
		out.MovedTo = row.SentTo
		out.Note = fmt.Sprintf("%s was sent to Asana as %s; use %s from now on", g, row.SentTo, row.SentTo)
		if out.MemoTask != "" {
			out.Note += fmt.Sprintf(" (the comments kept on this computer are on local-only task %s)", out.MemoTask)
		}
		d, err := q.GetTask(ctx, row.SentTo)
		if errors.Is(err, readmodel.ErrNotFound) {
			return out, nil
		} else if err != nil {
			return TaskRead{}, err
		}
		out.Task = d
		return out, nil
	}
	d, err := q.Desk.DeskTask(ctx, g)
	if err != nil {
		return TaskRead{}, err
	}
	out.Task = &d
	return out, nil
}

// ProjectsWithDesk lists the projects as ListProjectsInTeam does, and after them the
// local-only ones (Place is gid.PlaceDesk). A team filters the local-only ones out (they
// are in no team).
func (q Query) ProjectsWithDesk(ctx context.Context, memberOnly bool, team string) ([]readmodel.ProjectView, error) {
	ps, err := q.ListProjectsInTeam(ctx, memberOnly, team)
	if err != nil || team != "" || q.Desk == nil {
		return ps, err
	}
	local, err := q.Desk.DeskProjects(ctx)
	if err != nil {
		return nil, err
	}
	return append(ps, local...), nil
}

// ResolveProjectWhere resolves a project for a list or a search: a desk: gid as it is; a
// name among the Asana projects (WhereAsana), the local-only ones (WhereLocal), or the
// Asana ones and then, when none matches, the local-only ones (WhereAll).
func (q Query) ResolveProjectWhere(ctx context.Context, arg string, where Where) (string, error) {
	if gid.IsDesk(arg) {
		return arg, nil
	}
	if where == WhereLocal {
		if q.Desk == nil {
			return "", errNoDesk
		}
		ps, err := q.Desk.DeskProjects(ctx)
		if err != nil {
			return "", err
		}
		return resolveDeskProject(ps, arg)
	}
	g, err := q.ResolveProject(ctx, arg)
	if where != WhereAll || err == nil || !errors.Is(err, readmodel.ErrNotFound) || q.Desk == nil {
		return g, err
	}
	ps, derr := q.Desk.DeskProjects(ctx)
	if derr != nil {
		return "", derr
	}
	if dg, derr := resolveDeskProject(ps, arg); derr == nil {
		return dg, nil
	}
	return "", err
}
