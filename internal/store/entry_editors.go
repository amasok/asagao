package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// What a person's change of an approval's entry does, by kind (Issue #387, openspec/changes/
// outbox-core design-edit.md 2 章): each file that queues a domain's entries registers its
// kinds' editor next to their undo. A kind not registered yet (a thing's that is not a
// task) goes through the switches of approvals_edit_objects.go.

// entryEditor is how an entry of a kind is changed. base may be nil (the entry's base stays).
type entryEditor struct {
	// keys are what the entry changes, as entries stacked on it are compared (entryKeys).
	keys func(op Op) []string
	// check checks payload key k of c.next, touched and held, and writes in c.names the
	// names the entry shows of it. A key that is no field of the kind's is left alone.
	check func(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error
	// base makes next's base again, once op is undone, when what it changes is another.
	base func(ctx context.Context, tx *sql.Tx, op Op, next *Op) error
	// refresh makes the cache show next instead of op (refreshEntryTx).
	refresh func(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error
	// apply shows in the cache what the entry does, as when it was queued.
	apply func(ctx context.Context, tx *sql.Tx, op Op) error
}

// entryCheck is an entry whose values are checked (checkEntryTx).
type entryCheck struct {
	a     editedApproval
	ws    string         // the workspace of the task ("": not known)
	op    Op             // as it was
	next  *Op            // changed
	names map[string]any // payload keys written to next once every value is checked
}

var entryEditors = map[Kind]entryEditor{}

// registerEditor sets how entries of kinds are changed. It is called from init functions:
// a kind registered twice or unknown to domain/outbox, or an editor without one of its
// functions (base aside), is a programming error.
func registerEditor(e entryEditor, kinds ...Kind) {
	for _, k := range kinds {
		if !k.Known() {
			panic(fmt.Sprintf("store: editor for unknown outbox kind %q", k))
		}
		if _, dup := entryEditors[k]; dup {
			panic(fmt.Sprintf("store: two editors for outbox kind %q", k))
		}
		if e.keys == nil || e.check == nil || e.refresh == nil || e.apply == nil {
			panic(fmt.Sprintf("store: incomplete editor for outbox kind %q", k))
		}
		entryEditors[k] = e
	}
}

// refreshByUndo is the refresh of a kind whose change is undone and done again as a whole:
// op undone (as when it is discarded), next's base made again, next applied, and what is
// queued on the task applied again.
func refreshByUndo(ctx context.Context, tx *sql.Tx, _ editedApproval, op Op, next *Op, _ []string) error {
	if err := undoers[op.Kind](ctx, tx, &op); err != nil {
		return err
	}
	e := entryEditors[op.Kind]
	if e.base != nil {
		if err := e.base(ctx, tx, op, next); err != nil {
			return err
		}
	}
	if err := e.apply(ctx, tx, *next); err != nil {
		return err
	}
	return reapplyTaskTx(ctx, tx, op.TaskGID)
}

// keyOf is the keys of a kind that changes the one thing payload key k names ("tag:<gid>").
func keyOf(prefix, k string) func(Op) []string {
	return func(op Op) []string {
		if s := outbox.FieldStr(op, k); s != "" {
			return []string{prefix + s}
		}
		return nil
	}
}

// relation is a link of a task an entry adds or removes.
type relation struct {
	count     string // the query counting the link of a task (?) with a thing (?)
	key, name string // the payload keys of the thing and of its name
}

// present reports whether the link of entry op is in the cache now, and names its thing.
func (r relation) present(ctx context.Context, tx *sql.Tx, op Op) (bool, string, error) {
	g, what := outbox.FieldStr(op, r.key), outbox.FieldStr(op, r.name)
	if what == "" {
		what = g
	}
	var n int
	err := tx.QueryRowContext(ctx, r.count, op.TaskGID, g).Scan(&n)
	return n > 0, what, err
}

// adding is the apply of a kind that adds the link with write: refused when the task has it
// already.
func (r relation) adding(write func(context.Context, *sql.Tx, Op) error) func(context.Context, *sql.Tx, Op) error {
	return func(ctx context.Context, tx *sql.Tx, op Op) error {
		if has, what, err := r.present(ctx, tx, op); err != nil {
			return err
		} else if has {
			return editErr(tEditHas, what)
		}
		return write(ctx, tx, op)
	}
}

// removing is the apply of a kind that removes the link with write: refused when the task
// does not have it.
func (r relation) removing(write func(context.Context, *sql.Tx, Op) error) func(context.Context, *sql.Tx, Op) error {
	return func(ctx context.Context, tx *sql.Tx, op Op) error {
		if has, what, err := r.present(ctx, tx, op); err != nil {
			return err
		} else if !has {
			return editErr(tEditHasNot, what)
		}
		return write(ctx, tx, op)
	}
}

// reapplier applies again the entries of some kinds queued and not sent on a task.
type reapplier struct {
	apply func(ctx context.Context, tx *sql.Tx, taskGID string) error
	// discarded: after entries of an approval are undone (undoApprovalOpsTx); edited: after
	// one is changed, added or put back (reapplyTaskTx).
	discarded, edited bool
}

// reappliers are in the order they run. Where one is not used, that is dealt with
// elsewhere: the parent of a discarded entry by dropSetParent, a changed comment by
// applyEditTx and a changed GitHub field by refreshObjectTx.
var reappliers = []reapplier{
	{apply: reapplyUpdates, discarded: true, edited: true},
	{apply: reapplyTagOps, discarded: true, edited: true},
	{apply: reapplyCustomFieldOps, discarded: true, edited: true},
	{apply: reapplyStoryOps, discarded: true},
	{apply: reapplyRelationOps, discarded: true, edited: true},
	{apply: reapplyDependencyOps, discarded: true, edited: true},
	{apply: reapplyGitHubFieldOps, discarded: true},
	{apply: reapplySetParent, edited: true},
}

// reapplyTaskTx applies again what is queued and not sent on task g after an entry of an
// approval is changed, added or put back.
func reapplyTaskTx(ctx context.Context, tx *sql.Tx, g string) error {
	for _, r := range reappliers {
		if !r.edited {
			continue
		}
		if err := r.apply(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}

// reapplyDiscardedTx applies again what is queued and not sent on task g after entries of an
// approval are undone: the user's values stay shown (design-tui.md 6 章).
func reapplyDiscardedTx(ctx context.Context, tx *sql.Tx, g string) error {
	for _, r := range reappliers {
		if !r.discarded {
			continue
		}
		if err := r.apply(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}
