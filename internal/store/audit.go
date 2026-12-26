package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The record of the writes (Issue #190, design-record.md 2.1): every entry saveOp queues
// or folds into is a queued line, and every entry a local write makes pointless and
// dropQueued removes is a discarded line (superseded) with the queued line of the write
// that dropped it (cancels). The lines of a transaction are kept until it commits and
// written then (none when it fails). The push's own rewrites carry audit.Internal and
// write none (its lines are its wrapper's, stage 3).

// SetAudit sets the record of the writes the store appends to (nil: none). Call it before
// the store is used.
func (s *Store) SetAudit(l *audit.Log) { s.audit = l }

// auditBuf holds the lines of one transaction until it commits.
type auditBuf struct {
	lines []pendingLine
	// requeued are the entries requeue took out of the queue, by the Op saveOp is given
	// next: their new line says the old number (prev_op) and compares with the old entry.
	requeued map[*Op]Op
}

type pendingLine struct {
	ctx context.Context
	rec audit.Record
}

// txAudit maps the transactions of stores with a record to their lines (s.tx keeps them).
var txAudit sync.Map // *sql.Tx -> *auditBuf

func auditBufOf(tx *sql.Tx) *auditBuf {
	if v, ok := txAudit.Load(tx); ok {
		return v.(*auditBuf)
	}
	return nil
}

// flushAudit writes the lines of a transaction that committed. What the record could not
// write is told by audit.Log (to the context's WithNotify): the write went ahead.
func (s *Store) flushAudit(buf *auditBuf) {
	for _, l := range buf.lines {
		_ = s.audit.Write(l.ctx, l.rec)
	}
}

// errNoWho is a write whose context says neither who writes nor that the push writes it:
// an entry point that forgot to say who it is. Only tests get it (a store with a record);
// otherwise the line is written as the process's entry point with tool "unknown".
var errNoWho = errors.New("store: a write with neither audit.Who nor audit.Internal in its context")

// recording returns the lines of tx when a write of ctx is to be recorded (nil when the
// store has no record, or the push writes it), or errNoWho in a test.
func recording(ctx context.Context, tx *sql.Tx) (*auditBuf, error) {
	buf := auditBufOf(tx)
	if buf == nil || audit.IsInternal(ctx) {
		return nil, nil
	}
	if _, ok := audit.WhoFrom(ctx); !ok && testing.Testing() {
		return nil, errNoWho
	}
	return buf, nil
}

// queuedLine is the line saveOp writes once it saved op, read before it saved it.
type queuedLine struct {
	ctx    context.Context
	buf    *auditBuf
	old    *Op // the entry as it was (nil: a new one)
	prevOp int64
}

// startQueued reads what saveOp is about to change (nil: nothing to record).
func startQueued(ctx context.Context, tx *sql.Tx, op *Op) (*queuedLine, error) {
	buf, err := recording(ctx, tx)
	if buf == nil || err != nil {
		return nil, err
	}
	q := &queuedLine{ctx: ctx, buf: buf}
	if prev, ok := buf.requeued[op]; ok {
		delete(buf.requeued, op)
		q.old, q.prevOp = &prev, prev.ID
	} else if op.ID != 0 {
		if old, err := getOpTx(ctx, tx, op.ID); err == nil {
			q.old = old
		}
	}
	return q, nil
}

// finish keeps the queued line of op, saved.
func (q *queuedLine) finish(tx *sql.Tx, op *Op) {
	if q == nil {
		return
	}
	r := entryRecord(q.ctx, tx, op, audit.EventQueued)
	r.PrevOp = q.prevOp
	var prev map[string]any
	if q.old != nil {
		prev = outbox.PayloadFields(*q.old)
	}
	r.Changes, r.Item = opChanges(op.Kind, prev, outbox.PayloadFields(*op), op.Base, q.old != nil)
	q.buf.lines = append(q.buf.lines, pendingLine{q.ctx, r})
}

// dropWhyKey carries why the entries a write drops go (dropQueued).
type dropWhyKey struct{}

// withDropWhy says why the entries dropQueued drops within ctx go: audit.ReasonSuperseded
// (the default), audit.ReasonRequeued, audit.ReasonUserDiscarded (DiscardOp: the user
// drops it, and what its undoing drops with it), or "" when nothing is to be written.
func withDropWhy(ctx context.Context, why string) context.Context {
	return context.WithValue(ctx, dropWhyKey{}, why)
}

func dropWhy(ctx context.Context) string {
	if why, ok := ctx.Value(dropWhyKey{}).(string); ok {
		return why
	}
	return audit.ReasonSuperseded
}

// dropQueued removes outbox entry id, which a local write made pointless (moved back,
// set back to its value, undone, its task deleted before it was sent, ...): every entry a
// write removes goes through here, but the push's (its completions), reset's and
// discard.go's (TestOnlyDropQueuedDeletesFromTheOutbox). The record gets the queued line
// of the write that dropped it (op: its number, cancels) and its discarded line (reason:
// dropWhy(ctx)); a requeue and a discard by the user only the discarded one.
func dropQueued(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := dropQueuedOp(ctx, tx, id)
	return err
}

// dropQueuedOp is dropQueued, returning the entry it dropped (nil when it was not read:
// nothing is recorded).
func dropQueuedOp(ctx context.Context, tx *sql.Tx, id int64) (*Op, error) {
	// only the entries the write may change (approvals.go)
	if err := guardRows(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := noteShrunkTx(ctx, tx, id); err != nil {
		return nil, err
	}
	if d, ok := pushDropping(ctx, tx); ok {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			op = nil
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", id); err != nil {
			return nil, err
		}
		pushDropLine(ctx, tx, d, op)
		return op, nil
	}
	why := dropWhy(ctx)
	var buf *auditBuf
	var op *Op
	if why != "" {
		var err error
		if buf, err = recording(ctx, tx); err != nil {
			return nil, err
		}
	}
	if buf != nil {
		if o, err := getOpTx(ctx, tx, id); err == nil {
			op = o
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", id); err != nil {
		return nil, err
	}
	// A write that drops an entry (set back to its value, a discard) changed the cache and
	// the unsent count: a running TUI reads them again (Asana's revision, Issue #283).
	if err := bumpAsanaRevUnlessInternal(ctx, tx); err != nil {
		return nil, err
	}
	if buf == nil || op == nil {
		return op, nil
	}
	if why == audit.ReasonSuperseded {
		// the write that dropped it says what it took back; a requeue and a discard by the
		// user write the discarded line alone
		q := entryRecord(ctx, tx, op, audit.EventQueued)
		q.Cancels = true
		// the write takes all of the entry back: from what it set to its base
		q.Changes, q.Item = opChanges(op.Kind, outbox.PayloadFields(*op), nil, op.Base, true)
		buf.lines = append(buf.lines, pendingLine{ctx, q})
	}
	r := entryRecord(ctx, tx, op, audit.EventResult)
	r.Result, r.Attempts = audit.ResultDiscarded, op.Attempts
	r.Reason = &audit.Reason{Code: why}
	buf.lines = append(buf.lines, pendingLine{ctx, r})
	return op, nil
}

// pushDropping is the mark of the push's wrapper (audit.PushDrop) when the entries a write
// of ctx drops are to be written as the push's discarded lines: the store has a record,
// the push writes (audit.Internal), and the entries go (not a requeue, which saves them
// again, nor a drop that writes nothing).
func pushDropping(ctx context.Context, tx *sql.Tx) (audit.PushDrop, bool) {
	if auditBufOf(tx) == nil || !audit.IsInternal(ctx) {
		return audit.PushDrop{}, false
	}
	d, ok := audit.PushDropFrom(ctx)
	if !ok {
		return audit.PushDrop{}, false
	}
	if why := dropWhy(ctx); why == "" || why == audit.ReasonRequeued {
		return audit.PushDrop{}, false
	}
	return d, true
}

// pushDropLine keeps the discarded line of entry op (read before it was deleted), dropped
// by the push with the entry its wrapper decides (d.Self, whose line is the wrapper's).
// Like the store's other lines, it is written once the transaction commits.
func pushDropLine(ctx context.Context, tx *sql.Tx, d audit.PushDrop, op *Op) {
	buf := auditBufOf(tx)
	if buf == nil || op == nil || op.ID == d.Self {
		return
	}
	r := entryRecord(ctx, tx, op, audit.EventResult)
	r.Result, r.Attempts = audit.ResultDiscarded, op.Attempts
	r.Changes, r.Item = opChanges(op.Kind, nil, outbox.PayloadFields(*op), op.Base, false)
	reason := d.Reason
	r.Reason = &reason
	r.By, r.Tool = d.By, d.Tool
	buf.lines = append(buf.lines, pendingLine{ctx, r})
}

// dropQueuedWhere is dropQueued for every entry the condition where selects, in order.
func dropQueuedWhere(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	if err := guardRowsWhere(ctx, tx, where, args...); err != nil {
		return err
	}
	ids, err := scanIDsQuery(ctx, tx, "SELECT id FROM outbox WHERE "+where+" ORDER BY id", args...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := dropQueued(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// entryRecord is the line of event for entry op, the parts of the entry filled.
func entryRecord(ctx context.Context, tx queryRower, op *Op, event string) audit.Record {
	r := audit.Record{Event: event, Op: op.ID, Place: auditPlace(*op), Target: auditTarget(ctx, tx, op)}
	if t, err := time.Parse(time.RFC3339, op.CreatedAt); err == nil {
		r.QueuedAt = t
	}
	// The TUI says who it is but not its tool: the tool of its line is the entry's kind.
	// (With no Who at all, audit.Log writes the tool "unknown".)
	if who, ok := audit.WhoFrom(ctx); ok && who.Tool == "" {
		r.Tool = string(op.Kind)
	}
	return r
}

func auditPlace(op Op) string {
	if op.SentTo() == gid.PlaceGitHub {
		return "github"
	}
	return "asana"
}

// auditTarget is what entry op is about: the subject its task_gid column holds, or the
// comment, attachment, time entry or status update its payload names.
func auditTarget(ctx context.Context, tx queryRower, op *Op) *audit.Target {
	t := &audit.Target{GID: op.TaskGID, Name: op.TaskName}
	spec, _ := outbox.SpecOf(op.Kind)
	table := ""
	switch spec.Subject {
	case outbox.SubjectTask, outbox.SubjectNewTask:
		t.Kind, table = "task", "tasks"
	case outbox.SubjectSection:
		t.Kind, table = "section", "sections"
	case outbox.SubjectTag:
		t.Kind, table = "tag", "tags"
	case outbox.SubjectProject:
		t.Kind, table = "project", "projects"
	case outbox.SubjectNotification:
		t.Kind = "notification"
	case outbox.SubjectEnumOption:
		t.Kind = "enum_option"
	case outbox.SubjectGitHubItem:
		t.Kind = "item"
	}
	if ref := refOf(*op); ref != "" {
		switch op.Kind {
		case OpAddComment, OpUpdateStory, OpDeleteStory:
			t.Kind = "comment"
		case OpUploadAttachment, OpDeleteAttachment:
			t.Kind = "attachment"
		default:
			t.Kind = "time_entry"
		}
		return &audit.Target{Kind: t.Kind, GID: ref}
	}
	fields := outbox.PayloadFields(*op)
	if op.Kind == outbox.KindCreateStatus {
		s, _ := fields["status"].(string)
		return &audit.Target{Kind: "status", GID: s}
	}
	if t.Name == "" && table != "" && t.GID != "" {
		var name sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT name FROM "+table+" WHERE gid = ?", t.GID).Scan(&name); err == nil {
			t.Name = name.String
		}
	}
	if t.Name == "" {
		for _, k := range []string{"name", "title"} {
			if s, ok := fields[k].(string); ok && s != "" {
				t.Name = s
				break
			}
		}
	}
	return t
}

// relationKeys are the payload keys of a relation's gid and name (design-record.md 2.4: an
// item, not changes).
var relationKeys = map[outbox.Kind][2]string{
	outbox.KindAddTag: {"tag", "tag_name"}, outbox.KindRemoveTag: {"tag", "tag_name"},
	outbox.KindAddFollower: {"user", "user_name"}, outbox.KindRemoveFollower: {"user", "user_name"},
	outbox.KindAddProject: {"project", "project_name"}, outbox.KindRemoveProject: {"project", "project_name"},
	outbox.KindAddDependency: {"dependency", "dependency_name"}, outbox.KindRemoveDependency: {"dependency", "dependency_name"},
}

// deleteKinds delete what they name: their line has the values before alone.
var deleteKinds = map[outbox.Kind]bool{
	outbox.KindDeleteTask: true, outbox.KindDeleteStory: true, outbox.KindDeleteAttachment: true,
	outbox.KindDeleteTimeEntry: true, outbox.KindDeleteSection: true, outbox.KindDeleteTag: true,
	outbox.KindRemoveFieldSetting: true,
}

// opChanges is what the write that turned an entry of kind from payload fields prev (when
// hadOld; else a new entry) into fields cur (outbox.PayloadFields; nil: the entry dropped)
// changed, field by field (design-record.md 2.4): a field it set is before (what the cache
// had: the entry's earlier value, else its base) and after; a field it took out of the
// entry (set back) is before and the base it went back to. A fold shows the write's own
// fields alone. A relation is its item instead.
func opChanges(kind outbox.Kind, prevFields, curFields, baseFields map[string]any, hadOld bool) ([]audit.Field, *audit.Item) {
	// a comment on GitHub without its marker (as every place shows it)
	prevFields, curFields = outbox.GitHubCommentShown(kind, prevFields), outbox.GitHubCommentShown(kind, curFields)
	src := curFields
	if len(src) == 0 {
		src = prevFields
	}
	if keys, ok := relationKeys[kind]; ok {
		g, _ := src[keys[0]].(string)
		n, _ := src[keys[1]].(string)
		return nil, &audit.Item{GID: g, Name: n}
	}
	field, text := "", false
	if kind == outbox.KindSetCustomField {
		field, _ = src["field"].(string)
		typ, _ := src["type"].(string)
		text = typ == "text"
	}
	cur, base := flatPayload(kind, field, curFields), flatPayload(kind, field, baseFields)
	var prev map[string]any
	if hadOld {
		prev = flatPayload(kind, field, prevFields)
	}
	long := func(f audit.Field) audit.Field {
		if text && strings.HasPrefix(f.Name, "custom_fields.") {
			return f.AsLong()
		}
		return f
	}
	var out []audit.Field
	if deleteKinds[kind] && !hadOld {
		for _, k := range slices.Sorted(maps.Keys(cur)) {
			v := cur[k]
			if b, ok := base[k]; ok {
				v = b
			}
			out = append(out, long(audit.Removed(k, v)))
		}
		return out, nil
	}
	keys := slices.Sorted(maps.Keys(cur))
	for _, k := range slices.Sorted(maps.Keys(prev)) {
		if _, ok := cur[k]; !ok {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		nv, inNew := cur[k]
		pv, inOld := prev[k]
		if inNew && inOld && sameValue(nv, pv) {
			continue
		}
		bv, inBase := base[k]
		var f audit.Field
		switch {
		case inNew && inOld:
			f = audit.Changed(k, pv, nv)
		case inNew && inBase:
			f = audit.Changed(k, bv, nv)
		case inNew:
			f = audit.Created(k, nv)
		case inBase: // set back to the base
			f = audit.Changed(k, pv, bv)
		default:
			f = audit.Removed(k, pv)
		}
		out = append(out, long(f))
	}
	return out, nil
}

// localPathKeys are the keys of a payload or base that hold a path or a URL of this
// computer's files, whatever the kind (design-record.md 2.4: no local path in a line).
var localPathKeys = map[string]bool{"path": true, "local_path": true, "view_url": true, "source": true}

// flatPayload is a payload (or base) as the line's fields: a task's custom fields one by
// one (custom_fields.<gid>), a set_custom_field's value as its field's, and an upload's
// file by its name and size alone (never the local path, design-record.md 2.4).
func flatPayload(kind outbox.Kind, field string, m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch {
		case k == "custom_fields":
			if cf, ok := v.(map[string]any); ok {
				for g, x := range cf {
					out["custom_fields."+g] = x
				}
				continue
			}
		case kind == outbox.KindSetCustomField:
			if k == "value" && field != "" {
				out["custom_fields."+field] = v
			}
			continue
		case kind == outbox.KindUploadAttachment && k == "path":
			if p, ok := v.(string); ok && p != "" {
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
					out["size"] = fi.Size()
				}
				if _, ok := m["name"]; !ok {
					out["name"] = filepath.Base(p)
				}
			}
			continue
		case localPathKeys[k]:
			continue // a path on this computer (a deleted attachment's file, ...): never written
		}
		out[k] = v
	}
	return out
}
