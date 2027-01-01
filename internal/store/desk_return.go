package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What happens on the desk when a send to Asana ends (Issue #99, design.md 5 章 "上げる
// 流れ" 4・5, "戻す"). The cache's own functions call these in their transactions, so the
// desk follows the outbox without the sync knowing about it (internal/sync never calls the
// desk, archtest):
//
//   - replaceLocalTaskGID (a create sent) → deskTaskSent: the desk task becomes a mark
//     pointing at the Asana task; its comments not sent move to a memo task.
//   - replaceLocalStory (a comment sent) → deskCommentSent: the desk comment goes.
//   - a create or a comment discarded (by the user, a reset, a 404, a refusal) →
//     deskReturnSend / deskReturnComment: the desk row is local again, with what was
//     changed in the cache meanwhile written back. When Asana may have made it after all
//     (it was sent at least once), maybe_in_asana_since is set, to look for it (desk_settle.go).

// The local gids that desk rows hold while they are being sent: the mappings to their
// Asana gids are kept while these refer to them (results.go, resultTables).
var (
	deskSentTaskRefs    = []string{"SELECT DISTINCT " + sentDst("t") + " FROM desk_tasks t WHERE " + deskSendingToAsana("t")}
	deskSentCommentRefs = []string{"SELECT DISTINCT " + sentDst("c") + " FROM desk_comments c WHERE " + deskSendingToAsana("c")}
)

// deskMarkdown converts an Asana description (html_notes) to Markdown for the desk
// (richtext.ToEditableMarkdown; the store does not import richtext). The wiring sets it
// once (SetDeskMarkdown); without it the plain notes are taken.
var deskMarkdown atomic.Pointer[func(html string) string]

// SetDeskMarkdown sets how the store turns Asana rich text into Markdown when a send of a
// local-only task comes back with a description changed in the cache (process-wide).
func SetDeskMarkdown(f func(html string) string) {
	if f == nil {
		deskMarkdown.Store(nil)
		return
	}
	deskMarkdown.Store(&f)
}

// notesMarkdown is a description as Markdown: the rich text converted, else the plain text.
func notesMarkdown(html, plain string) string {
	if strings.TrimSpace(html) == "" {
		return plain
	}
	if f := deskMarkdown.Load(); f != nil {
		return (*f)(html)
	}
	return plain
}

// systemWrite is a write to the desk that asagao does by itself (desk.BySystem), in tx, at
// now (the time now when zero: the cache's functions that call it do not all take one).
// Its rows have no lane (Issue #315, design 4.2): it never reads ctx's (desk.LaneFrom),
// an approval's row sets the approval's (logApprovalTx).
func systemWrite(ctx context.Context, tx *sql.Tx, now time.Time) *deskWrite {
	if now.IsZero() {
		now = time.Now()
	}
	return &deskWrite{ctx: ctx, tx: tx, at: deskTime(now), by: desk.BySystem}
}

// insertTask inserts a desk task as t says (its gid, or a new one), last among its
// siblings, created now by w, and returns its gid.
func (w *deskWrite) insertTask(t readmodel.DeskTaskRow) (string, error) {
	g := t.GID
	if g == "" {
		g = newDeskGID()
	}
	completedAt := ""
	if t.Completed {
		completedAt = w.at
	}
	// the assignee of who makes it (Issue #296, design.md 2.2): copying a task takes who
	// copied it, a memo asagao makes has none
	assignee := t.Assignee
	if assignee == "" {
		assignee = desk.DefaultAssignee(w.by)
	}
	assigneeBy, assigneeAt := "", ""
	if assignee != "" {
		assigneeBy, assigneeAt = w.by, w.at
	}
	_, err := w.exec(`INSERT INTO desk_tasks(gid, project_gid, section_gid, parent_gid, name, notes_md,
		completed, completed_at, due_on, start_on, position, created_at, created_by, changed_at, changed_by, memo_for,
		resource_subtype, assignee, assignee_by, assignee_at)
		VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10,
			(SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?2 AND section_gid = ?3 AND parent_gid = ?4),
			?11, ?12, ?11, ?12, ?13, ?14, ?15, ?16, ?17)`,
		g, t.ProjectGID, t.SectionGID, t.ParentGID, t.Name, t.NotesMD, t.Completed, completedAt, t.DueOn, t.StartOn,
		w.at, w.by, t.MemoFor, desk.SubtypeOf(t.ResourceSubtype), assignee, assigneeBy, assigneeAt)
	return g, err
}

// projectOpen reports whether local project g exists and is on the desk (not sent to
// Asana, nor being sent).
func (w *deskWrite) projectOpen(g string) (bool, error) {
	if g == "" {
		return false, nil
	}
	p, err := deskProjectRow(w.ctx, w.tx, g)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return p.SentTo == "" && p.SendingSince == "", nil
}

// placeFor returns where a desk task of project goes when it has to be put somewhere new:
// project (the default project, 作業メモ, when it is gone or sent) and its first section.
func (w *deskWrite) placeFor(project string) (string, string, error) {
	open, err := w.projectOpen(project)
	if err != nil {
		return "", "", err
	}
	if !open {
		if project, err = w.defaultProject(); err != nil {
			return "", "", err
		}
	}
	section, err := w.firstSection(project)
	return project, section, err
}

// memoFor returns the memo task of mark (a desk task sent to Asana): the local task that
// keeps what stayed on the desk of it, made now when there is none (「<名前>」のメモ, in the
// mark's project, or 作業メモ when that went to Asana too; design.md 5 章 "上げなかったコメント").
func (w *deskWrite) memoFor(mark readmodel.DeskTaskRow) (string, error) {
	var g string
	err := w.tx.QueryRowContext(w.ctx, "SELECT t.gid FROM desk_tasks t WHERE t.memo_for = ? AND "+deskNotSent("t")+
		" ORDER BY t.rowid LIMIT 1", mark.GID).Scan(&g)
	if err == nil {
		return g, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	project, section, err := w.placeFor(mark.ProjectGID)
	if err != nil {
		return "", err
	}
	name := desk.MemoName(i18n.Default(), mark.Name)
	if g, err = w.insertTask(readmodel.DeskTaskRow{ProjectGID: project, SectionGID: section, Name: name,
		NotesMD: desk.MemoNotes(i18n.Default(), mark.SentTo), MemoFor: mark.GID}); err != nil {
		return "", err
	}
	return g, w.log(desk.ActionCreateTask, g, project, name)
}

// detach makes desk task t, whose parent went to Asana, a task of its project's first
// section (first in it), with its subtasks: design.md 5 章 "サブタスクだけが戻ったとき".
func (w *deskWrite) detach(t readmodel.DeskTaskRow, parentName string, action desk.Action) error {
	project, section, err := w.placeFor(t.ProjectGID)
	if err != nil {
		return err
	}
	if _, err := w.exec(`UPDATE desk_tasks SET parent_gid = '', project_gid = ?1, section_gid = ?2,
		position = (SELECT COALESCE(min(position), 1) - 1 FROM desk_tasks WHERE project_gid = ?1 AND section_gid = ?2 AND parent_gid = '')
		WHERE gid = ?3`, project, section, t.GID); err != nil {
		return err
	}
	if err := w.moveDescendants(t.GID, project); err != nil {
		return err
	}
	return w.log(action, t.GID, project, tReturnedUnderAsana.F(i18n.Default(), t.Name, parentName))
}

// detachChildren detaches the subtasks of desk task parent that are still on the desk
// (not sent with it, or come back).
func (w *deskWrite) detachChildren(parent readmodel.DeskTaskRow, action desk.Action) error {
	kids, err := deskRows(w.ctx, w.tx, scanDeskTask, "SELECT "+deskTaskColumns+
		" FROM desk_tasks WHERE parent_gid = ? AND "+deskNotSent("desk_tasks")+" ORDER BY position, rowid", parent.GID)
	if err != nil {
		return err
	}
	for _, k := range kids {
		if err := w.detach(k, parent.Name, action); err != nil {
			return err
		}
	}
	return nil
}

// --- sent ---

// deskTaskSent is called by replaceLocalTaskGID, in its transaction: the desk tasks being
// sent as local are now Asana's real. Each becomes a mark (sent_to real, no description);
// its comments not sent move to its memo task; its subtasks still on the desk are
// detached (design.md 5 章 "上げる流れ" 4・5).
func deskTaskSent(ctx context.Context, tx *sql.Tx, local, real string) error {
	rows, err := deskTasksSentAs(ctx, tx, local)
	if err != nil || len(rows) == 0 {
		return err
	}
	w := systemWrite(ctx, tx, time.Time{})
	for _, t := range rows {
		// the local values not sent with it stay in its memo (Issue #151 段 4)
		var sent readmodel.DeskSentValues
		_ = termsafe.Unmarshal([]byte(t.SentValues), &sent)
		kept, err := keptFieldsNow(ctx, tx, t, sent)
		if err != nil {
			return err
		}
		if err := w.markSentKeeping(t, real, kept, desk.ActionSent); err != nil {
			return err
		}
	}
	return nil
}

// markSent makes desk task t a mark of Asana task real: what stays on the desk of it
// (comments not sent; and with keepNotes, its description) moves to its memo task.
func (w *deskWrite) markSent(t readmodel.DeskTaskRow, real string) error {
	return w.markSentKeeping(t, real, "", desk.ActionSent)
}

// markSentKeeping is markSent that also keeps kept (what the desk has of t that the Asana
// task does not: desk.KeptNotes) in its memo task's description, and logs it as action.
func (w *deskWrite) markSentKeeping(t readmodel.DeskTaskRow, real string, kept string, action desk.Action) error {
	return w.markSentIn(t, gid.PlaceAsana, real, kept, action)
}

// markSentIn is markSentKeeping of a task sent to place dst (Asana, or GitHub: real is the
// item, or the issue, it was made as).
func (w *deskWrite) markSentIn(t readmodel.DeskTaskRow, dst gid.Place, real string, kept string, action desk.Action) error {
	t.SentTo = real
	var n int
	if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_comments WHERE task_gid = ? AND "+deskNotSent("desk_comments"),
		t.GID).Scan(&n); err != nil {
		return err
	}
	keepNotes := strings.TrimSpace(kept) != ""
	if n > 0 || keepNotes {
		memo, err := w.memoFor(t)
		if err != nil {
			return err
		}
		if _, err := w.exec("UPDATE desk_comments SET task_gid = ? WHERE task_gid = ? AND "+deskNotSent("desk_comments"), memo, t.GID); err != nil {
			return err
		}
		if keepNotes {
			if _, err := w.exec(`UPDATE desk_tasks SET notes_md = CASE WHEN notes_md = '' THEN ?1 ELSE notes_md || char(10) || char(10) || ?1 END,
				changed_at = ?2, changed_by = ?3 WHERE gid = ?4`, kept, w.at, w.by, memo); err != nil {
				return err
			}
		}
	}
	if err := w.detachChildren(t, desk.ActionReturn); err != nil {
		return err
	}
	if _, err := w.exec("UPDATE desk_tasks SET notes_md = '' WHERE gid = ?", t.GID); err != nil {
		return err
	}
	if err := repointSendTx(w.ctx, w.tx, deskRef(t.GID), dst, real, w.at); err != nil {
		return err
	}
	// Its pull requests go with it to Asana; sent to GitHub, they stay on the desk, not
	// shown (Issue #263, design 5 章).
	if dst == gid.PlaceAsana {
		if err := moveDeskLinksTx(w.ctx, w.tx, t.GID, real); err != nil {
			return err
		}
	}
	// (with where it went, and its projects there too: Issue #292, design 4 章・5.1)
	return w.logRow(activityRow{action: action, target: t.GID, project: t.ProjectGID, name: t.Name, sentTo: real})
}

// deskCommentSent is called by replaceLocalStory, in its transaction: the desk comment
// sent as local is in Asana now (as story real), and leaves the desk. A thread comment
// (Issue #151 段 4) stays in its thread, sent (done): a record of what was sent.
func deskCommentSent(ctx context.Context, tx *sql.Tx, local, real string) error {
	cs, err := deskRows(ctx, tx, scanDeskComment, "SELECT "+deskCommentColumns+" FROM desk_comments WHERE "+deskSentAs("desk_comments"), local)
	if err != nil || len(cs) == 0 {
		return err
	}
	w := systemWrite(ctx, tx, time.Time{})
	for _, c := range cs {
		if desk.IsAnchor(c.TaskGID) && real != "" {
			if err := repointSendTx(ctx, tx, deskRef(c.GID), gid.PlaceAsana, real, w.at); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM desk_comments WHERE gid = ?", c.GID); err != nil {
			return err
		}
		if err := dropSendTx(ctx, tx, deskRef(c.GID)); err != nil {
			return err
		}
	}
	return w.bumpRev()
}

// deskTasksSentAs are the desk tasks sent or being sent to Asana as g.
func deskTasksSentAs(ctx context.Context, q dbQuerier, g string) ([]readmodel.DeskTaskRow, error) {
	return deskRows(ctx, q, scanDeskTask, "SELECT "+deskTaskColumns+" FROM desk_tasks WHERE "+deskSentAs("desk_tasks"), g)
}

// --- returned ---

// deskReturnOp returns to the desk what outbox entry op was sending of it (a create_task
// or an add_comment), when op is discarded: see deskReturnSend and deskReturnComment.
func deskReturnOp(ctx context.Context, tx *sql.Tx, op *Op, action desk.Action, definite bool, now time.Time) error {
	switch op.Kind {
	case OpCreateTask:
		return deskReturnSend(ctx, tx, op.TaskGID, action, definite, now)
	case OpAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](*op)
		return deskReturnComment(ctx, tx, p.StoryGID, action, sentSince(op, definite, now), now)
	}
	return nil
}

// sentSince is since when what entry op sends may be in Asana, "" when it surely is not:
// it was sent (with definite, Asana's answer to the last request said no, so only an
// earlier one may have made it).
func sentSince(op *Op, definite bool, now time.Time) string {
	maybe := op.Verify || op.Attempts > 1
	if !definite {
		maybe = maybe || op.SentAt != "" || op.Attempts > 0
	}
	if !maybe {
		return ""
	}
	if op.SentAt != "" {
		return op.SentAt
	}
	if now.IsZero() {
		now = time.Now()
	}
	return deskTime(now)
}

// deskSendOf reports whether outbox entry op sends something of the desk (a desk task's
// create, a desk comment).
func deskSendOf(ctx context.Context, tx *sql.Tx, op *Op) (bool, error) {
	var q, g string
	switch op.Kind {
	case OpCreateTask:
		q, g = "SELECT count(*) FROM desk_tasks WHERE "+deskSentAs("desk_tasks"), op.TaskGID
	case OpAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](*op)
		q, g = "SELECT count(*) FROM desk_comments WHERE "+deskSentAs("desk_comments"), p.StoryGID
	default:
		return false, nil
	}
	if !gid.IsLocal(g) {
		return false, nil
	}
	var n int
	err := tx.QueryRowContext(ctx, q, g).Scan(&n)
	return n > 0, err
}

// cachedValues are a cache task's values that a send of a desk task may have changed.
type cachedValues struct {
	name, html, notes, dueOn, startOn string
	subtype                           string // resource_subtype
	completed                         bool
	fields                            map[string][2]string // field gid: value (JSON), display
}

// cachedFields reads the custom field values of task g in the cache.
func cachedFields(ctx context.Context, tx *sql.Tx, g string) (map[string][2]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT field_gid, value, display FROM task_custom_fields WHERE task_gid = ?", g)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][2]string{}
	for rows.Next() {
		var f, v, d string
		if err := rows.Scan(&f, &v, &d); err != nil {
			return nil, err
		}
		out[f] = [2]string{v, d}
	}
	return out, rows.Err()
}

// returnFields writes back on desk task g the custom field values changed in the cache
// (on the task it was being sent as) since they were sent (sent: their Asana form).
func (w *deskWrite) returnFields(g string, cached map[string][2]string, sent map[string]any) error {
	for f, c := range cached {
		d, err := getFieldDef(w.ctx, w.tx, f)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		v, err := decodeCFValue(c[0])
		if err != nil {
			return err
		}
		was, ok := sent[f]
		if v == nil && !ok {
			continue
		}
		if ok && sameJSON(CustomFieldAPIValue(d.Type, v), was) {
			continue // as it was sent
		}
		if v == nil { // cleared there
			if _, err := w.exec("DELETE FROM desk_field_values WHERE task_gid = ? AND field_gid = ?", g, f); err != nil {
				return err
			}
			continue
		}
		if _, err := w.exec(`INSERT INTO desk_field_values(task_gid, field_gid, field_type, value, display, changed_at, changed_by)
			VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7)
			ON CONFLICT(task_gid, field_gid) DO UPDATE SET field_type = ?3, value = ?4, display = ?5, changed_at = ?6, changed_by = ?7`,
			g, f, d.Type, c[0], c[1], w.at, w.by); err != nil {
			return err
		}
	}
	return nil
}

// deskReturnSend returns to the desk the desk tasks being sent as local, whose create is
// being discarded (before the cache's task and the entry are removed, in the same
// transaction): they are local again (returned_at; send_target is kept), with the values
// changed in the cache since they were sent written back (only those). When the create
// may have reached Asana (it was sent; with definite, Asana's answer to this request said
// no, so only an earlier request may have), maybe_in_asana_since is set to its first send.
func deskReturnSend(ctx context.Context, tx *sql.Tx, local string, action desk.Action, definite bool, now time.Time) error {
	if !gid.IsLocal(local) {
		return nil
	}
	rows, err := deskTasksSentAs(ctx, tx, local)
	if err != nil || len(rows) == 0 {
		return err
	}
	// The links queued with its send on the tasks that wait on it (Issue #296,
	// design-send.md 6.2) go with it: it will not be made. Those queued on it go with
	// its own entries; the links stay on the desk (desk_task_deps).
	deps, err := opsWhere(ctx, tx, dependencyIs(local), "kind = ?", OpAddDependency)
	if err != nil {
		return err
	}
	for i := range deps {
		if err := discardOpTx(ctx, tx, &deps[i]); err != nil {
			return err
		}
	}
	w := systemWrite(ctx, tx, now)
	maybeSince := ""
	var sentAt string
	var verify bool
	var attempts int
	err = tx.QueryRowContext(ctx, "SELECT sent_at, verify, attempts FROM outbox WHERE task_gid = ? AND kind = ? ORDER BY id LIMIT 1",
		local, OpCreateTask).Scan(&sentAt, &verify, &attempts)
	switch {
	case err == nil:
		maybe := verify || attempts > 1
		if !definite {
			maybe = maybe || sentAt != "" || attempts > 0
		}
		if maybe {
			maybeSince = sentAt
			if maybeSince == "" {
				maybeSince = w.at
			}
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	var cache *cachedValues
	var c cachedValues
	err = tx.QueryRowContext(ctx, `SELECT name, COALESCE(html_notes, ''), COALESCE(notes, ''), completed,
		COALESCE(due_on, ''), COALESCE(start_on, ''), COALESCE(resource_subtype, '') FROM tasks WHERE gid = ?`, local).
		Scan(&c.name, &c.html, &c.notes, &c.completed, &c.dueOn, &c.startOn, &c.subtype)
	if err == nil {
		cache = &c
		if c.fields, err = cachedFields(ctx, tx, local); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, t := range rows {
		if err := w.returnTask(t, cache, maybeSince, action); err != nil {
			return err
		}
	}
	return nil
}

// returnTask makes desk task t local again (see deskReturnSend).
func (w *deskWrite) returnTask(t readmodel.DeskTaskRow, cache *cachedValues, maybeSince string, action desk.Action) error {
	var sets []string
	var args []any
	set := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}
	// Where it was sent, under an Asana parent created meanwhile: by its Asana gid, as the
	// mapping may be pruned or reset before the check for it (DeskMaybeSends).
	newTarget := ""
	var target readmodel.DeskSendTarget
	if termsafe.Unmarshal([]byte(t.SendTarget), &target) == nil && gid.IsLocal(target.Parent) {
		real, err := resolveLocal(w.ctx, w.tx, target.Parent)
		if err != nil {
			return err
		}
		if real != target.Parent {
			target.Parent = real
			tj, err := json.Marshal(target)
			if err != nil {
				return err
			}
			newTarget = string(tj)
		}
	}
	if err := returnSendTx(w.ctx, w.tx, deskRef(t.GID), maybeSince, newTarget, w.at); err != nil {
		return err
	}
	if cache != nil && t.SentValues != "" {
		var sv readmodel.DeskSentValues
		if err := termsafe.Unmarshal([]byte(t.SentValues), &sv); err == nil {
			changed := false
			if cache.name != sv.Name && strings.TrimSpace(cache.name) != "" {
				set("name", cache.name)
				t.Name, changed = cache.name, true
			}
			if cache.html != sv.HTMLNotes || cache.notes != sv.Notes {
				set("notes_md", notesMarkdown(cache.html, cache.notes))
				changed = true
			}
			if cache.completed != sv.Completed {
				set("completed", cache.completed)
				if cache.completed {
					set("completed_at", w.at)
				} else {
					set("completed_at", "")
				}
				changed = true
			}
			if cache.dueOn != sv.DueOn {
				set("due_on", cache.dueOn)
				changed = true
			}
			startOn, subtype := t.StartOn, desk.SubtypeOf(t.ResourceSubtype)
			if cache.startOn != sv.StartOn {
				startOn = cache.startOn
				changed = true
			}
			// The kind changed in the cache while it was being sent (Issue #293, design.md
			// 5.3): written back when the desk can have it; an approval or a custom type is
			// not, and the kind it was sent as stays. A send recorded before the desk had
			// kinds has none: an ordinary task.
			if (cache.subtype == desk.SubtypeDefault || cache.subtype == desk.SubtypeMilestone) &&
				cache.subtype != desk.SubtypeOf(sv.ResourceSubtype) {
				subtype = cache.subtype
				set("resource_subtype", subtype)
				changed = true
			}
			if subtype == desk.SubtypeMilestone && startOn != "" { // a milestone has no start date
				startOn = ""
				changed = true
			}
			if startOn != t.StartOn {
				set("start_on", startOn)
			}
			if err := w.returnFields(t.GID, cache.fields, sv.Fields); err != nil {
				return err
			}
			if changed {
				set("changed_at", w.at)
				set("changed_by", w.by)
			}
		}
	}
	if len(sets) > 0 {
		if _, err := w.exec("UPDATE desk_tasks SET "+strings.Join(sets, ", ")+" WHERE gid = ?", append(args, t.GID)...); err != nil {
			return err
		}
	}
	// Its comments being sent with it go back with it (their entries go with the create).
	cs, err := deskRows(w.ctx, w.tx, scanDeskComment, "SELECT "+deskCommentColumns+" FROM desk_comments WHERE task_gid = ? AND "+
		sendIn("desk_comments", sendSending), t.GID)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if gid.IsLocal(c.SentTo) {
			if err := returnSendTx(w.ctx, w.tx, deskRef(c.GID), "", "", w.at); err != nil {
				return err
			}
		}
	}
	if t.ParentGID != "" {
		p, err := deskTaskRow(w.ctx, w.tx, t.ParentGID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil && p.SentTo != "" && !gid.IsLocal(p.SentTo) { // its parent is in Asana
			return w.detach(t, p.Name, action) // logged there
		}
	}
	return w.log(action, t.GID, t.ProjectGID, t.Name)
}

// deskReturnComment returns to the desk the desk comment being sent as local, whose
// add_comment is being discarded. When its task is in Asana by now, the comment goes to
// the task's memo task. maybeSince is set when the add_comment may have reached Asana (it
// was sent): the comment keeps it, and is not sent again (Asana does not say which task's
// stories a lost comment went to cheaply enough to look, and adding it twice is worse
// than keeping it on the desk).
func deskReturnComment(ctx context.Context, tx *sql.Tx, local string, action desk.Action, maybeSince string, now time.Time) error {
	if !gid.IsLocal(local) {
		return nil
	}
	cs, err := deskRows(ctx, tx, scanDeskComment, "SELECT "+deskCommentColumns+" FROM desk_comments WHERE "+deskSentAs("desk_comments"), local)
	if err != nil || len(cs) == 0 {
		return err
	}
	w := systemWrite(ctx, tx, now)
	for _, c := range cs {
		task := c.TaskGID
		t, err := deskTaskRow(ctx, tx, c.TaskGID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil && t.SentTo != "" && !gid.IsLocal(t.SentTo) {
			if task, err = w.memoFor(t); err != nil {
				return err
			}
		}
		if _, err := w.exec("UPDATE desk_comments SET task_gid = ? WHERE gid = ?", task, c.GID); err != nil {
			return err
		}
		if err := returnSendTx(w.ctx, w.tx, deskRef(c.GID), maybeSince, "", w.at); err != nil {
			return err
		}
		if desk.IsAnchor(c.TaskGID) { // a thread comment (段 4): its Asana task
			t.GID, t.ProjectGID = c.TaskGID, ""
			var err error
			if t.Name, err = anchorName(ctx, tx, c.TaskGID); err != nil {
				return err
			}
		}
		if err := w.log(action, t.GID, t.ProjectGID, t.Name); err != nil {
			return err
		}
	}
	return nil
}

// DiscardRejectedSend handles a 4xx (other than 404) from Asana for entry id, when the
// entry sends something of the desk (a desk task's create or a desk comment): Asana did
// not make it, so the entry is recorded as dropped (readmodel.DiscardReasonRejected) and
// discarded, and what it sent goes back to the desk. handled is false (and nothing is
// changed) for any other entry: it is marked failed as before. A create with local values
// of custom fields says which of them cause (Asana's answer) names, as far as it does
// (Issue #151 段 4, design 4 章「上げるとき」). It returns the entry's record, then those
// of the moves under the task that is not made, which go back, and of the deletes these
// take back (withdrawDelete).
func (s *Store) DiscardRejectedSend(ctx context.Context, id int64, cause string, now time.Time) (out []Discard, handled bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		out = nil
		var d Discard
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if handled, err = deskSendOf(ctx, tx, op); err != nil || !handled {
			return err
		}
		if d, err = s.recordDiscard(ctx, tx, op, readmodel.DiscardReasonRejected, now); err != nil {
			return err
		}
		if why := rejectedFields(ctx, tx, op, cause); why != "" {
			d.Summary = strings.TrimSpace(d.Summary + " " + why)
			if _, err := tx.ExecContext(ctx, "UPDATE discarded_changes SET summary = ? WHERE id = ?", d.Summary, d.ID); err != nil {
				return err
			}
		}
		out = append(out, d)
		if op.Kind == OpCreateTask { // (a comment's task stays)
			if err := undoSetParentsInto(ctx, tx, op.TaskGID, func(move *Op) error {
				p, _ := outbox.BestEffortPayload[outbox.SetParent](*move)
				to, err := taskLabel(ctx, tx, p.Parent)
				if err != nil {
					return err
				}
				m, err := s.recordDiscard(ctx, tx, move, readmodel.DiscardReasonParentNotMade(i18n.Default(), to), now)
				out = append(out, m)
				return err
			}); err != nil {
				return err
			}
		}
		if err := deskReturnOp(ctx, tx, op, desk.ActionReturnRejected, true, now); err != nil {
			return err
		}
		if err := discardOpTx(ctx, tx, op); err != nil {
			return err
		}
		withdrawn, err := withdrawnDeletesTx(ctx, tx, d.ID)
		out = append(out, withdrawn...)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return out, handled, nil
}
