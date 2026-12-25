package chromehost

import (
	"context"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/commitref"
	"github.com/amasok/asagao/internal/readmodel"
)

// The kinds of page.
const (
	pageTask    = "task"
	pageProject = "project"
	pageNone    = "none"
)

// pageData is what this computer has about the page of a URL: Task or Project, by its Kind.
type pageData struct {
	Kind    string        `json:"kind"`
	Task    *asanaTask    `json:"task,omitempty"`
	Project *asanaProject `json:"project,omitempty"`
}

// asanaTask is an Asana task with what is on it here. Its description and Asana's comments
// are not given: the page itself shows them.
type asanaTask struct {
	GID string `json:"gid"`
	// Kept: the task is in the cache. When it is not, Name is the one last known ("" for
	// none).
	Kept bool   `json:"kept"`
	Name string `json:"name"`
	// Project is the name of its first project, Parent its parent task's.
	Project string `json:"project,omitempty"`
	Parent  string `json:"parent,omitempty"`
	// Mine is what add_comment is to be given back (Issue #436).
	Mine mine `json:"mine"`
	attached
}

// asanaProject is an Asana project with what is local in it.
type asanaProject struct {
	GID  string `json:"gid"`
	Kept bool   `json:"kept"` // the project is in the cache
	Name string `json:"name"`
	// Sections have the incomplete local tasks placed in the project.
	Sections   []section `json:"sections"`
	TasksTotal int       `json:"tasks_total"`
	// Anchored are the Asana tasks of the project something local is on, the last changed
	// first.
	Anchored      []anchoredRow `json:"anchored"`
	AnchoredTotal int           `json:"anchored_total"`
}

// anchoredRow is an Asana task something local is on, in a list.
type anchoredRow struct {
	GID          string `json:"gid"`
	Name         string `json:"name"`
	Completed    bool   `json:"completed"`
	Subtasks     int    `json:"subtasks"`
	SubtasksDone int    `json:"subtasks_done"`
	Comments     int    `json:"comments"`
	Awaiting     bool   `json:"awaiting,omitempty"`
}

// page is what this computer has about the page the user looks at. A URL of a task in a
// project is the task's; with the argument of "project" (since version 2) it is the
// project's whose list is behind the task's detail, and no page when the URL names none.
func page(ctx context.Context, h *host, r request) (any, error) {
	var args struct {
		URL *string `json:"url"`
		Of  *string `json:"of"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return nil, err
	}
	if args.URL == nil || args.Of != nil && (r.v < 2 || *args.Of != pageProject) {
		return nil, CodeBadRequest
	}
	if args.Of != nil {
		g, ok := commitref.ProjectOfURL(*args.URL)
		if _, task := commitref.TaskGIDFromURL(*args.URL); !ok && !task {
			g, ok = commitref.ProjectGIDFromURL(*args.URL)
		}
		if !ok {
			return &pageData{Kind: pageNone}, nil
		}
		p, err := h.asanaProject(ctx, g)
		return &pageData{Kind: pageProject, Project: p}, err
	}
	if g, ok := commitref.TaskGIDFromURL(*args.URL); ok {
		t, err := h.asanaTask(ctx, r, g)
		return &pageData{Kind: pageTask, Task: t}, err
	}
	if g, ok := commitref.ProjectGIDFromURL(*args.URL); ok {
		p, err := h.asanaProject(ctx, g)
		return &pageData{Kind: pageProject, Project: p}, err
	}
	return &pageData{Kind: pageNone}, nil
}

func (h *host) asanaTask(ctx context.Context, r request, g string) (*asanaTask, error) {
	rd := h.store.Reader
	out := &asanaTask{GID: g}
	read, err := rd.Task(ctx, g)
	if err != nil && !errors.Is(err, readmodel.ErrNotFound) {
		return nil, err
	}
	on, err := rd.Anchored(ctx, g, maxComments)
	if err != nil {
		return nil, err
	}
	pulls, err := rd.Pulls(ctx, g)
	if err != nil {
		return nil, err
	}
	wrote, err := rd.CommentsMine(ctx, g)
	if err != nil {
		return nil, err
	}
	out.Mine = mine{Count: wrote.Count, Last: gidOut(wrote.Last)}
	name, awaiting := on.Name, false
	if t := read.Task; t != nil {
		out.Kept, name, awaiting = true, t.Name, t.AwaitingReply
		if len(t.Memberships) > 0 {
			out.Project = line(t.Memberships[0].ProjectName, maxName)
		}
		out.Parent = line(t.ParentName, maxName)
	}
	out.Name = line(name, maxName)
	l := r.language()
	comments := rows(on.Comments, maxComments, func(c readmodel.DeskCommentRow) comment {
		return commentOf(l, c.CreatedBy, c.CreatedAt, c.TextMD)
	})
	out.attached = attachedOf(on.Subtasks, comments, on.CommentsTotal, awaiting, pulls)
	return out, nil
}

func (h *host) asanaProject(ctx context.Context, g string) (*asanaProject, error) {
	rd := h.store.Reader
	out := &asanaProject{GID: g}
	var order []readmodel.SectionView
	switch o, err := rd.Project(ctx, g); {
	case err == nil:
		out.Kept, out.Name = true, line(o.Name, maxName)
		if order, err = rd.ProjectSections(ctx, g); err != nil {
			return nil, err
		}
	case !errors.Is(err, readmodel.ErrNotFound):
		return nil, err
	}
	tasks, err := h.openTasks(ctx, g)
	if err != nil {
		return nil, err
	}
	out.Sections, out.TasksTotal = sectionsOf(tasks, order, maxPlacedTasks), len(tasks)
	on, err := h.anchoredIn(ctx, g)
	if err != nil {
		return nil, err
	}
	out.Anchored, out.AnchoredTotal = rows(on, maxAnchored, anchoredRowOf), len(on)
	return out, nil
}

// openTasks are the incomplete local tasks right in project g (local, or Asana's).
func (h *host) openTasks(ctx context.Context, g string) ([]readmodel.TaskSummary, error) {
	open := false
	return h.store.Reader.Tasks(ctx, app.TaskList{Where: app.WhereLocal,
		Filter: readmodel.TaskFilter{ProjectGID: g, Completed: &open}})
}

// askGIDs is how many gids one read asks for: SQLite takes only so many values.
const askGIDs = 500

// anchoredIn are the tasks of Asana project g something local is on, the last changed first.
func (h *host) anchoredIn(ctx context.Context, g string) ([]readmodel.DeskAnchorSummary, error) {
	all, err := h.store.Reader.AnchorSummaries(ctx)
	if err != nil {
		return nil, err
	}
	var on []readmodel.DeskAnchorSummary
	for some := range slices.Chunk(all, askGIDs) {
		gids := make([]string, len(some))
		for i, a := range some {
			gids[i] = a.TaskGID
		}
		ts, err := h.store.Reader.Tasks(ctx, app.TaskList{Where: app.WhereAsana, Filter: readmodel.TaskFilter{ProjectGID: g, GIDs: gids}})
		if err != nil {
			return nil, err
		}
		in := make(map[string]bool, len(ts))
		for _, t := range ts {
			in[t.GID] = true
		}
		for _, a := range some {
			if in[a.TaskGID] {
				on = append(on, a)
			}
		}
	}
	return on, nil
}

func anchoredRowOf(a readmodel.DeskAnchorSummary) anchoredRow {
	return anchoredRow{GID: gidOut(a.TaskGID), Name: line(a.Name, maxName), Completed: a.Completed,
		Subtasks: a.Subtasks, SubtasksDone: a.Done, Comments: a.Comments, Awaiting: a.AwaitingReply}
}
