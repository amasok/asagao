package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A person adds entries to an approval (Issue #294, design-fields.md 6 章: a change Asana
// makes with another request, for a task the approval changes or creates), and puts back
// the entries of one taking out (with their groups and the entries that name a task they
// create, as they went: design-edit.md 3.2). Both as EditApprovalEntry: in one
// transaction, from a human entry point, while the approval holds what was shown.

var (
	tRestoreKind  = i18n.New("[%d] (%s) は戻せません", "[%d] (%s) cannot be put back")
	tRestoreMaker = i18n.New("[%d] は、外した [%d] が作るものを指しています。先に [%d] を戻してください",
		"[%d] names what [%d], taken out, makes; put [%d] back first")
	tRestoreSeqUsed = i18n.New("[%d] の番号はほかの変更が使っているので戻せません", "[%d] cannot be put back: another change has its number")
	tRowNeeds       = i18n.New("%s には %s が要ります", "%s needs %s")
)

// rowNeeds are the fields an entry of each kind a person adds must have.
var rowNeeds = map[Kind][]string{
	OpAddTag: {"tag"}, OpRemoveTag: {"tag"}, OpAddFollower: {"user"}, OpRemoveFollower: {"user"},
	OpAddProject: {"project"}, OpRemoveProject: {"project"}, OpAddDependency: {"dependency"},
	OpRemoveDependency: {"dependency"}, OpSetCustomField: {"field", "value"}, OpSetParent: {"parent"},
	OpMoveTask: {"project", "section"},
}

// laterStackedTx is an approval.StackedError when an unsent entry of another approval or
// the user's, queued after entry id from (the approval's first), changes on task g one of
// keys.
func laterStackedTx(ctx context.Context, tx *sql.Tx, approvalID, g string, from int64, keys []string) error {
	later, err := opsWhere(ctx, tx, nil, "task_gid = ? AND id > ? AND "+stateSQL("state", outbox.Undelivered)+" AND approval_id <> ?", g, from, approvalID)
	if err != nil {
		return err
	}
	slices.SortStableFunc(later, func(a, b Op) int { return int(a.ID - b.ID) })
	for _, l := range later {
		if l.Kind == OpCreateTask {
			continue
		}
		for _, k := range entryKeys(l) {
			if slices.Contains(keys, approval.FieldKey(k)) {
				return &approval.StackedError{ID: l.ApprovalID, Field: approval.FieldKey(k)}
			}
		}
	}
	return nil
}

// firstID is the smallest outbox ID of a's entries (0: none).
func (a editedApproval) firstID() int64 {
	var id int64
	for _, op := range a.ops {
		if id == 0 || op.ID < id {
			id = op.ID
		}
	}
	return id
}

// AddApprovalRows adds entries r.Rows to approval r.ID, as a person of a human entry point
// (editorOf), in one transaction (nothing is added when one is refused): only when it may
// be changed and holds what was shown (changed, else), each of a kind a person adds
// (approval.RowKinds) for a task the approval changes or creates (approval.
// NotOfApprovalError), up to approval.MaxEntries in all. Each is checked as a change of
// its value is (checkEntryTx), refused when an unsent entry queued after the approval's
// changes the same (approval.StackedError), gets its base from the cache, the next number
// (sent last) and is shown in the cache; who added it is kept (Edits.AddedRows, the step's
// Added).
func (s *Store) AddApprovalRows(ctx context.Context, r readmodel.AddRowsRequest) (changed bool, err error) {
	by, err := editorOf(ctx)
	if err != nil {
		return false, err
	}
	r.Before = cleanBefore(r.Before)
	ctx = approval.Managing(ctx)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		changed, err = addRowsTx(ctx, tx, by, r, true)
		return err
	})
	return changed, err
}

// addRowsTx is AddApprovalRows' adding in tx (ctx the approvals' own): with shown, only
// when the approval holds what was shown (changed else).
func addRowsTx(ctx context.Context, tx *sql.Tx, by approval.ApprovedBy, r readmodel.AddRowsRequest, shown bool) (changed bool, err error) {
	a, err := editableApprovalTx(ctx, tx, r.ID)
	if err != nil {
		return false, err
	}
	if shown {
		if same, err := a.sameShown(r.Fingerprint, r.Before); err != nil || !same {
			return err == nil, err
		}
	}
	if len(r.Rows) == 0 {
		return false, nil
	}
	return false, addRowsBodyTx(ctx, tx, by, r, a)
}

// addRowsBodyTx adds r.Rows to a (read in tx).
func addRowsBodyTx(ctx context.Context, tx *sql.Tx, by approval.ApprovedBy, r readmodel.AddRowsRequest, a editedApproval) error {
	{
		if len(a.ops)+len(r.Rows) > approval.MaxEntries {
			return approval.ErrTooMany
		}
		from := a.firstID()
		// the next number: after every one the approval has had (those taken out, to be
		// put back, and those added and taken out among them), so none is used twice
		seq := 0
		for _, op := range a.ops {
			seq = max(seq, op.ApprovalSeq)
		}
		for _, x := range a.edits.Excluded {
			seq = max(seq, x.Seq)
		}
		for _, h := range a.edits.History {
			for _, s := range append(slices.Clone(h.Seqs), h.Added...) {
				seq = max(seq, s)
			}
		}
		var added, tasks []string
		var seqs []int
		for _, row := range r.Rows {
			kind := outbox.Kind(row.Kind)
			if !slices.Contains(approval.RowKinds, kind) {
				return &approval.RowKindError{Kind: row.Kind}
			}
			cached, err := taskCacheStr(ctx, tx, row.Target, "gid")
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(a.ops, func(op Op) bool {
				return op.TaskGID == row.Target && op.Place != outbox.PlaceGitHub && op.Kind != OpDeleteTask
			}) || cached == "" {
				return &approval.NotOfApprovalError{Target: row.Target}
			}
			for _, k := range rowNeeds[kind] {
				if _, ok := row.Fields[k]; !ok {
					return i18n.Errorf(tRowNeeds, kind, k)
				}
			}
			seq++
			op, err := outbox.NewEntry(kind, row.Target, row.Fields)
			if err != nil {
				return err
			}
			op.Base, op.State, op.ApprovalID, op.ApprovalSeq, op.CreatedAt = map[string]any{},
				outbox.StateAwaitingApproval, r.ID, seq, formatTime(r.At)
			if err := rowBaseTx(ctx, tx, &op); err != nil {
				return err
			}
			touched := slices.Sorted(maps.Keys(row.Fields))
			empty := Op{Kind: kind, TaskGID: row.Target, ApprovalSeq: seq, Base: op.Base}
			if err := checkEntryTx(ctx, tx, a, empty, &op, touched); err != nil {
				return err
			}
			if err := laterStackedTx(ctx, tx, r.ID, op.TaskGID, from, entryKeys(op)); err != nil {
				return err
			}
			kept, err := readKeptTx(ctx, tx, op, nil)
			if err != nil {
				return err
			}
			a.keep(seq, kept)
			if err := applyEntryTx(ctx, tx, op); err != nil {
				return err
			}
			if err := saveOp(ctx, tx, &op); err != nil {
				return err
			}
			a.ops = append(a.ops, op)
			seqs = append(seqs, seq)
			added = append(added, strconv.Itoa(seq))
			if !slices.Contains(tasks, op.TaskGID) {
				tasks = append(tasks, op.TaskGID)
			}
		}
		for _, g := range tasks {
			if err := reapplyTaskTx(ctx, tx, g); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE approvals SET op_count = op_count + ? WHERE id = ?", len(seqs), r.ID); err != nil {
			return err
		}
		a.edits.AddedRows = append(a.edits.AddedRows, seqs...)
		return finishEditTx(ctx, tx, r.ID, by, r.At, &a.edits, approval.EditStep{Seqs: seqs, Added: seqs})
	}
}

// rowBaseTx gives entry op, added by a person, its base as its kind's write would (the
// cache's value now), and the payload keys the write fills itself (a field's name and
// type, a tag's workspace).
func rowBaseTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	switch op.Kind {
	case OpSetCustomField:
		field := outbox.FieldStr(*op, "field")
		d, err := getFieldDef(ctx, tx, field)
		if err != nil {
			return err
		}
		v, display, err := currentCustomField(ctx, tx, op.TaskGID, field)
		if err != nil {
			return err
		}
		op.Base = map[string]any{"value": v, "display": display}
		return outbox.MergeFields(op, map[string]any{"field_name": d.Name, "type": d.Type})
	case OpSetParent:
		base, err := parentBaseTx(ctx, tx, op.TaskGID)
		if err != nil {
			return err
		}
		op.Base = base
		if _, ok := outbox.Field(*op, "parent_name"); !ok {
			return outbox.MergeFields(op, map[string]any{"parent_name": ""})
		}
	case OpMoveTask:
		base, err := moveBaseTx(ctx, tx, op.TaskGID, outbox.FieldStr(*op, "project"))
		if err != nil {
			return err
		}
		op.Base = base
	case OpAddTag:
		ws, err := taskWorkspace(ctx, tx, op.TaskGID)
		if err != nil {
			return err
		}
		return outbox.MergeFields(op, map[string]any{"workspace": ws})
	}
	return nil
}

// restorable are the kinds of entry a person puts back once taken out (those a task's
// cache shows again as they were queued, and the sections and options those name, Issue #422).
var restorable = append([]Kind{OpCreateTask, OpUpdateTask, OpAddComment, OpAddTag, OpRemoveTag, OpAddFollower, OpRemoveFollower,
	OpAddProject, OpRemoveProject, OpAddDependency, OpRemoveDependency, OpSetCustomField, OpSetParent, OpMoveTask}, restoredFirst...)

// restoredFirst are those shown before the others put back with them: what they make is
// named by others, queued earlier too (a move changed to a section made after it).
var restoredFirst = []Kind{OpCreateSection, OpInsertSection, OpCreateEnumOption}

// RestoreApprovalEntries puts back the entries of approval r.ID taken out at step r.Step
// (all of them: their groups and the entries naming what one of them makes went with
// them), as a person of a human entry point (editorOf), in one transaction: only when it
// may be changed and holds what was shown (changed, else), each of a kind the cache shows
// again (restorable), and none changes what an unsent entry queued after it changes
// (approval.StackedError). Each comes back as it was (its number, its ID when free, its
// base and what a person had changed of it), its task, comment or change shown again.
func (s *Store) RestoreApprovalEntries(ctx context.Context, r readmodel.RestoreRequest) (changed bool, err error) {
	by, err := editorOf(ctx)
	if err != nil {
		return false, err
	}
	if by != approval.ByTUI { // (asagao web edits, takes out and adds only: design-web-edit.md 2 章)
		return false, approval.ErrNotEditor
	}
	r.Before = cleanBefore(r.Before)
	ctx = approval.Managing(ctx)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		a, err := editableApprovalTx(ctx, tx, r.ID)
		if err != nil {
			return err
		}
		if same, err := a.sameShown(r.Fingerprint, r.Before); err != nil || !same {
			changed = err == nil
			return err
		}
		var back, keep []approval.ExcludedEntry
		for _, x := range a.edits.Excluded {
			if x.Step == r.Step && r.Step > 0 {
				back = append(back, x)
			} else {
				keep = append(keep, x)
			}
		}
		if len(back) == 0 {
			return &approval.NoEntryError{}
		}
		if len(a.ops)+len(back) > approval.MaxEntries {
			return approval.ErrTooMany
		}
		later := func(x approval.ExcludedEntry) int {
			if slices.Contains(restoredFirst, Kind(x.Kind)) {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(back, func(x, y approval.ExcludedEntry) int {
			return cmp.Or(later(x)-later(y), x.Seq-y.Seq)
		})
		var seqs []int
		var tasks, projects []string // projects: of the sections put back
		for _, x := range back {
			op := Op{ID: x.OutboxID, Kind: Kind(x.Kind), TaskGID: x.Target, Payload: x.Payload, Base: x.Base, Place: x.Place,
				State: outbox.StateAwaitingApproval, ApprovalID: r.ID, ApprovalSeq: x.Seq, CreatedAt: x.CreatedAt}
			if !slices.Contains(restorable, op.Kind) {
				return i18n.Errorf(tRestoreKind, x.Seq, x.Kind)
			}
			if slices.ContainsFunc(a.ops, func(o Op) bool { return o.ApprovalSeq == x.Seq }) { // (a number used again: never put two)
				return i18n.Errorf(tRestoreSeqUsed, x.Seq)
			}
			if m, ok, err := makerLeftOut(op, keep); err != nil {
				return err
			} else if ok {
				return i18n.Errorf(tRestoreMaker, x.Seq, m, m)
			}
			if err := laterStackedTx(ctx, tx, r.ID, op.TaskGID, op.ID, editKeys(op)); err != nil {
				return err
			}
			kept, err := readKeptTx(ctx, tx, op, x.Kept)
			if err != nil {
				return err
			}
			if err := restoreEntryTx(ctx, tx, &op); err != nil {
				return err
			}
			if err := showKeptTx(ctx, tx, op, kept, false); err != nil {
				return err
			}
			a.keep(x.Seq, kept)
			if !x.Edit.Empty() {
				if a.edits.Entries == nil {
					a.edits.Entries = map[string]approval.EntryEdit{}
				}
				a.edits.Entries[strconv.Itoa(x.Seq)] = x.Edit
			}
			seqs = append(seqs, x.Seq)
			if p := sectionOpProject(op); p != "" && !slices.Contains(projects, p) {
				projects = append(projects, p)
			}
			if !slices.Contains(tasks, op.TaskGID) {
				tasks = append(tasks, op.TaskGID)
			}
		}
		for _, g := range tasks {
			if err := reapplyTaskTx(ctx, tx, g); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE approvals SET op_count = op_count + ? WHERE id = ?", len(seqs), r.ID); err != nil {
			return err
		}
		for _, p := range projects { // (those queued later move sections over them)
			if err := reapplySectionOps(ctx, tx, p); err != nil {
				return err
			}
		}
		slices.Sort(seqs)
		a.edits.Excluded = keep
		return finishEditTx(ctx, tx, r.ID, by, r.At, &a.edits, approval.EditStep{Seqs: seqs})
	})
	return changed, err
}

// makerLeftOut is the number of the entry of left (taken out, not put back now) that makes
// what op names, as entryClosureTx finds it: op cannot be there without it.
func makerLeftOut(op Op, left []approval.ExcludedEntry) (seq int, ok bool, err error) {
	payload, err := json.Marshal(nonNil(op.Payload))
	if err != nil {
		return 0, false, err
	}
	for _, x := range left {
		g := outbox.MadeOnlyBy(Op{Kind: Kind(x.Kind), TaskGID: x.Target, Payload: x.Payload})
		if g != "" && (op.TaskGID == g || strings.Contains(string(payload), `"`+g+`"`)) {
			return x.Seq, true, nil
		}
	}
	return 0, false, nil
}

// restoreEntryTx writes entry op back to the outbox (under its ID when no other entry took
// it) and shows in the cache what it does: a task it creates (with its project, parent and
// custom fields), a comment it adds, the fields it changes, the relation it adds or
// removes, the value, the move or the parent it sets.
func restoreEntryTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE id = ?", op.ID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		op.ID = 0
	}
	if err := applyEntryTx(ctx, tx, *op); err != nil {
		return err
	}
	payload, err := json.Marshal(nonNil(op.Payload))
	if err != nil {
		return err
	}
	base, err := json.Marshal(nonNil(op.Base))
	if err != nil {
		return err
	}
	var id any
	if op.ID != 0 {
		id = op.ID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox(id, kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place,
		approval_id, approval_seq) VALUES(?, ?, ?, ?, ?, '', ?, '{}', ?, ?, ?, ?)`, id, op.Kind, op.TaskGID, string(payload), string(base),
		op.State, op.CreatedAt, placeColumn(op), op.ApprovalID, op.ApprovalSeq)
	return err
}

// recreateTaskTx makes again the local task a create (op) makes, as it was queued.
func recreateTaskTx(ctx context.Context, tx *sql.Tx, op Op) error {
	p, _ := outbox.BestEffortPayload[outbox.CreateTask](op)
	subtype := outbox.Str(p.ResourceSubtype)
	if subtype == "" {
		subtype = "default_task"
	}
	completed := p.Completed != nil && *p.Completed
	if _, err := tx.ExecContext(ctx, `INSERT INTO tasks
		(gid, workspace_gid, name, notes, html_notes, due_on, start_on, assignee_gid, parent_gid, created_at, modified_at,
			completed, resource_subtype)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.TaskGID, p.Workspace, p.Name, outbox.Str(p.Notes), outbox.Str(p.HTMLNotes), outbox.Str(p.DueOn), outbox.Str(p.StartOn),
		outbox.Str(p.Assignee), p.Parent, op.CreatedAt, op.CreatedAt, completed, subtype); err != nil {
		return err
	}
	if p.Parent != "" {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET num_subtasks = num_subtasks + 1 WHERE gid = ?", p.Parent); err != nil {
			return err
		}
	}
	if p.Project != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES(?, ?, ?)",
			op.TaskGID, p.Project, outbox.Str(p.Section)); err != nil {
			return err
		}
	}
	rest := map[string]any{}
	for k, v := range outbox.PayloadFields(op) {
		switch k {
		case "liked", "approval_status", "custom_type", "custom_type_status_option":
			rest[k] = v
		}
	}
	if err := applyFields(ctx, tx, op.TaskGID, rest, time.Time{}); err != nil {
		return err
	}
	for _, f := range slices.Sorted(maps.Keys(p.CustomFields)) {
		d, err := getFieldDef(ctx, tx, f)
		if err != nil {
			return err
		}
		v := cfStored(p.CustomFields[f])
		display, err := valueDisplay(ctx, tx, d, v)
		if err != nil {
			return err
		}
		if err := applyCustomField(ctx, tx, op.TaskGID, f, v, display); err != nil {
			return err
		}
	}
	return nil
}
