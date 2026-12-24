package chromehost

import (
	"context"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// localData is what is local on this computer, whatever page is open.
type localData struct {
	Projects      []localProject `json:"projects"`
	ProjectsTotal int            `json:"projects_total"`
	// Activity is what was done last, the newest first.
	Activity []activity `json:"activity"`
}

type localProject struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
	// Open is how many of its tasks are incomplete, the subtasks too (as the TUI counts).
	Open int `json:"open"`
}

func localProjectOf(p readmodel.ProjectView) localProject {
	return localProject{GID: gidOut(p.GID), Name: line(p.Name, maxName), Open: p.OpenTasks}
}

// activity is a thing done: who, what in a word or two, the name of what it was done to,
// and a note ("" for none).
type activity struct {
	By   string `json:"by"`
	Verb string `json:"verb"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	At   string `json:"at"`
}

func activityOf(l i18n.Lang, a readmodel.DeskActivity) activity {
	verb, note := format.DeskActivityVerb(l, a.Action)
	return activity{By: actor(l, a.By), Verb: line(verb, maxActor), Name: line(a.Name, maxName), Note: line(note, maxActor), At: when(a.At)}
}

func local(ctx context.Context, h *host, r request) (any, error) {
	if err := decodeArgs(r, &struct{}{}); err != nil {
		return nil, err
	}
	ps, err := h.store.Reader.DeskProjects(ctx)
	if err != nil {
		return nil, err
	}
	as, err := h.store.Reader.DeskActivity(ctx, maxActivity)
	if err != nil {
		return nil, err
	}
	l := r.language()
	return &localData{Projects: rows(ps, maxLocalProjects, localProjectOf), ProjectsTotal: len(ps),
		Activity: rows(as, maxActivity, func(a readmodel.DeskActivity) activity { return activityOf(l, a) })}, nil
}

// deskGIDOf is the argument gid of r, of something local.
func deskGIDOf(r request) (string, error) {
	var args struct {
		GID string `json:"gid"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return "", err
	}
	if !isDeskGID(args.GID) {
		return "", CodeBadRequest
	}
	return args.GID, nil
}

type projectData struct {
	localProject
	// Sections have its incomplete tasks: not the subtasks, which Open counts too.
	Sections   []section `json:"sections"`
	TasksTotal int       `json:"tasks_total"`
}

// project is a local project with its incomplete tasks.
func project(ctx context.Context, h *host, r request) (any, error) {
	g, err := deskGIDOf(r)
	if err != nil {
		return nil, err
	}
	ps, err := h.store.Reader.DeskProjects(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.GID != g {
			continue
		}
		tasks, err := h.openTasks(ctx, g)
		if err != nil {
			return nil, err
		}
		return &projectData{localProject: localProjectOf(p), Sections: sectionsOf(tasks, p.Sections, maxProjectTasks), TasksTotal: len(tasks)}, nil
	}
	return nil, CodeNotFound
}

// taskData is a local task, or where it went.
type taskData struct {
	// MovedTo is the Asana task it was sent as; nothing else is given then.
	MovedTo string     `json:"moved_to,omitempty"`
	Task    *localTask `json:"task,omitempty"`
}

type localTask struct {
	GID       string `json:"gid"`
	Name      string `json:"name"`
	Completed bool   `json:"completed"`
	Assignee  string `json:"assignee,omitempty"` // as taskRow's
	// Project and Section are the names of where it is, Parent the task it is under.
	Project  string     `json:"project,omitempty"`
	Section  string     `json:"section,omitempty"`
	Parent   *parentRef `json:"parent,omitempty"`
	Notes    string     `json:"notes"`
	NotesCut bool       `json:"notes_cut,omitempty"`
	attached
}

// parentRef is the task another is under: a local one, or Asana's.
type parentRef struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

func task(ctx context.Context, h *host, r request) (any, error) {
	g, err := deskGIDOf(r)
	if err != nil {
		return nil, err
	}
	rd := h.store.Reader
	read, err := rd.Task(ctx, g)
	if err != nil {
		return nil, err
	}
	if read.MovedTo != "" { // (read.Task is Asana's then: the page of it says what is here)
		if !isAsanaGID(read.MovedTo) { // GitHub's
			return nil, CodeNotFound
		}
		return &taskData{MovedTo: read.MovedTo}, nil
	}
	t := read.Task
	if t == nil {
		return nil, CodeNotFound
	}
	pulls, err := rd.Pulls(ctx, g)
	if err != nil {
		return nil, err
	}
	out := &localTask{GID: g, Name: line(t.Name, maxName), Completed: t.Completed, Assignee: assigneeOf(t.TaskSummary),
		Project: line(t.ProjectName, maxName)}
	out.Notes, out.NotesCut = cut(t.Notes, maxNotes)
	if len(t.Memberships) > 0 {
		m := t.Memberships[0]
		out.Project, out.Section = line(m.ProjectName, maxName), line(m.SectionName, maxName)
	}
	if t.ParentGID != "" {
		out.Parent = &parentRef{GID: gidOut(t.ParentGID), Name: line(t.ParentName, maxName)}
	}
	l := r.language()
	var said []readmodel.StoryView
	for _, s := range t.Stories {
		if s.Type == "comment" {
			said = append(said, s)
		}
	}
	newest := said[max(0, len(said)-maxComments):]
	out.attached = attachedOf(t.Subtasks, rows(newest, maxComments, func(s readmodel.StoryView) comment {
		by := ""
		if s.CreatedBy != nil {
			by = s.CreatedBy.Name // (of a local task: who wrote it, as the desk keeps it)
		}
		return commentOf(l, by, s.CreatedAt, s.Text)
	}), len(said), t.AwaitingReply, pulls)
	return &taskData{Task: out}, nil
}
