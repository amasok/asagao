package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// What a person's change of an approval's entry does, by kind (Issue #387, openspec/changes/
// outbox-core design-edit.md 2 章): each file that queues a domain's entries registers its
// kinds' editor next to their undo. An entry of a kind without one is not changed, added or
// put back (notEditable).

// entryEditor is how an entry of a kind is changed. base may be nil (the entry's base stays).
type entryEditor struct {
	// keys are what the entry changes by its payload keys ks (all it holds, or those a
	// person changes), as entries stacked on it are compared (entryKeysOf).
	keys func(op Op, ks []string) []string
	// check checks payload key k of c.next, touched and held, and writes in c.names the
	// names the entry shows of it. A key that is no field of the kind's is left alone.
	check func(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error
	// base makes next's base again, once op is undone, when what it changes is another.
	base func(ctx context.Context, tx *sql.Tx, op Op, next *Op) error
	// refresh makes the cache show next instead of op (refreshEntryTx).
	refresh refreshFunc
	// apply shows in the cache what the entry does, as when it was queued (notPutBack for a
	// kind that is neither added nor put back, and makes or says something new).
	apply func(ctx context.Context, tx *sql.Tx, op Op) error
	// keeper keeps what the cache shows and the entry does not hold (nil: it holds all).
	keeper *keeper
}

// refreshFunc is an entryEditor's refresh.
type refreshFunc = func(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error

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
// functions (base and keeper aside), is a programming error.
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

// notEditable is the refusal of an entry whose kind has no editor.
func notEditable(op Op) error {
	return &approval.NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind)}
}

// otherKeys are the keys (entryEditor's) of the kinds that are not changed in an approval,
// but change what an entry of one that is does: a delete queued later is a change of it.
var otherKeys = map[Kind]func(op Op) []string{}

// registerKeys sets the keys of kind k, which has no editor. It is called from init
// functions.
func registerKeys(k Kind, keys func(op Op) []string) {
	if _, dup := otherKeys[k]; dup || !k.Known() {
		panic(fmt.Sprintf("store: keys for outbox kind %q twice, or it is unknown", k))
	}
	otherKeys[k] = keys
}

// asGiven is the keys of a kind that changes the fields its payload keys name.
func asGiven(_ Op, ks []string) []string { return ks }

// prefixed is the keys of a kind that changes the fields its payload keys name of a thing
// that is not a task ("tag.color"; the workspace is none).
func prefixed(prefix string) func(Op, []string) []string {
	return func(_ Op, ks []string) []string {
		var out []string
		for _, k := range ks {
			if k != "workspace" {
				out = append(out, prefix+approval.FieldKey(k))
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
}

// itemFieldKeys is the keys of a kind that sets one field, a custom one or a GitHub
// item's, whichever of its payload keys change (fieldKeys).
func itemFieldKeys(op Op, _ []string) []string { return fieldKeys(op) }

// noKeys is the keys of a kind nothing queued later changes the same as.
func noKeys(Op, []string) []string { return nil }

// noCheck is the check of a kind whose values any text is.
func noCheck(context.Context, *sql.Tx, *entryCheck, string) error { return nil }

// noRefresh is the refresh of a kind whose change is shown elsewhere, or not at all.
func noRefresh(context.Context, *sql.Tx, editedApproval, Op, *Op, []string) error { return nil }

// checkNameEntry is the check of a kind of which only a name is changed (a section's, an
// option's).
func checkNameEntry(_ context.Context, _ *sql.Tx, c *entryCheck, k string) error {
	if k != "name" {
		return nil
	}
	return desk.CheckSectionName(strings.TrimSpace(outbox.FieldStr(*c.next, k)))
}

// notPutBack is the apply of a kind no person adds (approval.RowKinds) or puts back
// (restorable).
func notPutBack(_ context.Context, _ *sql.Tx, op Op) error { return notEditable(op) }

// refreshMade is the refresh of a kind that makes a thing: write writes the thing it made
// again, from the entry changed.
func refreshMade(write func(ctx context.Context, tx *sql.Tx, op Op) error) refreshFunc {
	return func(ctx context.Context, tx *sql.Tx, _ editedApproval, _ Op, next *Op, _ []string) error {
		return write(ctx, tx, *next)
	}
}

// refreshQueued is the refresh of a kind that changes a thing that is not a task: op undone
// (as when it is discarded), and the entries queued on the thing applied again by reapply
// (next's among them: its payload is written first).
func refreshQueued(reapply func(ctx context.Context, tx *sql.Tx, op Op) error) refreshFunc {
	return func(ctx context.Context, tx *sql.Tx, _ editedApproval, op Op, next *Op, _ []string) error {
		if err := undoers[op.Kind](ctx, tx, &op); err != nil {
			return err
		}
		return reapply(ctx, tx, *next)
	}
}

// refreshFields is refreshQueued for a kind whose fields are added and removed: one added
// gets its base (beforeValue; cur reads the thing's fields in the cache), one removed loses
// it.
func refreshFields(cur func(ctx context.Context, tx *sql.Tx, g string) (map[string]any, error),
	reapply func(ctx context.Context, tx *sql.Tx, op Op) error) refreshFunc {
	refresh := refreshQueued(reapply)
	return func(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
		now, err := cur(ctx, tx, op.TaskGID)
		if err != nil {
			return err
		}
		for _, k := range touched {
			if _, holds := outbox.Field(*next, k); !holds {
				delete(next.Base, k)
			} else if _, ok := next.Base[k]; !ok {
				next.Base[k] = beforeValue(a, op, k, now[k])
			}
		}
		return refresh(ctx, tx, a, op, next, touched)
	}
}

// refreshByUndo is the refresh of a kind whose change is undone and done again as a whole:
// op undone (as when it is discarded), next's base made again, next applied, and what is
// queued on the task applied again. What was kept of op is shown again, next's kept.
func refreshByUndo(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, _ []string) error {
	if err := undoers[op.Kind](ctx, tx, &op); err != nil {
		return err
	}
	if err := showKeptTx(ctx, tx, op, a.kept(op.ApprovalSeq), true); err != nil {
		return err
	}
	e := entryEditors[op.Kind]
	if e.base != nil {
		if err := e.base(ctx, tx, op, next); err != nil {
			return err
		}
	}
	kept, err := readKeptTx(ctx, tx, *next, nil)
	if err != nil {
		return err
	}
	a.keep(op.ApprovalSeq, kept)
	if err := e.apply(ctx, tx, *next); err != nil {
		return err
	}
	return reapplyTaskTx(ctx, tx, op.TaskGID)
}

// keyOf is the keys of a kind that changes the one thing payload key k names ("tag:<gid>").
func keyOf(prefix, k string) func(Op, []string) []string {
	return func(op Op, _ []string) []string {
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
// applyEditTx and a changed GitHub field by its kind's refresh.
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
