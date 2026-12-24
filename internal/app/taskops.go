package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// TaskOpsStore is the part of the local cache that deleting a task and changing its parent
// need. *store.Store satisfies it.
type TaskOpsStore interface {
	PlanDeleteTask(ctx context.Context, gid string) (readmodel.DeletePlan, error)
	DeleteTaskShownLocal(ctx context.Context, gid string, shown int, now time.Time) (readmodel.DeletePlan, error)
	SetParentLocal(ctx context.Context, gid, parent string, pos model.Position, now time.Time) error
}

// TaskOps is the use cases that reorganize tasks (#32): deleting a task, and making it a
// subtask of another or a top-level task. Each is one local write, queued in the outbox.
type TaskOps struct {
	Store TaskOpsStore
	Clock Clock
	// Desk takes the local-only (desk:) tasks.
	Desk *Desk
}

// PlanDelete tells what Delete would do, writing nothing (to confirm first, or a dry run).
func (o *TaskOps) PlanDelete(ctx context.Context, gid string) (readmodel.DeletePlan, error) {
	return o.backend(route(gid)).planDelete(ctx, gid)
}

// Delete deletes task gid with its subtasks. Until the delete is sent the task is hidden,
// and discarding the outbox entry brings it back; a task never sent is removed at once.
// A local-only (desk:) task is removed at once, with its subtasks and comments, after
// they are kept in backups/desk-deleted.jsonl (Desk.DeleteTask); Local is set.
func (o *TaskOps) Delete(ctx context.Context, gid string) (readmodel.DeletePlan, WriteResult, error) {
	return o.DeleteShown(ctx, gid, readmodel.DeleteAll)
}

// DeleteShown is Delete for a task the user was told that subtasks subtasks go with
// (PlanDelete's Subtasks): with more by now nothing is deleted (readmodel.ErrMoreSubtasks).
func (o *TaskOps) DeleteShown(ctx context.Context, gid string, subtasks int) (readmodel.DeletePlan, WriteResult, error) {
	p, err := o.backend(route(gid)).deleteTask(ctx, gid, subtasks)
	if err != nil {
		return p, WriteResult{}, err
	}
	return p, wroteTo(gid, gid), nil
}

// SetParent makes task gid a subtask of parent, or a top-level task (parent ""). pos puts
// it before or after another subtask of parent (zero: where Asana puts it).
func (o *TaskOps) SetParent(ctx context.Context, gid, parent string, pos model.Position) (WriteResult, error) {
	if err := refuseReadOnly(gid, parent); err != nil {
		return WriteResult{}, err
	}
	place, err := setParentPlace(gid, parent)
	if err != nil {
		return WriteResult{}, err
	}
	if err := o.backend(place).setParent(ctx, gid, parent, pos); err != nil {
		return WriteResult{}, err
	}
	return wroteTo(gid, gid), nil
}

// errNoTarget is MoveAt's error when neither a section nor a place is given.
var errNoTarget = i18n.Errorf(tNoMoveTarget)

// MoveAt moves task taskGID as Move does, to pos in the section: just before or after
// another task of it. With no section, the task goes to the section of that other task.
func (s *Sections) MoveAt(ctx context.Context, taskGID, project, section string, pos model.Position) (WriteResult, error) {
	if err := s.moveAt(ctx, taskGID, project, section, pos); err != nil {
		return WriteResult{}, err
	}
	return wroteTo(taskGID, taskGID), nil
}

func (s *Sections) moveAt(ctx context.Context, taskGID, project, section string, pos model.Position) error {
	return s.backend(taskGID).moveTaskAt(ctx, taskGID, project, section, pos)
}
