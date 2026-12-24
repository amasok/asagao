package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// EditTaskLocal applies all of e to task gid and queues it, in one transaction: one part
// refused, nothing is written (Issue #387). The parts are queued, and so sent, in this
// order: the task's fields, tags, custom fields, dependencies, followers, projects. Each is
// written as the function that writes it alone does (UpdateTaskLocal, AddTagLocal, …). An
// edit that changes nothing writes nothing.
func (s *Store) EditTaskLocal(ctx context.Context, gid string, e readmodel.TaskEdit, now time.Time) error {
	if e.Empty() {
		return nil
	}
	if len(e.Changes) > 0 {
		if err := task.ValidateFields(e.Changes); err != nil {
			return err
		}
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if len(e.Changes) > 0 {
			if err := updateTaskLocal(ctx, tx, gid, e.Changes, now); err != nil {
				return err
			}
		}
		if err := applyTagEditTx(ctx, tx, gid, e.Tags, now); err != nil {
			return err
		}
		if _, err := setCustomFieldsTx(ctx, tx, gid, e.Fields, now); err != nil {
			return err
		}
		for _, d := range e.Dependencies {
			if err := setDependencyTx(ctx, tx, d.Task, d.Dependency, d.Add, now); err != nil {
				return err
			}
		}
		for _, l := range e.Followers {
			if err := setFollowerTx(ctx, tx, gid, l.GID, l.On, now); err != nil {
				return err
			}
		}
		for _, l := range e.Projects {
			if err := setProjectTx(ctx, tx, gid, l.GID, "", l.On, now); err != nil {
				return err
			}
		}
		return nil
	})
}
