package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// Tasks is the task use cases.
type Tasks struct {
	Store TaskStore
	Text  RichText
	Clock Clock
	// Names looks an assignee the cache does not know up in Asana (nil: the cache only).
	Names NameFinder
	// Desk takes the tasks that are local-only (desk:), or are to be (desk_route.go).
	Desk *Desk
}

// resolveUser is the store's ResolveUser, and when the cache has no such user, it looks
// the name up in Asana (Names) and resolves it again with what was found. Not reaching
// Asana (offline) leaves the cache's answer.
func (t *Tasks) resolveUser(ctx context.Context, arg string) (string, error) {
	gid, err := t.Store.ResolveUser(ctx, arg)
	if !errors.Is(err, readmodel.ErrNotFound) || t.Names == nil {
		return gid, err
	}
	if n, ferr := t.Names.FindUsers(ctx, arg); ferr != nil || n == 0 {
		return gid, err
	}
	return t.Store.ResolveUser(ctx, arg)
}

// CreateTaskInput is what a user gives to create a task. Project, Section and Assignee
// are names or gids; Due and Start (the start date, which needs Due) are dates as
// ParseDue reads them; Notes is Markdown.
//
// LocalOnly creates a local-only task (design.md 3 章): Project is then looked for among
// the local-only projects only, and without it the task goes to the default local
// project (作業メモ). A desk: Parent or Project makes a local-only task without it.
type CreateTaskInput struct {
	Name, Parent, Project, Section, Due, Start, Assignee, Notes string
	Tags                                                        []string // names or gids to add
	LocalOnly                                                   bool

	// Subtype is the task's type (Issue #280): default_task, milestone, approval, or the
	// name or gid of a custom type of Project (set after the create). Fields are custom
	// fields of Project by name or gid, with their values as update_task reads them
	// (null or "" is refused). A local-only task takes no Subtype, and Fields as the
	// local values of the fields of where it is placed (design.md 4.1).
	Subtype string
	Fields  map[string]any
	// Allow checks the type and fields resolved, before anything is written (nil: all).
	Allow CreateAllow
}

// Create resolves all of its input and then creates the task locally, queued in the
// outbox. Nothing is written when the input is invalid: a bad due date, start date or
// assignee is a *FieldError, a name that does not resolve is the store's error.
//
//   - A subtask (Parent) gets its workspace from the parent and is in no project.
//   - In a project, the task goes to Section, or to the first section.
//   - Otherwise it goes to the default workspace and is assigned to me unless Assignee says.
//
// Tags are added after the task is created, in their own transaction(s). If that fails,
// the task is still created and its gid is returned with the error. The result says
// where the task went (WriteResult.Place) and whether it is to be sent.
func (t *Tasks) Create(ctx context.Context, in CreateTaskInput) (WriteResult, error) {
	g, place, err := t.create(ctx, in)
	if g == "" && err != nil {
		return WriteResult{}, err
	}
	r := wrote(place, g)
	if err == nil && place == gid.PlaceDesk && in.Parent == "" {
		r.Placed = t.deskPlaced(ctx, g, in.Project)
	}
	return r, err
}

// deskPlaced is where new local-only task g went (nil when it cannot be read): arg is the
// project as it was given.
func (t *Tasks) deskPlaced(ctx context.Context, g, arg string) *DeskPlaced {
	if t.Desk == nil || t.Desk.Store == nil {
		return nil
	}
	r, err := t.Desk.Store.DeskTaskRecord(ctx, g)
	if err != nil {
		return nil
	}
	p := DeskPlaced{ProjectGID: r.ProjectGID, InAsana: desk.IsAnchor(r.ProjectGID)}
	if p.ProjectName, p.SectionName, err = t.Desk.Store.DeskPlaceNames(ctx, r.ProjectGID, r.SectionGID); err != nil {
		return nil
	}
	if !p.InAsana && arg != "" && !isDesk(arg) { // (by the whole name only, as a task is placed)
		if _, err := asanaPlace(ctx, t.Desk, t.Store.ResolveProject, arg); err == nil || errors.Is(err, readmodel.ErrAmbiguous) { // (several of that name: Issue #157)
			p.AlsoInAsana = true
		}
	}
	return &p
}

// create is Create, saying where the task went: the place createPlace chooses, by the
// place's backend.
func (t *Tasks) create(ctx context.Context, in CreateTaskInput) (string, gid.Place, error) {
	now := t.Clock()
	if err := refuseReadOnly(in.Parent, in.Project, in.Section); err != nil {
		return "", gid.PlaceGitHub, err
	}
	place, err := createPlace(in)
	if err != nil {
		return "", place, err
	}
	g, err := t.backend(place).createTask(ctx, in, now)
	return g, place, err
}

// createInAsana creates an Asana task in the cache, queued in the outbox.
func (t *Tasks) createInAsana(ctx context.Context, in CreateTaskInput, now time.Time) (string, error) {
	if err := checkCreateLens(in.Name, in.Notes); err != nil {
		return "", err
	}
	nt := task.NewTask{Name: in.Name, ParentGID: in.Parent}
	var err error
	if in.Notes != "" {
		if nt.HTMLNotes, nt.Notes, err = notesToAsana(t.Text, in.Notes, nil); err != nil {
			return "", err
		}
	}
	if nt.DueOn, err = ParseDue(in.Due, now); err != nil {
		return "", &FieldError{Field: "due", Err: err}
	}
	if nt.StartOn, err = ParseDue(in.Start, now); err != nil {
		return "", &FieldError{Field: "start_on", Err: err}
	}
	if err := task.CheckDates(nt.StartOn, nt.DueOn, false); err != nil {
		return "", &FieldError{Field: "start_on", Err: err}
	}
	assignee := in.Assignee
	switch {
	case in.Parent != "":
		// workspace comes from the parent; no project or section
	case in.Project != "":
		if nt.ProjectGID, err = t.Store.ResolveProject(ctx, in.Project); err != nil {
			return "", asanaProjectMissed(ctx, t.Desk, in.Project, err)
		}
		if in.Section != "" {
			nt.SectionGID, err = t.Store.ResolveSection(ctx, nt.ProjectGID, in.Section)
		} else {
			nt.SectionGID, err = t.Store.FirstSection(ctx, nt.ProjectGID)
		}
		if err != nil {
			return "", err
		}
	default:
		if nt.WorkspaceGID, err = t.Store.DefaultWorkspace(ctx); err != nil {
			return "", err
		}
		if assignee == "" {
			assignee = "me"
		}
	}
	if nt.AssigneeGID, err = t.resolveUser(ctx, assignee); err != nil {
		return "", &FieldError{Field: "assignee", Err: err}
	}
	if err := t.createKindAndFields(ctx, in, &nt, now); err != nil {
		return "", err
	}
	tags, err := t.Store.ResolveTagEdit(ctx, in.Tags, nil)
	if err != nil {
		return "", err
	}
	g, err := t.Store.CreateTaskLocal(ctx, nt, now)
	if err != nil {
		return "", err
	}
	if err := t.Store.ApplyTagEdit(ctx, g, tags, now); err != nil {
		return g, err
	}
	return g, nil
}

// CreateHereInput is a task to create where the user already is, as the TUI does: Parent,
// Project and Section are gids the entry point already has, not names, and Due is already
// a date (YYYY-MM-DD, or ""). Nothing in it is resolved by name.
type CreateHereInput struct {
	Name, Due string
	Parent    string // gid of the parent task: a subtask
	Project   string // gid of the project the user is looking at
	Section   string // gid of a section of Project ("": the first section)

	// Assignee is the gid to assign instead of the default (nil: the default below;
	// "": no one). Tags are existing tags (gids) to add after the task is created.
	Assignee *string
	Tags     []task.TagRef

	// Subtype is the type, as quick add's type: read it (Issue #280): "" (the default),
	// default_task, milestone, approval, or task.SubtypeCustom with CustomType (the gid of
	// a custom type of Project). A local-only task takes none.
	Subtype, CustomType string

	// Local makes a local-only task where the user is (Issue #151 段 2, the TUI's `a` / `S`
	// switched with tab): in Asana project Project (and Section), or under Asana task
	// Parent; never sent to Asana.
	Local bool
}

// CreateHere creates a task from gids, without resolving names, locally and queued in the
// outbox:
//
//   - A subtask (Parent) gets its workspace from the parent and is in no project.
//   - In Project, the task goes to Section, or to the first section, assigned to no one.
//   - Otherwise it goes to the default workspace, assigned to me.
//
// Assignee, when given, replaces the default. Tags are added after the task is created,
// as in Create: if that fails, the task is still created and its gid is returned with
// the error.
//
// Errors are the store's, as they are (there is no user input to name in a *FieldError).
// Nothing is written when one comes before the task is created.
func (t *Tasks) CreateHere(ctx context.Context, in CreateHereInput) (string, error) {
	if g, ok, err := t.createHereOnDesk(ctx, in); ok {
		return g, err
	}
	now := t.Clock()
	nt := task.NewTask{Name: in.Name, DueOn: in.Due, ParentGID: in.Parent, Subtype: in.Subtype, CustomType: in.CustomType}
	var err error
	switch {
	case in.Parent != "":
		// workspace comes from the parent; no project or section
	case in.Project != "":
		nt.ProjectGID, nt.SectionGID = in.Project, in.Section
		if nt.SectionGID == "" {
			if nt.SectionGID, err = t.Store.FirstSection(ctx, in.Project); err != nil {
				return "", err
			}
		}
	default:
		if nt.WorkspaceGID, err = t.Store.DefaultWorkspace(ctx); err != nil {
			return "", err
		}
		// "me" resolves to my gid without a name lookup (the store's MeGID)
		if in.Assignee == nil {
			if nt.AssigneeGID, err = t.Store.ResolveUser(ctx, "me"); err != nil {
				return "", err
			}
		}
	}
	if in.Assignee != nil {
		nt.AssigneeGID = *in.Assignee
	}
	gid, err := t.Store.CreateTaskLocal(ctx, nt, now)
	if err != nil || len(in.Tags) == 0 {
		return gid, err
	}
	if err := t.Store.ApplyTagEdit(ctx, gid, task.TagEdit{Add: in.Tags}, now); err != nil {
		return gid, err
	}
	return gid, nil
}
