package app

import (
	"context"
	"reflect"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// OnlineWriter is the part of the sync engine that writes Asana at once, not through the
// outbox (Issue #109): making a project, archiving it, its members, and what templates and
// duplicates make. *sync.Syncer satisfies it.
type OnlineWriter interface {
	CreateProject(ctx context.Context, name, teamGID string) (*model.Project, error)
	SetProjectArchived(ctx context.Context, gid string, archived bool) error
	SetProjectMembers(ctx context.Context, gid string, add, remove []string) error
	InstantiateTask(ctx context.Context, tmpl model.TaskTemplate, name string) (*readmodel.Made, error)
	InstantiateProject(ctx context.Context, tmpl model.ProjectTemplate, in readmodel.ProjectInput) (*readmodel.Made, error)
	DuplicateProject(ctx context.Context, projectGID, name, teamGID string) (*readmodel.Made, error)
}

// Online is the use cases that write Asana at once (they need it to be reachable), and the
// ones of them that a local-only project takes on this computer instead. The entry points
// call these, not the sync engine: so that every write goes through a use case.
type Online struct {
	// W writes Asana (the entry point's syncer; nil when it has none: offline).
	W OnlineWriter
	// Projects and Desk take the local-only projects.
	Projects *Projects
	Desk     *Desk
}

// Online is the use cases that write Asana at once through w (nil: none; then only what
// stays on this computer can be done).
func (u *UseCases) Online(clock Clock, w OnlineWriter) *Online {
	if v := reflect.ValueOf(w); w != nil && v.Kind() == reflect.Pointer && v.IsNil() {
		w = nil // a nil *sync.Syncer is no writer: offline, not a panic later
	}
	return &Online{W: w, Projects: u.Projects(clock), Desk: u.Desk(clock)}
}

// errOffline is the error of an Asana write without a writer.
var errOffline = &offlineError{}

type offlineError struct{}

func (e *offlineError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (*offlineError) Localize(l i18n.Lang) string { return tOffline.In(l) }

func (o *Online) writer() (OnlineWriter, error) {
	if o.W == nil {
		return nil, errOffline
	}
	return o.W, nil
}

// ProjectNotMade reports whether err, NewProject's of an Asana project named name, tells
// that the project was surely not made, so that asking for it again makes no second one:
// it was not asked for (offline, a name too long), or Asana itself refused it (a 4xx, the
// error as it came). Anything else may have made it (a 5xx, a connection lost, one made
// and not saved here): false.
func ProjectNotMade(name string, err error) bool {
	if err == nil {
		return false
	}
	if err == error(errOffline) || task.CheckNameLen(name) != nil {
		return true
	}
	if pe, ok := err.(*readmodel.PlaceError); ok && pe != nil { // (the place a Remote says it with)
		err = pe.Err
	}
	apiErr, ok := err.(*model.Error) // (not errors.As: an error that wraps one may tell of another request)
	return ok && apiErr != nil && apiErr.Status >= 400 && apiErr.Status < 500
}

// NewProject creates a project named name: a local-only one when localOnly (on this
// computer, with one section; teamGID is not looked at), else one in Asana in team
// teamGID ("" the default) at once. The project returned has the gid and the name (and,
// from Asana, the team).
func (o *Online) NewProject(ctx context.Context, name, teamGID string, localOnly bool) (WriteResult, *model.Project, error) {
	if localOnly {
		d, err := needDesk(o.Desk)
		if err != nil {
			return WriteResult{}, nil, err
		}
		g, err := d.CreateProject(ctx, desk.NewProject{Name: name})
		if err != nil {
			return WriteResult{}, nil, err
		}
		return wrote(gid.PlaceDesk, g), &model.Project{GID: g, Name: name}, nil
	}
	w, err := o.writer()
	if err != nil {
		return WriteResult{}, nil, err
	}
	if err := task.CheckNameLen(name); err != nil {
		return WriteResult{}, nil, err
	}
	p, err := w.CreateProject(ctx, name, teamGID)
	if err != nil {
		return WriteResult{}, nil, err
	}
	return sentNow(p.GID), p, nil
}

// ArchiveProject archives project g (or unarchives it): a local-only one on this computer,
// an Asana one in Asana at once.
func (o *Online) ArchiveProject(ctx context.Context, g string, archived bool) (WriteResult, error) {
	if err := refuseReadOnly(g); err != nil {
		return WriteResult{}, err
	}
	if isDesk(g) {
		if o.Projects == nil {
			return WriteResult{}, errNoDesk
		}
		return o.Projects.UpdateHere(ctx, g, ProjectUpdate{Archived: &archived})
	}
	w, err := o.writer()
	if err != nil {
		return WriteResult{}, err
	}
	if err := w.SetProjectArchived(ctx, g, archived); err != nil {
		return WriteResult{}, err
	}
	return sentNow(g), nil
}

// ChangeMembers adds and removes members (user gids) of Asana project g at once. A
// local-only project has none.
func (o *Online) ChangeMembers(ctx context.Context, g string, add, remove []string) error {
	if err := refuseFields(capability.Project, g, capability.FieldMembers); err != nil {
		return err
	}
	w, err := o.writer()
	if err != nil {
		return err
	}
	return w.SetProjectMembers(ctx, g, add, remove)
}

// TaskFromTemplate makes a task in Asana from tmpl, named name ("" the template's name).
// A task made with its subtasks still being made is returned with Pending set; a task made
// whose rest failed is returned with the error.
func (o *Online) TaskFromTemplate(ctx context.Context, tmpl model.TaskTemplate, name string) (*readmodel.Made, error) {
	w, err := o.writer()
	if err != nil {
		return nil, err
	}
	if err := checkNewName(name, tmpl.Name); err != nil {
		return nil, err
	}
	return w.InstantiateTask(ctx, tmpl, name)
}

// ProjectFromTemplate makes a project in Asana from tmpl.
func (o *Online) ProjectFromTemplate(ctx context.Context, tmpl model.ProjectTemplate, in readmodel.ProjectInput) (*readmodel.Made, error) {
	w, err := o.writer()
	if err != nil {
		return nil, err
	}
	if err := checkNewName(in.Name, tmpl.Name); err != nil {
		return nil, err
	}
	return w.InstantiateProject(ctx, tmpl, in)
}

// CopyProject duplicates Asana project g as name, in team teamGID ("" its team).
func (o *Online) CopyProject(ctx context.Context, g, name, teamGID string) (*readmodel.Made, error) {
	if err := refuseReadOnly(g); err != nil {
		return nil, err
	}
	w, err := o.writer()
	if err != nil {
		return nil, err
	}
	if err := task.CheckNameLen(name); err != nil {
		return nil, err
	}
	return w.DuplicateProject(ctx, g, name, teamGID)
}

// sentNow is the result of a write that reached Asana already: nothing is left to send.
func sentNow(gids ...string) WriteResult {
	r := wrote(gid.PlaceAsana, gids...)
	r.NeedsPush = false
	return r
}
