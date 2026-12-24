package app

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// One edit of a task: its fields, relations and custom fields together (Issue #387,
// openspec/changes/archive/2026-12-25-outbox-core/design-task.md 2 章). The entry points resolve the names,
// check --allow-write and the confirm tokens, and send; the edit itself is made here.

// TaskEdit is a change to a task with every name resolved: its fields (Tasks.ResolveUpdateFor),
// relations (Relations.Resolve) and custom fields (Relations.ResolveFields,
// ResolveFieldsAdding, ResolveAppends).
type TaskEdit struct {
	Update    TaskUpdate
	Relations RelationEdit
	Fields    []FieldValue
}

// errEditNoRelations is a caller's mistake: custom fields given to Tasks.Edit without the
// use cases that know whether they need a confirm token.
var errEditNoRelations = errors.New("custom fields are edited with the relations' use cases (Tasks.Edit)")

// Edit writes all of e to the task gid, or nothing of it: an Asana task's in one
// transaction, queued in the outbox in the order fields, tags, custom fields,
// dependencies, followers, projects. r writes the custom fields: it says whether they need
// a confirm token, which an edit has none of (nil: e has no custom fields). An edit that
// changes nothing writes nothing and is not an error. The errors are the store's, as they
// are, as UpdateHere's and Relations.Apply's.
//
// A local-only task has no relations here (they are refused), and is written by the desk:
// its custom fields are checked first, then its fields and its custom fields are written,
// one after the other.
func (t *Tasks) Edit(ctx context.Context, r *Relations, gid string, e TaskEdit) (WriteResult, error) {
	if len(e.Fields) > 0 && r == nil {
		return WriteResult{}, errEditNoRelations
	}
	if err := t.backend(route(gid)).editTask(ctx, r, gid, e); err != nil {
		return WriteResult{}, err
	}
	return wroteTo(gid, gid), nil
}

// editInAsana is Edit for an Asana task. Everything the store does not check is checked
// before it is called.
func (t *Tasks) editInAsana(ctx context.Context, r *Relations, gid string, e TaskEdit) error {
	if err := t.checkUpdateLens(ctx, gid, e.Update); err != nil {
		return err
	}
	var required func() (bool, error)
	if r != nil {
		required = r.required
	}
	w, err := relationsToAsana(required, gid, e.Relations, e.Fields)
	if err != nil {
		return err
	}
	if w.Changes, err = t.updateChanges(ctx, gid, e.Update); err != nil {
		return err
	}
	if w.Empty() {
		return nil
	}
	return t.Store.EditTaskLocal(ctx, gid, w, t.Clock())
}

// editOnDesk is Edit for a local-only task.
func (t *Tasks) editOnDesk(ctx context.Context, r *Relations, g string, e TaskEdit) error {
	if err := refuseDeskRelations(g, e.Relations); err != nil {
		return err
	}
	if len(e.Fields) == 0 {
		return t.updateOnDesk(ctx, g, e.Update)
	}
	if r.Desk == nil {
		return errNoDesk
	}
	if err := r.Desk.CheckFields(ctx, g, e.Fields); err != nil {
		return err
	}
	if err := t.updateOnDesk(ctx, g, e.Update); err != nil {
		return err
	}
	return r.Desk.SetFields(ctx, g, e.Fields)
}

// refuseDeskRelations refuses a change of the relations of local-only task g: it has none.
func refuseDeskRelations(g string, e RelationEdit) error {
	if e.Empty() {
		return nil
	}
	return refuseFields(capability.Task, g, capability.FieldTags, capability.FieldFollowers, capability.FieldProjects, capability.FieldDependencies)
}

// relationsToAsana checks the relations and custom fields to write to Asana task taskGID,
// writing nothing, and returns them as the store takes them. Custom fields are refused
// while required says they need a confirm token (Issue #189).
func relationsToAsana(required func() (bool, error), taskGID string, e RelationEdit, fields []FieldValue) (readmodel.TaskEdit, error) {
	if len(fields) > 0 {
		if err := requireConfirm(required); err != nil {
			return readmodel.TaskEdit{}, err
		}
	}
	w := readmodel.TaskEdit{Tags: e.Tags, Fields: fieldWrites(fields)}
	for _, d := range e.Dependencies {
		if err := checkDependency(d.Task, d.Dependency); err != nil {
			return readmodel.TaskEdit{}, err
		}
		w.Dependencies = append(w.Dependencies, readmodel.TaskDependency(d))
	}
	for _, l := range e.Followers {
		if err := checkFollower(taskGID, l.GID); err != nil {
			return readmodel.TaskEdit{}, err
		}
		w.Followers = append(w.Followers, readmodel.TaskRelation(l))
	}
	for _, l := range e.Projects {
		if err := checkProject(taskGID, l.GID); err != nil {
			return readmodel.TaskEdit{}, err
		}
		w.Projects = append(w.Projects, readmodel.TaskRelation(l))
	}
	return w, nil
}

// checkFollower refuses userGID as a follower of task taskGID when either is not Asana's.
func checkFollower(taskGID, userGID string) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldFollowers); err != nil {
		return err
	}
	if err := refuseReadOnly(userGID); err != nil {
		return err
	}
	if isDesk(userGID) {
		return deskCross(i18n.Errorf(tLocalFollower, userGID),
			"%s is a local-only gid, not an Asana user; a follower must be an Asana user", userGID)
	}
	return nil
}

// checkProject refuses to put task taskGID in project projectGID (or to take it out) when
// either is not Asana's.
func checkProject(taskGID, projectGID string) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldProjects); err != nil {
		return err
	}
	if err := refuseReadOnly(projectGID); err != nil {
		return err
	}
	if isDesk(projectGID) {
		return deskCross(i18n.Errorf(tAsanaIntoLocalPrj, taskGID, projectGID),
			"Asana task %s cannot be put in local-only project %s; use copy_to_local", taskGID, projectGID)
	}
	return nil
}

// checkDependency refuses that task waitingGID waits for blockerGID when either is not
// Asana's (or being made there): a local-only task's are its own fields (Issue #296,
// UpdateTaskInput), and an Asana task does not wait on one.
func checkDependency(waitingGID, blockerGID string) error {
	if err := refuseFields(capability.Task, waitingGID, capability.FieldDependencies); err != nil {
		return err
	}
	if err := refuseFields(capability.Task, blockerGID, capability.FieldDependents); err != nil {
		return err
	}
	if isDesk(waitingGID) {
		return errDeskDepsHere(waitingGID)
	}
	if isDesk(blockerGID) {
		return errDeskDepsHere(blockerGID)
	}
	return nil
}
