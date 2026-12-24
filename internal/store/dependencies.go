package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpAddDependency, undoWith[outbox.Dependency](applyDependency))
	registerUndo(OpRemoveDependency, undoWith[outbox.Dependency](applyDependency))

	write := func(ctx context.Context, tx *sql.Tx, op Op) error { return applyDependency(ctx, tx, op, false) }
	link := relation{count: "SELECT count(*) FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?", key: "dependency", name: "dependency_name"}
	e := entryEditor{keys: keyOf("dependency:", "dependency"), check: checkDependencyEntry, refresh: refreshByUndo}
	e.apply = link.adding(write)
	registerEditor(e, OpAddDependency)
	e.apply = link.removing(write)
	registerEditor(e, OpRemoveDependency)
}

// checkDependencyEntry is the check of a dependency's entries: the task waited for, which
// does not itself wait for the entry's.
func checkDependencyEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "dependency" {
		return nil
	}
	dep := outbox.FieldStr(*c.next, k)
	name, err := checkTaskRefTx(ctx, tx, c.a, c.ws, c.op.TaskGID, dep)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?", dep, c.op.TaskGID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return editErr(tEditDepCycle)
	}
	c.names["dependency_name"] = name
	return nil
}

// Dependencies: a task waits for its dependencies; its dependents wait for it. Each link is
// one row of task_dependencies (task_gid waits for dependency_gid), so both directions
// read the same rows. A change is queued on the waiting task (add_dependency /
// remove_dependency), whichever side the user changed it from; doing the opposite of an
// unsent change cancels it.

const (
	OpAddDependency    = outbox.KindAddDependency
	OpRemoveDependency = outbox.KindRemoveDependency

	// MaxDependencies is Asana's limit of dependencies and dependents of one task, combined.
	MaxDependencies = 30
)

// DependencyView is readmodel.DependencyView.
type DependencyView = readmodel.DependencyView

// upsertTaskDependencies replaces a task's links (each direction only if the response had it).
func upsertTaskDependencies(ctx context.Context, tx *sql.Tx, t model.Task) error {
	type side struct {
		refs []model.Ref
		del  string
		pair func(other string) (task, dependency string)
	}
	for _, sd := range []side{
		{t.Dependencies, "DELETE FROM task_dependencies WHERE task_gid = ?", func(o string) (string, string) { return t.GID, o }},
		{t.Dependents, "DELETE FROM task_dependencies WHERE dependency_gid = ?", func(o string) (string, string) { return o, t.GID }},
	} {
		if sd.refs == nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, sd.del, t.GID); err != nil {
			return err
		}
		for _, r := range sd.refs {
			task, dep := sd.pair(r.GID)
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO task_dependencies(task_gid, dependency_gid) VALUES(?, ?)", task, dep); err != nil {
				return err
			}
			if r.Name != "" {
				if err := upsertTaskRef(ctx, tx, model.TaskRef{GID: r.GID, Name: r.Name}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func upsertTaskRef(ctx context.Context, tx *sql.Tx, r model.TaskRef) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO task_refs(gid, name, completed, resource_subtype) VALUES(?, ?, ?, ?)
		ON CONFLICT(gid) DO UPDATE SET name = excluded.name, completed = excluded.completed, resource_subtype = excluded.resource_subtype`,
		r.GID, r.Name, r.Completed, r.ResourceSubtype)
	return err
}

// ReplaceDependencies stores a task's dependencies and dependents as listed by Asana (with
// the names of tasks that may not be cached), keeping unsent changes.
func (s *Store) ReplaceDependencies(ctx context.Context, taskGID string, deps, dependents []model.TaskRef) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		t := model.Task{GID: taskGID, Dependencies: []model.Ref{}, Dependents: []model.Ref{}}
		for _, list := range []struct {
			refs []model.TaskRef
			dst  *[]model.Ref
		}{{deps, &t.Dependencies}, {dependents, &t.Dependents}} {
			for _, r := range list.refs {
				*list.dst = append(*list.dst, model.Ref{GID: r.GID})
				if err := upsertTaskRef(ctx, tx, r); err != nil {
					return err
				}
			}
		}
		if err := upsertTaskDependencies(ctx, tx, t); err != nil {
			return err
		}
		return reapplyDependencyOps(ctx, tx, taskGID)
	})
}

// applyDependency writes (or, with undo, reverts) a dependency change locally.
func applyDependency(ctx context.Context, tx *sql.Tx, op Op, undo bool) error {
	p, _ := outbox.BestEffortPayload[outbox.Dependency](op)
	dep := p.Dependency
	q := "INSERT OR IGNORE INTO task_dependencies(task_gid, dependency_gid) VALUES(?, ?)"
	if (op.Kind == OpRemoveDependency) != undo {
		q = "DELETE FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?"
	}
	_, err := tx.ExecContext(ctx, q, op.TaskGID, dep)
	return err
}

// reapplyDependencyOps keeps unsent dependency changes of a task (either side) after a pull.
func reapplyDependencyOps(ctx context.Context, tx *sql.Tx, gid string) error {
	ops, err := opsWhere(ctx, tx, func(op Op) bool { return op.TaskGID == gid || dependencyIs(gid)(op) },
		"kind IN (?, ?) AND "+stateSQL("state", outbox.Reapplied), OpAddDependency, OpRemoveDependency)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := applyDependency(ctx, tx, op, false); err != nil {
			return err
		}
	}
	return nil
}

// dependencyIs is the match of the dependency changes whose payload names task gid as the
// one waited for, as far as it reads.
func dependencyIs(gid string) func(Op) bool {
	return payloadIs(func(p outbox.Dependency) bool { return gid != "" && p.Dependency == gid })
}

// taskName returns the name of a cached or referenced task ("" if unknown).
func taskName(ctx context.Context, q dbQuerier, gid string) (string, error) {
	var name string
	err := scanIfAny(q.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM tasks WHERE gid = ?1), (SELECT name FROM task_refs WHERE gid = ?1), '')`, gid), &name)
	return name, err
}

// SetDependencyLocal makes taskGID wait for dependencyGID (add) or stop waiting, and
// queues the change. Use it with the arguments swapped to change a task's dependents.
// Adding a link that exists (or removing one that does not) does nothing.
func (s *Store) SetDependencyLocal(ctx context.Context, taskGID, dependencyGID string, add bool, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return setDependencyTx(ctx, tx, taskGID, dependencyGID, add, now) })
}

// setDependencyTx is SetDependencyLocal in tx.
func setDependencyTx(ctx context.Context, tx *sql.Tx, taskGID, dependencyGID string, add bool, now time.Time) error {
	if taskGID == dependencyGID {
		return i18n.Errorf(tSelfDependency)
	}
	if IsLocalGID(taskGID) || IsLocalGID(dependencyGID) {
		return i18n.Errorf(tLocalDependency)
	}
	var name string // (dependencyGID's, the last)
	for _, gid := range []string{taskGID, dependencyGID} {
		var err error
		if name, err = taskName(ctx, tx, gid); err != nil {
			return err
		}
		if name == "" {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE gid = ?", gid).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("task %s: %w", gid, ErrNotFound)
			}
		}
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?",
		taskGID, dependencyGID).Scan(&exists); err != nil {
		return err
	}
	if (exists > 0) == add {
		return nil
	}
	if add {
		if err := checkNewDependency(ctx, tx, taskGID, dependencyGID); err != nil {
			return err
		}
	}
	kind, opposite := OpAddDependency, OpRemoveDependency
	if !add {
		kind, opposite = opposite, kind
	}
	op := Op{Kind: kind, TaskGID: taskGID, State: OpPending, CreatedAt: formatTime(now)}
	if err := outbox.SetPayload(&op, outbox.Dependency{Dependency: dependencyGID, DependencyName: name}); err != nil {
		return err
	}
	if err := applyDependency(ctx, tx, op, false); err != nil {
		return err
	}
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.StateSet{OpPending}), opposite, taskGID)
	unsent, err := opsWhere(ctx, tx, dependencyIs(dependencyGID), where, args...)
	if err != nil {
		return err
	}
	n, err := deleteOps(ctx, tx, unsent)
	if err != nil {
		return fmt.Errorf("cancel unsent %s: %w", opposite, err)
	}
	if n > 0 {
		return nil // cancelled an unsent change
	}
	return saveOp(ctx, tx, &op)
}

// checkNewDependency refuses a link that would exceed Asana's limit or make a cycle.
func checkNewDependency(ctx context.Context, tx *sql.Tx, taskGID, dependencyGID string) error {
	for _, gid := range []string{taskGID, dependencyGID} {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_dependencies WHERE task_gid = ?1 OR dependency_gid = ?1", gid).Scan(&n); err != nil {
			return err
		}
		if n >= MaxDependencies {
			name, err := taskName(ctx, tx, gid)
			if err != nil {
				return err
			}
			return i18n.Errorf(tDependencyLimit, name, MaxDependencies)
		}
	}
	// A cycle: dependencyGID already waits (directly or not) for taskGID.
	var cycle int
	if err := tx.QueryRowContext(ctx, `WITH RECURSIVE waits(gid) AS (
			SELECT dependency_gid FROM task_dependencies WHERE task_gid = ?1
			UNION SELECT d.dependency_gid FROM task_dependencies d JOIN waits w ON d.task_gid = w.gid)
		SELECT count(*) FROM waits WHERE gid = ?2`, dependencyGID, taskGID).Scan(&cycle); err != nil {
		return err
	}
	if cycle > 0 {
		dependency, err := taskName(ctx, tx, dependencyGID)
		if err != nil {
			return err
		}
		task, err := taskName(ctx, tx, taskGID)
		if err != nil {
			return err
		}
		return i18n.Errorf(tDependencyCycle, dependency, task)
	}
	return nil
}

// taskDependencies returns the tasks gid waits for (dependents: the tasks waiting for gid).
func (s *Store) taskDependencies(ctx context.Context, gid string, dependents bool) ([]DependencyView, error) {
	self, other := "d.task_gid", "d.dependency_gid"
	waiting, blocker := "d.task_gid", "d.dependency_gid"
	if dependents {
		self, other = other, self
	}
	// The dependencies added and not sent yet (waiting task → the one it waits for).
	adds, err := opsWhere(ctx, s.db, nil, "kind = ? AND "+stateSQL("state", outbox.Undelivered), OpAddDependency)
	if err != nil {
		return nil, err
	}
	type edge struct{ waiting, blocker string }
	unsent := map[edge]bool{}
	for _, op := range adds {
		p, _ := outbox.BestEffortPayload[outbox.Dependency](op)
		unsent[edge{op.TaskGID, p.Dependency}] = true
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+waiting+`, `+blocker+`,
			COALESCE(t.name, r.name, ''), COALESCE(t.completed, r.completed, 0), COALESCE(t.resource_subtype, r.resource_subtype, '')
		FROM task_dependencies d LEFT JOIN tasks t ON t.gid = `+other+` LEFT JOIN task_refs r ON r.gid = `+other+`
		WHERE `+self+` = ? ORDER BY 4, 3`, gid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DependencyView{}
	for rows.Next() {
		var v DependencyView
		var e edge
		if err := rows.Scan(&e.waiting, &e.blocker, &v.Name, &v.Completed, &v.ResourceSubtype); err != nil {
			return nil, err
		}
		v.GID, v.Pending = e.blocker, unsent[e]
		if dependents {
			v.GID = e.waiting
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ResolveTaskGID checks that gid is a task in the store (or one referenced by a cached task).
func (s *Store) ResolveTaskGID(ctx context.Context, gid string) (string, error) {
	real, err := s.RealGID(ctx, gid)
	if err != nil {
		return "", err
	}
	name, err := taskName(ctx, s.db, real)
	if err != nil {
		return "", err
	}
	if name == "" {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE gid = ?", real).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			if IsLocalGID(gid) {
				// sent long ago: its mapping was pruned (see PruneResults)
				return "", i18n.Errorf(tLocalGIDExpired,
					gid, ErrNotFound, int(ResultGrace.Hours()/24))
			}
			return "", fmt.Errorf("task %s: %w", gid, ErrNotFound)
		}
	}
	return real, nil
}
