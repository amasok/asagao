package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What was made under a local-only task on its way to Asana, when Asana refuses to make
// it (Issue #472, openspec/changes/archive/2027-01-02-keep-refused-subtasks design.md): the subtasks made
// under it there, with theirs and their comments, were never sent, and would go with it.
// They come back to the desk with it, where they were made; what the desk cannot hold is
// recorded as dropped (readmodel.DiscardReasonNotKept), one by one. It is the same when the
// send is cancelled (Issue #480, cancelOpTx): "refused" below is either.

// returnWhy is how a send ended without its task made in Asana. What goes back to the desk
// does not depend on it: only what is said of it does.
type returnWhy struct {
	reason string      // of the records of the creates
	action desk.Action // of the rows of the activity
	// definite: Asana's answer to the last request said that it did not make the task
	// (sentSince).
	definite bool
	// the reasons of the records of a move under a task of the tree, of a move of one of
	// its tasks, and of what the desk cannot hold, which name a task
	parentGone, moved, notKept func(l i18n.Lang, name string) string
}

var (
	sendRefused = returnWhy{reason: readmodel.DiscardReasonRejected, action: desk.ActionReturnRejected, definite: true,
		parentGone: readmodel.DiscardReasonParentNotMade, moved: readmodel.DiscardReasonMovedNotMade, notKept: readmodel.DiscardReasonNotKept}
	sendCancelled = returnWhy{reason: readmodel.DiscardReasonCancelled, action: desk.ActionReturn,
		parentGone: readmodel.DiscardReasonParentCancelled, moved: readmodel.DiscardReasonMovedCancelled, notKept: readmodel.DiscardReasonNotKeptCancelled}
)

// refusedTask is a task not sent that goes back to the desk with the refused one.
type refusedTask struct {
	create Op
	parent string // the task it was made under (the payload's), "" for the refused one
	// fromDesk is whether it is a desk task being sent: it goes back to that one. The
	// others were made in the cache, and get a desk task of their own.
	fromDesk bool
	// commentsFromDesk are the add_comment entries on it that send a desk comment.
	commentsFromDesk map[int64]bool
}

// refusedTree is the tree that goes back to the desk.
type refusedTree struct {
	s       *Store
	ctx     context.Context
	tx      *sql.Tx
	now     time.Time
	why     returnWhy
	tasks   []refusedTask // the refused one first, each after its parent, siblings as made
	in      map[string]bool
	me      string // the user's gid in Asana
	writers map[string]string
	fields  map[string]fieldDef // the custom fields the cache knows
	out     []Discard
	kept    []notKept // what the desk cannot hold, recorded last
}

// notKept is a change the desk cannot hold: names says who or what its gids are.
type notKept struct {
	op    Op
	names []string
}

// returnRefusedTree returns to the desk the task whose create root Asana refused, or whose
// send was cancelled (why; recorded already), and every task not sent made under it, in tx,
// with their moves undone; and drops them from the cache and the outbox. It returns what it
// recorded, in order: the moves, the creates, and what the desk cannot hold. The approvals
// settling are its caller's to end, even when nothing is left in them.
func (s *Store) returnRefusedTree(ctx context.Context, tx *sql.Tx, root *Op, why returnWhy, now time.Time, settling ...string) ([]Discard, error) {
	r := &refusedTree{s: s, ctx: ctx, tx: tx, now: now, why: why, in: map[string]bool{}, writers: map[string]string{}}
	// (read before the entries and the tasks go: their rows of the activity tell them)
	notes, err := vanishingApprovalsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := r.collect(root); err != nil {
		return nil, err
	}
	if err := r.undoMoves(); err != nil {
		return nil, err
	}
	if err := r.returnTasks(); err != nil {
		return nil, err
	}
	if err := r.recordNotKept(); err != nil {
		return nil, err
	}
	if err := discardOpTx(ctx, tx, root); err != nil { // the tasks of the cache, and every entry of them
		return nil, err
	}
	for _, id := range settling {
		delete(notes, id)
	}
	return r.out, dropEmptiedApprovalsTx(ctx, tx, notes, now)
}

// cancelOpTx drops entry op, not sent, for the user (or an agent that may) who cancels it,
// as discardOpTx does; the send of a local-only task takes back to the desk what was made
// under it too (returnRefusedTree), and it returns what it recorded of that. settling are
// the approvals being discarded.
func (s *Store) cancelOpTx(ctx context.Context, tx *sql.Tx, op *Op, now time.Time, settling ...string) ([]Discard, error) {
	if op.Kind == OpCreateTask {
		send, err := deskSendOf(ctx, tx, op)
		if err != nil {
			return nil, err
		}
		if send {
			d, err := s.recordDiscard(ctx, tx, op, sendCancelled.reason, now)
			if err != nil {
				return nil, err
			}
			tree, err := s.returnRefusedTree(ctx, tx, op, sendCancelled, now, settling...)
			if err != nil {
				return nil, err
			}
			withdrawn, err := withdrawnDeletesTx(ctx, tx, d.ID)
			return slices.Concat([]Discard{d}, tree, withdrawn), err
		}
	}
	return nil, discardOpTx(ctx, tx, op)
}

// CancelOp drops the change id not sent (DiscardOp), and returns what it recorded: what
// went back to the desk with the send of a local-only task (Issue #480), none for another
// change. With shown, only while it is what shown is: changed when it is not, or is gone
// (nothing was done: read it again), compared in the transaction that drops it.
func (s *Store) CancelOp(ctx context.Context, id int64, shown *Op) (ds []Discard, changed bool, err error) {
	// The user drops it, and what undoing it drops with it (design-record.md 2.2): the
	// discarded lines say user_discarded, by the user's entry point.
	changed, err = s.resolveOp(withDropWhy(ctx, audit.ReasonUserDiscarded), id, shown, func(ctx context.Context, tx *sql.Tx, op *Op) (err error) {
		ds, err = s.cancelOpTx(ctx, tx, op, time.Now())
		return err
	})
	if err != nil || changed {
		return nil, changed, err
	}
	return ds, false, nil
}

// PreviewCancel is what cancelling the changes shown, one after the other, would do: it is
// done and put back, so that it says what CancelOp does.
func (s *Store) PreviewCancel(ctx context.Context, shown []Op) ([]readmodel.CancelPreview, error) {
	out := make([]readmodel.CancelPreview, len(shown))
	err := s.tx(withDropWhy(ctx, audit.ReasonUserDiscarded), func(tx *sql.Tx) error {
		for i := range shown {
			op, err := getOpTx(ctx, tx, shown[i].ID)
			if errors.Is(err, ErrNotFound) {
				out[i].Gone = true
				continue
			} else if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "SAVEPOINT cancel"); err != nil {
				return err
			}
			if err = ensureResolvable(ctx, tx, op); err == nil {
				out[i].Discards, err = s.cancelOpTx(ctx, tx, op, time.Now())
			}
			if err != nil { // (refused: the others are not)
				out[i] = readmodel.CancelPreview{Err: err}
				if _, err := tx.ExecContext(ctx, "ROLLBACK TO cancel"); err != nil {
					return err
				}
			}
		}
		return errPutBack
	})
	if errors.Is(err, errPutBack) {
		err = nil
	}
	return out, err
}

// collect finds the tree by where its tasks were made (the parent their creates name), not
// by where the cache shows them: one moved out of it cannot be sent either, as the create
// of its parent goes.
func (r *refusedTree) collect(root *Op) error {
	creates, err := opsWhere(r.ctx, r.tx, nil, "kind = ?", OpCreateTask)
	if err != nil {
		return err
	}
	under := map[string][]refusedTask{}
	for _, op := range creates { // in the order they were made
		p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
		if p.Parent != "" && op.ID != root.ID {
			under[p.Parent] = append(under[p.Parent], refusedTask{create: op, parent: p.Parent})
		}
	}
	queue := []refusedTask{{create: *root}}
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		g := t.create.TaskGID
		if r.in[g] {
			continue
		}
		var cached int
		if err := r.tx.QueryRowContext(r.ctx, "SELECT count(*) FROM tasks WHERE gid = ?", g).Scan(&cached); err != nil {
			return err
		}
		if cached == 0 && t.parent != "" { // (nothing to make it from)
			continue
		}
		if t.fromDesk, err = deskSendOf(r.ctx, r.tx, &t.create); err != nil {
			return err
		}
		comments, err := opsWhere(r.ctx, r.tx, nil, "kind = ? AND task_gid = ?", OpAddComment, g)
		if err != nil {
			return err
		}
		t.commentsFromDesk = map[int64]bool{}
		for _, c := range comments {
			if t.commentsFromDesk[c.ID], err = deskSendOf(r.ctx, r.tx, &c); err != nil {
				return err
			}
		}
		r.in[g] = true
		r.tasks = append(r.tasks, t)
		// (each after its parent, the parents in order: the list is read from the front)
		queue = append(queue, under[g]...)
	}
	if err := scanIfAny(r.tx.QueryRowContext(r.ctx, "SELECT value FROM sync_state WHERE key = ?", keyMeGID), &r.me); err != nil {
		return err
	}
	r.fields, err = loadFieldDefs(r.ctx, r.tx)
	return err
}

// --- moves ---

// undoMoves takes back, and records, the unsent parent changes the tree is part of: those
// of its tasks, which go back where they were made, and those that put other tasks under
// one of it, which go back where they were. Then the cache has the tree as it was made,
// and nothing else under it.
func (r *refusedTree) undoMoves() error {
	moves, err := opsWhere(r.ctx, r.tx, func(op Op) bool { return r.in[op.TaskGID] }, "kind = ?", OpSetParent)
	if err != nil {
		return err
	}
	for _, m := range slices.Backward(moves) { // the newest first: each goes back to what the one before gave
		op, err := getOpTx(r.ctx, r.tx, m.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		name, err := taskLabel(r.ctx, r.tx, op.TaskGID)
		if err != nil {
			return err
		}
		if err := r.record(op, r.why.moved(i18n.Default(), name)); err != nil {
			return err
		}
		if err := discardOpTx(r.ctx, r.tx, op); err != nil {
			return err
		}
	}
	// A change queued again (requeue) has a newer number than one made after it, and undoing
	// them in that order may leave the task elsewhere: where it was made says its create.
	for _, t := range r.tasks {
		if t.parent != "" {
			if err := setParent(r.ctx, r.tx, t.create.TaskGID, t.parent); err != nil {
				return err
			}
		}
	}
	for _, t := range r.tasks {
		if err := undoSetParentsTo(r.ctx, r.tx, t.create.TaskGID, func(move *Op) error {
			p, _ := outbox.BestEffortPayload[outbox.SetParent](*move)
			to, err := taskLabel(r.ctx, r.tx, p.Parent)
			if err != nil {
				return err
			}
			return r.record(move, r.why.parentGone(i18n.Default(), to))
		}); err != nil {
			return err
		}
	}
	return r.letOutOthers()
}

// letOutOthers puts the local tasks still shown under the tree that are not of it where
// they belong, for they are sent on their own: the copy of an Asana task that was under it
// (its duplicate does not wait for the tree) next to that task.
func (r *refusedTree) letOutOthers() error {
	ops, err := opsWhere(r.ctx, r.tx, func(op Op) bool { return !r.in[op.TaskGID] }, "kind IN (?, ?)", OpCreateTask, OpDuplicateTask)
	if err != nil {
		return err
	}
	for _, op := range ops {
		home := ""
		if op.Kind == OpDuplicateTask {
			p, _ := outbox.BestEffortPayload[outbox.DuplicateTask](op)
			if home, err = taskCacheStr(r.ctx, r.tx, p.Source, "parent_gid"); err != nil {
				return err
			}
		} else {
			p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
			if home, err = realTaskGID(r.ctx, r.tx, p.Parent); err != nil {
				return err
			}
		}
		if r.in[home] {
			continue // (never: what is under the tree was let out, or is of it)
		}
		shown, err := taskCacheStr(r.ctx, r.tx, op.TaskGID, "parent_gid")
		if err != nil {
			return err
		}
		if r.in[shown] { // (its parent's count of subtasks is not told: a pull brings it)
			if _, err := r.tx.ExecContext(r.ctx, "UPDATE tasks SET parent_gid = ?, subtask_position = NULL WHERE gid = ?", home, op.TaskGID); err != nil {
				return err
			}
		}
		// A change of its own that took it out of the tree starts from there now.
		own, err := unsentSetParents(r.ctx, r.tx, " AND task_gid = ?", op.TaskGID)
		if err != nil {
			return err
		}
		for _, m := range own {
			if from, _ := m.Base["parent"].(string); r.in[from] {
				if err := saveSetParentBase(r.ctx, r.tx, m, map[string]any{"parent": home}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// --- the tasks ---

// returnTasks returns the tasks of the tree to the desk, from the top.
func (r *refusedTree) returnTasks() error {
	deskOf := map[string]string{} // the desk task of each
	for i, t := range r.tasks {
		g := t.create.TaskGID
		if i > 0 { // (the refused one is recorded already)
			if err := r.record(&t.create, r.why.reason); err != nil {
				return err
			}
		}
		cached, err := r.cachedTask(g)
		if err != nil {
			return err
		}
		if t.fromDesk {
			rows, err := deskTasksSentAs(r.ctx, r.tx, g)
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				deskOf[g] = rows[0].GID
				// (not the assignee the send itself gave it: the user, in My Tasks)
				var target readmodel.DeskSendTarget
				_ = termsafe.Unmarshal([]byte(rows[0].SendTarget), &target)
				if cached.assignee != target.Assignee {
					if err := r.keepAssignee(g, cached.assignee); err != nil {
						return err
					}
				}
			}
			if err := deskReturnSend(r.ctx, r.tx, g, r.why.action, r.why.definite, r.now); err != nil {
				return err
			}
		} else {
			if deskOf[g], err = r.makeTask(t, cached, deskOf[t.parent]); err != nil {
				return err
			}
			if cached.assignee != "" && cached.assignee != r.me {
				if err := r.keepAssignee(g, cached.assignee); err != nil {
					return err
				}
			}
		}
		if err := r.returnComments(t, deskOf[g]); err != nil {
			return err
		}
		if err := r.keepRest(t, cached, deskOf[g]); err != nil {
			return err
		}
	}
	return nil
}

// refusedValues are a task's values in the cache, those the desk cannot hold included.
type refusedValues struct {
	cachedTask
	approval, customType, customStatus string
	liked                              bool
	fields                             map[string][2]string
}

func (r *refusedTree) cachedTask(g string) (refusedValues, error) {
	v := refusedValues{cachedTask: cachedTask{gid: g}}
	err := scanIfAny(r.tx.QueryRowContext(r.ctx, `SELECT name, COALESCE(notes, ''), COALESCE(html_notes, ''), COALESCE(due_on, ''),
		COALESCE(start_on, ''), COALESCE(assignee_gid, ''), completed, COALESCE(resource_subtype, ''), approval_status,
		custom_type_gid, custom_type_status_gid, liked FROM tasks WHERE gid = ?`, g),
		&v.name, &v.notes, &v.html, &v.dueOn, &v.startOn, &v.assignee, &v.completed, &v.subtype, &v.approval,
		&v.customType, &v.customStatus, &v.liked)
	if err != nil {
		return v, err
	}
	v.fields, err = cachedFields(r.ctx, r.tx, g)
	return v, err
}

// makeTask makes the desk task of t, made in the cache, under desk task parent, and
// returns its gid. Its writer is the agent whose approval it came with, else the system:
// the outbox does not say who made it (design 2.4).
func (r *refusedTree) makeTask(t refusedTask, v refusedValues, parent string) (string, error) {
	// (read now: the parent may have moved to another project as it came back)
	p, err := deskTaskRow(r.ctx, r.tx, parent)
	if err != nil {
		return "", err
	}
	row := readmodel.DeskTaskRow{ProjectGID: p.ProjectGID, ParentGID: parent, Name: v.name, NotesMD: markdownOr(v.html, v.notes),
		Completed: v.completed, DueOn: v.dueOn, StartOn: v.startOn, ResourceSubtype: desk.SubtypeDefault}
	if v.subtype == desk.SubtypeMilestone { // it has no start date
		row.ResourceSubtype, row.StartOn = v.subtype, ""
	}
	if v.assignee != "" && v.assignee == r.me {
		row.Assignee = desk.AssigneeMe
	}
	w, err := r.writeAs(t.create.ApprovalID)
	if err != nil {
		return "", err
	}
	g, err := w.insertTask(row)
	if err != nil {
		return "", err
	}
	if row.Assignee == "" { // (insertTask gives an agent's task to the agent)
		if _, err := w.exec("UPDATE desk_tasks SET assignee = '', assignee_by = '', assignee_at = '' WHERE gid = ?", g); err != nil {
			return "", err
		}
	}
	if err := w.returnFields(g, v.fields, nil); err != nil {
		return "", err
	}
	return g, systemWrite(r.ctx, r.tx, r.now).log(r.why.action, g, row.ProjectGID, row.Name)
}

// markdownOr is rich text html as Markdown, or plain when that says nothing.
func markdownOr(html, plain string) string {
	if md := notesMarkdown(html, plain); !isBlank(md) {
		return md
	}
	return plain
}

// writeAs is a write to the desk by who made the entries of approval id (an agent), or by
// the system for none: an entry with no approval may be the user's, or an agent's whose
// writes wait for none.
func (r *refusedTree) writeAs(id string) (*deskWrite, error) {
	w := systemWrite(r.ctx, r.tx, r.now)
	if id == "" {
		return w, nil
	}
	by, ok := r.writers[id]
	if !ok {
		if err := scanIfAny(r.tx.QueryRowContext(r.ctx, "SELECT created_by FROM approvals WHERE id = ?", id), &by); err != nil {
			return nil, err
		}
		r.writers[id] = by
	}
	if desk.IsAI(by) {
		w.by = by
	}
	return w, nil
}

// returnComments adds to desk task g the comments written on t in the cache, as written
// and when; those sent from the desk went back with their task. An agent's asks nothing of
// the user (it was for Asana), so it awaits no reply, unless one of the task does already:
// that one would be hidden behind it.
func (r *refusedTree) returnComments(t refusedTask, g string) error {
	ops, err := opsWhere(r.ctx, r.tx, nil, "kind = ? AND task_gid = ?", OpAddComment, t.create.TaskGID)
	if err != nil || len(ops) == 0 {
		return err
	}
	awaits, err := deskAwaitsReplyTx(r.ctx, r.tx, g)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if t.commentsFromDesk[op.ID] {
			if err := deskReturnOp(r.ctx, r.tx, &op, r.why.action, r.why.definite, r.now); err != nil {
				return err
			}
			continue
		}
		p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
		text := markdownOr(p.HTMLText, p.Text)
		if isBlank(text) { // (not one the desk can hold)
			r.kept = append(r.kept, notKept{op: op})
			continue
		}
		at := op.CreatedAt
		if err := scanIfAny(r.tx.QueryRowContext(r.ctx, "SELECT created_at FROM stories WHERE gid = ?", p.StoryGID), &at); err != nil {
			return err
		}
		w, err := r.writeAs(op.ApprovalID)
		if err != nil {
			return err
		}
		if written, err := time.Parse(time.RFC3339, at); err == nil {
			at = deskTime(written)
		} else {
			at = w.at
		}
		waived := ""
		if desk.AwaitsReply(w.by) && !awaits {
			waived = w.at
		}
		if _, err := w.exec(`INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at, reply_waived_at)
			VALUES(?, ?, ?, ?, ?, ?, ?)`, newDeskGID(), g, text, at, w.by, at, waived); err != nil {
			return err
		}
	}
	return nil
}

// deskAwaitsReplyTx reports whether the last counted comment of desk task g is an agent's
// that was not said to need no reply, as deskAwaitingReplies reads it, whether or not the
// task is completed (it may be opened again).
func deskAwaitsReplyTx(ctx context.Context, tx *sql.Tx, g string) (bool, error) {
	var by, waived string
	err := scanIfAny(tx.QueryRowContext(ctx, "SELECT "+replyByExpr+`, c.reply_waived_at FROM desk_comments c
		JOIN desk_tasks t ON t.gid = c.task_gid
		WHERE c.task_gid = ? AND c.source_by = '' AND c.created_by <> ? AND c.created_at <> t.created_at
		ORDER BY c.created_at DESC, c.rowid DESC LIMIT 1`, g, desk.BySystem), &by, &waived)
	return err == nil && waived == "" && desk.AwaitsReply(by), err
}

// --- what the desk cannot hold ---

// keepAssignee keeps that task g was given to user, "" for no one.
func (r *refusedTree) keepAssignee(g, user string) error {
	name := ""
	if user != "" {
		var err error
		if name, err = r.nameOf("SELECT name FROM users WHERE gid = ?", user); err != nil {
			return err
		}
	}
	return r.keepUpdate(g, map[string]any{"assignee": user}, name)
}

// keepUpdate keeps fields of task g as a change of its own, names saying what their gids are.
func (r *refusedTree) keepUpdate(g string, fields map[string]any, names ...string) error {
	op, err := outbox.NewEntry(OpUpdateTask, g, fields)
	if err != nil {
		return err
	}
	r.kept = append(r.kept, notKept{op: op, names: slices.DeleteFunc(names, func(n string) bool { return n == "" })})
	return nil
}

// keepRest keeps what desk task g, t come back, cannot hold of t besides its assignee: its
// kind, a like, the values of fields the cache does not know, and every entry of it that
// is not in the values that came back.
func (r *refusedTree) keepRest(t refusedTask, v refusedValues, g string) error {
	if !v.deskKind() {
		fields := map[string]any{"resource_subtype": v.subtype}
		var names []string
		if v.subtype == task.SubtypeCustom {
			for _, c := range []struct{ key, gid, query string }{
				{"custom_type", v.customType, "SELECT name FROM custom_types WHERE gid = ?"},
				{"custom_type_status_option", v.customStatus, "SELECT name FROM custom_type_status_options WHERE gid = ?"},
			} {
				if c.gid == "" {
					continue
				}
				fields[c.key] = c.gid
				name, err := r.nameOf(c.query, c.gid)
				if err != nil {
					return err
				}
				names = append(names, name)
			}
		} else if v.approval != "" {
			fields["approval_status"] = v.approval
		}
		if err := r.keepUpdate(v.gid, fields, names...); err != nil {
			return err
		}
	}
	if v.liked {
		if err := r.keepUpdate(v.gid, map[string]any{"liked": true}); err != nil {
			return err
		}
	}
	entries, err := opsWhere(r.ctx, r.tx, nil, "task_gid = ?", t.create.TaskGID)
	if err != nil {
		return err
	}
	fieldNames := map[string]string{}
	for _, op := range entries {
		switch op.Kind {
		case OpCreateTask, OpAddComment: // returned
			continue
		case OpUpdateTask, OpSetCustomField: // its values are in the cache's
			if p, err := outbox.BestEffortPayload[outbox.SetCustomField](op); op.Kind == OpSetCustomField && err == nil {
				fieldNames[p.Field] = p.FieldName
			}
			if outbox.Readable(op) == nil {
				continue
			}
		case OpAddDependency: // the links of the desk, which stay there
			if t.fromDesk {
				continue
			}
		}
		r.kept = append(r.kept, notKept{op: op})
	}
	return r.keepUnknownFields(v, g, fieldNames)
}

// keepUnknownFields keeps the values v has of custom fields the cache does not know (any
// more), but those desk task g has: a value of no field does not go back to it. names are
// those the entries of the task give the fields.
func (r *refusedTree) keepUnknownFields(v refusedValues, g string, names map[string]string) error {
	var gids []string
	for f := range v.fields {
		if _, known := r.fields[f]; !known {
			gids = append(gids, f)
		}
	}
	if len(gids) == 0 {
		return nil
	}
	rows, err := deskFieldRows(r.ctx, r.tx, []string{g})
	if err != nil {
		return err
	}
	gids = slices.DeleteFunc(gids, func(f string) bool {
		return slices.ContainsFunc(rows, func(d readmodel.DeskFieldRow) bool { return d.FieldGID == f && d.Value == v.fields[f][0] })
	})
	slices.Sort(gids)
	for _, f := range gids {
		value, err := decodeCFValue(v.fields[f][0])
		if err != nil {
			return err
		}
		if value == nil {
			continue
		}
		name := names[f]
		if name == "" {
			name = f
		}
		op := Op{Kind: OpSetCustomField, TaskGID: v.gid}
		if err := outbox.SetPayload(&op, outbox.SetCustomField{Field: f, FieldName: name, Value: value, Display: v.fields[f][1]}); err != nil {
			return err
		}
		r.kept = append(r.kept, notKept{op: op})
	}
	return nil
}

// recordNotKept records what the desk cannot hold, after everything else: the list of the
// dropped changes shows the newest first, and this is what the user has to add again.
func (r *refusedTree) recordNotKept() error {
	l := i18n.Default()
	for _, k := range r.kept {
		name, err := taskLabel(r.ctx, r.tx, k.op.TaskGID)
		if err != nil {
			return err
		}
		if err := r.record(&k.op, r.why.notKept(l, name)); err != nil {
			return err
		}
		if len(k.names) == 0 {
			continue
		}
		d := &r.out[len(r.out)-1]
		d.Summary = strings.TrimSpace(d.Summary + " (" + strings.Join(k.names, tValuesSeparator.In(l)) + ")")
		if _, err := r.tx.ExecContext(r.ctx, "UPDATE discarded_changes SET summary = ? WHERE id = ?", d.Summary, d.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *refusedTree) record(op *Op, reason string) error {
	d, err := r.s.recordDiscard(r.ctx, r.tx, op, reason, r.now)
	if err != nil {
		return err
	}
	r.out = append(r.out, d)
	return nil
}

// nameOf is the name query reads of g, or g itself when the cache has none.
func (r *refusedTree) nameOf(query, g string) (string, error) {
	var name string
	if err := scanIfAny(r.tx.QueryRowContext(r.ctx, query, g), &name); err != nil || name != "" {
		return name, err
	}
	return g, nil
}

// --- approvals ---

// dropEmptiedApprovalsTx removes the approvals awaiting the user or held (notes, read
// before) whose last entries tx dropped, once sealed, and says so to whoever waits on them
// (approval_rejected, by the system). Another one left empty is not touched: one being
// built is its call's (sealApprovalTx), and removing it would let the same number be made
// again.
func dropEmptiedApprovalsTx(ctx context.Context, tx *sql.Tx, notes map[string]approvalNote, now time.Time) error {
	for _, id := range shrunkOf(tx) {
		n, ok := notes[id]
		if !ok {
			continue
		}
		var empty int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM approvals WHERE id = ? AND sealed_at <> ''
			AND NOT EXISTS (SELECT 1 FROM outbox WHERE approval_id = approvals.id)`, id).Scan(&empty); err != nil {
			return err
		}
		if empty == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM approvals WHERE id = ?", id); err != nil {
			return err
		}
		if err := logApprovalTx(ctx, tx, n, desk.ActionApprovalRejected, desk.BySystem, now); err != nil {
			return err
		}
	}
	return nil
}
