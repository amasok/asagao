package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The places' backends (Issue #108): what each place does to create, change, move and
// delete its tasks and sections. A use case asks route (or createPlace, setParentPlace)
// for the place and calls the place's backend; the backend of Asana writes the cache and
// queues the outbox, the desk's writes the local-only data. A place added later is one
// more backend, not one more branch in each use case.

// taskOpsBackend is what one place does to reorganize a task.
type taskOpsBackend interface {
	planDelete(ctx context.Context, g string) (readmodel.DeletePlan, error)
	deleteTask(ctx context.Context, g string, shown int) (readmodel.DeletePlan, error)
	setParent(ctx context.Context, g, parent string, pos model.Position) error
}

func (o *TaskOps) backend(p gid.Place) taskOpsBackend {
	switch p {
	case gid.PlaceDesk:
		return deskTaskOps{o}
	case gid.PlaceGitHub:
		return readOnly{p}
	}
	return asanaTaskOps{o}
}

type asanaTaskOps struct{ o *TaskOps }

func (a asanaTaskOps) planDelete(ctx context.Context, g string) (readmodel.DeletePlan, error) {
	return a.o.Store.PlanDeleteTask(ctx, g)
}

func (a asanaTaskOps) deleteTask(ctx context.Context, g string, shown int) (readmodel.DeletePlan, error) {
	return a.o.Store.DeleteTaskShownLocal(ctx, g, shown, a.o.Clock())
}

func (a asanaTaskOps) setParent(ctx context.Context, g, parent string, pos model.Position) error {
	return a.o.Store.SetParentLocal(ctx, g, parent, pos, a.o.Clock())
}

type deskTaskOps struct{ o *TaskOps }

func (d deskTaskOps) planDelete(ctx context.Context, g string) (readmodel.DeletePlan, error) {
	dk, err := needDesk(d.o.Desk)
	if err != nil {
		return readmodel.DeletePlan{}, err
	}
	rows, err := dk.PlanDeleteTask(ctx, g)
	return deskDeletePlan(g, rows), err
}

func (d deskTaskOps) deleteTask(ctx context.Context, g string, shown int) (readmodel.DeletePlan, error) {
	dk, err := needDesk(d.o.Desk)
	if err != nil {
		return readmodel.DeletePlan{}, err
	}
	del, err := dk.DeleteTaskShown(ctx, g, shown)
	if err != nil {
		return readmodel.DeletePlan{}, err
	}
	return deskDeletePlan(g, del.Rows), nil
}

func (d deskTaskOps) setParent(ctx context.Context, g, parent string, pos model.Position) error {
	dk, err := needDesk(d.o.Desk)
	if err != nil {
		return err
	}
	return dk.SetParent(ctx, g, parent, pos)
}

// sectionBackend is what one place does with its sections and with moving its tasks
// between them.
type sectionBackend interface {
	createSection(ctx context.Context, projectGID, name, before, after string) (string, error)
	renameSection(ctx context.Context, g, name string) error
	deleteSection(ctx context.Context, g string) error
	// checkDelete is what deleteSection checks before it writes (a dry run): the section
	// with its project, or the error deleteSection would return. It writes nothing.
	checkDelete(ctx context.Context, g string) (readmodel.SectionOf, error)
	moveSection(ctx context.Context, g, before, after string) error
	// placeSection resolves at (section names or gids of projectGID) to section gids.
	placeSection(ctx context.Context, projectGID string, at SectionPlace) (before, after string, err error)
	resolveMove(ctx context.Context, taskGID, project, section string) (projectGID, sectionGID string, err error)
	moveTask(ctx context.Context, taskGID, projectGID, sectionGID string) error
	moveTaskAt(ctx context.Context, taskGID, project, section string, pos model.Position) error
}

func (s *Sections) backend(g string) sectionBackend {
	switch p := route(g); p {
	case gid.PlaceDesk:
		return deskSections{s}
	case gid.PlaceGitHub:
		return readOnly{p}
	}
	return asanaSections{s}
}

type asanaSections struct{ s *Sections }

func (a asanaSections) createSection(ctx context.Context, projectGID, name, before, after string) (string, error) {
	if err := a.s.inProject(ctx, projectGID); err != nil {
		return "", err
	}
	return a.s.Store.CreateSectionLocal(ctx, projectGID, name, before, after, a.s.Clock())
}

func (a asanaSections) renameSection(ctx context.Context, g, name string) error {
	return a.s.Store.RenameSectionLocal(ctx, g, name, a.s.Clock())
}

func (a asanaSections) deleteSection(ctx context.Context, g string) error {
	if _, err := a.checkDelete(ctx, g); err != nil {
		return err
	}
	return a.s.Store.DeleteSectionLocal(ctx, g, a.s.Clock())
}

// checkDelete: the plan offers deleting sections in its workspace (ofSection), and the
// section is empty and not its project's last (DeleteSectionLocal checks it again in its
// transaction).
func (a asanaSections) checkDelete(ctx context.Context, g string) (readmodel.SectionOf, error) {
	if err := a.s.ofSection(ctx, g); err != nil {
		return readmodel.SectionOf{}, err
	}
	return a.s.Store.CheckDeleteSection(ctx, g)
}

func (a asanaSections) moveSection(ctx context.Context, g, before, after string) error {
	if err := a.s.ofSection(ctx, g); err != nil {
		return err
	}
	return a.s.Store.MoveSectionLocal(ctx, g, before, after, a.s.Clock())
}

func (a asanaSections) placeSection(ctx context.Context, projectGID string, at SectionPlace) (string, string, error) {
	return a.s.resolvePlace(ctx, projectGID, at)
}

func (a asanaSections) resolveMove(ctx context.Context, taskGID, project, section string) (string, string, error) {
	if err := asanaMoveToDesk(taskGID, project, section); err != nil {
		return "", "", err
	}
	return a.s.Store.ResolveMove(ctx, taskGID, project, section)
}

func (a asanaSections) moveTask(ctx context.Context, taskGID, projectGID, sectionGID string) error {
	if err := asanaMoveToDesk(taskGID, projectGID, sectionGID); err != nil {
		return err
	}
	return a.s.Store.MoveTaskLocal(ctx, taskGID, projectGID, sectionGID, a.s.Clock())
}

func (a asanaSections) moveTaskAt(ctx context.Context, taskGID, project, section string, pos model.Position) error {
	s := a.s
	if err := asanaMoveToDesk(taskGID, project, section, pos.Before, pos.After); err != nil {
		return err
	}
	if pos.IsZero() {
		if section == "" {
			return errNoTarget
		}
		return s.Move(ctx, taskGID, project, section)
	}
	anchor := pos.Before
	if anchor == "" {
		anchor = pos.After
	}
	var projectGID, sectionGID string
	var err error
	if section == "" {
		projectGID, sectionGID, err = s.Store.ResolveMoveNear(ctx, taskGID, project, anchor)
	} else {
		projectGID, sectionGID, err = s.ResolveMove(ctx, taskGID, project, section)
	}
	if err != nil {
		return err
	}
	return s.Store.MoveTaskAtLocal(ctx, taskGID, projectGID, sectionGID, pos, s.Clock())
}

type deskSections struct{ s *Sections }

func (d deskSections) desk() (*Desk, error) { return needDesk(d.s.Desk) }

func (d deskSections) createSection(ctx context.Context, projectGID, name, before, after string) (string, error) {
	dk, err := d.desk()
	if err != nil {
		return "", err
	}
	return dk.CreateSection(ctx, projectGID, name, model.Position{Before: before, After: after})
}

func (d deskSections) renameSection(ctx context.Context, g, name string) error {
	dk, err := d.desk()
	if err != nil {
		return err
	}
	return dk.RenameSection(ctx, g, name)
}

func (d deskSections) deleteSection(ctx context.Context, g string) error {
	dk, err := d.desk()
	if err != nil {
		return err
	}
	return dk.DeleteSection(ctx, g)
}

// checkDelete: the desk can be written (Desk.ready), and the section's project is
// writable, the section empty and not its last (DeskDeleteSection checks the same in its
// transaction).
func (d deskSections) checkDelete(ctx context.Context, g string) (readmodel.SectionOf, error) {
	dk, err := d.desk()
	if err != nil {
		return readmodel.SectionOf{}, err
	}
	return dk.CheckDeleteSection(ctx, g)
}

func (d deskSections) moveSection(ctx context.Context, g, before, after string) error {
	dk, err := d.desk()
	if err != nil {
		return err
	}
	return dk.MoveSection(ctx, g, model.Position{Before: before, After: after})
}

func (d deskSections) placeSection(ctx context.Context, projectGID string, at SectionPlace) (string, string, error) {
	dk, err := d.desk()
	if err != nil {
		return "", "", err
	}
	pos, err := d.s.sectionPlaceOnDesk(ctx, dk, projectGID, at)
	return pos.Before, pos.After, err
}

func (d deskSections) resolveMove(ctx context.Context, taskGID, project, section string) (string, string, error) {
	dk, err := d.desk()
	if err != nil {
		return "", "", err
	}
	return d.s.deskMoveTarget(ctx, dk, taskGID, project, section)
}

func (d deskSections) moveTask(ctx context.Context, taskGID, projectGID, sectionGID string) error {
	for _, x := range []string{projectGID, sectionGID} {
		// An Asana project or section in the cache takes it as it is (Issue #151 段 2:
		// placed there, still local-only; the store checks the cache); one being created
		// or GitHub's does not.
		if x != "" && gid.IsLocal(x) { // made offline, not sent yet: not a place until it is
			return errNotSentYet(taskGID, x)
		}
		if x != "" && route(x) != gid.PlaceDesk && !desk.IsAnchor(x) {
			return deskCross(i18n.Errorf(tLocalToAsana, taskGID, x),
				"local-only task %s cannot be moved into Asana %s; use send_to_asana", taskGID, x)
		}
	}
	dk, err := d.desk()
	if err != nil {
		return err
	}
	return dk.MoveTask(ctx, taskGID, projectGID, sectionGID, model.Position{})
}

func (d deskSections) moveTaskAt(ctx context.Context, taskGID, project, section string, pos model.Position) error {
	return d.s.moveAtOnDesk(ctx, taskGID, project, section, pos)
}

// taskBackend is what one place does with a task: create it, and resolve and apply a
// change of it.
type taskBackend interface {
	createTask(ctx context.Context, in CreateTaskInput, now time.Time) (string, error)
	resolveUpdate(ctx context.Context, g string, in UpdateTaskInput) (TaskUpdate, error)
	editTask(ctx context.Context, r *Relations, g string, e TaskEdit) error
}

func (t *Tasks) backend(p gid.Place) taskBackend {
	switch p {
	case gid.PlaceDesk:
		return deskTasks{t}
	case gid.PlaceGitHub:
		return readOnly{p}
	}
	return asanaTasks{t}
}

// asanaTasks writes Asana's tasks to the cache, queued in the outbox.
type asanaTasks struct{ t *Tasks }

func (a asanaTasks) createTask(ctx context.Context, in CreateTaskInput, now time.Time) (string, error) {
	return a.t.createInAsana(ctx, in, now)
}

func (a asanaTasks) resolveUpdate(ctx context.Context, g string, in UpdateTaskInput) (TaskUpdate, error) {
	return a.t.resolveAsanaUpdate(ctx, g, in)
}

func (a asanaTasks) editTask(ctx context.Context, r *Relations, g string, e TaskEdit) error {
	return a.t.editInAsana(ctx, r, g, e)
}

// deskTasks writes the local-only tasks (Desk).
type deskTasks struct{ t *Tasks }

func (d deskTasks) createTask(ctx context.Context, in CreateTaskInput, now time.Time) (string, error) {
	return d.t.createOnDesk(ctx, in, now)
}

func (d deskTasks) resolveUpdate(_ context.Context, g string, in UpdateTaskInput) (TaskUpdate, error) {
	return d.t.resolveDeskUpdate(g, in)
}

func (d deskTasks) editTask(ctx context.Context, r *Relations, g string, e TaskEdit) error {
	return d.t.editOnDesk(ctx, r, g, e)
}
