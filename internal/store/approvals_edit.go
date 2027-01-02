package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// A person changes an approval before approving it (Issue #294, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-edit.md 3 章): EditApprovalEntry changes the values of one
// entry, ExcludeApprovalEntries takes entries out (with what goes with them: the entries
// of the same groups and those that name a task they create). Both happen in one
// transaction, only for a human entry point (editorOf), only while what the approval
// holds is what the person was shown (its fingerprint), never for an entry that may have
// reached Asana, and never when an entry queued later (another approval's or the user's)
// changes the same field. The cache follows (what was queued later applied again), and
// who changed it, when, and the agent's values are kept (approval.Edits).

// editorOf is who changes an approval in ctx: the TUI (approval.ByTUI), or asagao web once
// its passkey was checked (approval.ByWeb: a context marked approval.WebVerified, Issue
// #294 段 5, design-web-edit.md 2 章). Anything else (an agent's entry point, asagao web
// without the mark, the push, the approvals' own) is approval.ErrNotEditor. The mark is
// looked at here, before the context is made the approvals' own (approval.Managing):
// webWrite still refuses every other write of asagao web's.
func editorOf(ctx context.Context) (approval.ApprovedBy, error) {
	w, ok := audit.WhoFrom(ctx)
	if !ok || audit.IsInternal(ctx) || approval.IsManaging(ctx) {
		return "", approval.ErrNotEditor
	}
	if _, decided := approval.DecisionFrom(ctx); decided {
		return "", approval.ErrNotEditor
	}
	switch {
	case w.By == desk.ByTUI:
		return approval.ByTUI, nil
	case w.By == audit.ByWeb && approval.WebVerified(ctx):
		return approval.ByWeb, nil
	}
	return "", approval.ErrNotEditor
}

// editedApproval is what changing an approval reads of it.
type editedApproval struct {
	id      string
	account string
	edits   approval.Edits
	ops     []Op // in their order in it
}

// editableApprovalTx reads approval id for a person to change it: sealed, built, awaiting,
// held or failed (ErrApprovalNotReady else), with all of its entries
// (approval.ErrIncomplete when one is gone).
func editableApprovalTx(ctx context.Context, tx *sql.Tx, id string) (editedApproval, error) {
	a := editedApproval{id: id}
	var state approval.State
	var sealed, raw string
	var building, count int
	err := tx.QueryRowContext(ctx, "SELECT state, sealed_at, account, building, op_count, edits FROM approvals WHERE id = ?", id).
		Scan(&state, &sealed, &a.account, &building, &count, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if !approval.Choosable(state, sealed != "") || building != approval.BuildDone {
		return a, ErrApprovalNotReady
	}
	a.edits = approval.ParseEdits(raw, termsafe.Unmarshal)
	if a.edits.Kept == nil {
		a.edits.Kept = map[string]map[string]any{} // (shared by the copies of a: keep)
	}
	if a.ops, err = opsWhere(ctx, tx, nil, "approval_id = ?", id); err != nil {
		return a, err
	}
	if len(a.ops) < count {
		return a, approval.ErrIncomplete
	}
	slices.SortStableFunc(a.ops, func(x, y Op) int { return x.ApprovalSeq - y.ApprovalSeq })
	return a, nil
}

// sameShown reports whether a, read again, makes the fingerprint shown with before.
func (a editedApproval) sameShown(fp string, before map[int]map[string]any) (bool, error) {
	rows, err := approvalFPRows(a.ops, before)
	if err != nil {
		return false, err
	}
	got, err := approval.Fingerprint(a.account, rows)
	return got == fp, err
}

func (a editedApproval) entry(seq int) (Op, bool) {
	i := slices.IndexFunc(a.ops, func(op Op) bool { return op.ApprovalSeq == seq })
	if i < 0 {
		return Op{}, false
	}
	return a.ops[i], true
}

// EditApprovalEntry changes the fields r.Set of entry r.Seq of approval r.ID, as a person
// of a human entry point (editorOf), in one transaction: only when it may be changed
// (editableApprovalTx, approval.CheckEdit) and holds what was shown (changed, and nothing
// is written, else), and no entry queued later and not sent changes the same field
// (approval.StackedError). The agent's value of each field changed is kept the first time
// (Edits.Entries), the entry's payload changed, the cache made to show it (with what was
// queued later on the same task applied again), and who changed it and when written; its
// summary and fingerprint are made again. A Set that changes nothing writes nothing.
func (s *Store) EditApprovalEntry(ctx context.Context, r readmodel.EditRequest) (changed bool, err error) {
	by, err := editorOf(ctx)
	if err != nil {
		return false, err
	}
	who := ctx
	r.Before = cleanBefore(r.Before)
	ctx = approval.Managing(ctx)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		changed, err = editEntryTx(ctx, tx, who, by, r, true)
		return err
	})
	return changed, err
}

// editEntryTx is EditApprovalEntry's change in tx (ctx the approvals' own, who the
// person's): with shown, only when the approval holds what was shown (changed else).
func editEntryTx(ctx context.Context, tx *sql.Tx, who context.Context, by approval.ApprovedBy, r readmodel.EditRequest, shown bool) (changed bool, err error) {
	a, err := editableApprovalTx(ctx, tx, r.ID)
	if err != nil {
		return false, err
	}
	if shown {
		if same, err := a.sameShown(r.Fingerprint, r.Before); err != nil || !same {
			return err == nil, err
		}
	}
	return false, editEntryBodyTx(ctx, tx, who, by, r, a)
}

// editEntryBodyTx changes entry r.Seq of a (read in tx) as EditApprovalEntry says.
func editEntryBodyTx(ctx context.Context, tx *sql.Tx, who context.Context, by approval.ApprovedBy, r readmodel.EditRequest, a editedApproval) error {
	{
		op, ok := a.entry(r.Seq)
		if !ok {
			return &approval.NoEntryError{Seq: r.Seq}
		}
		set := maps.Clone(r.Set)
		cfSet, hasCF := set["custom_fields"].(map[string]any)
		delete(set, "custom_fields")
		if err := approval.CheckEdit(op, set, r.Remove...); err != nil {
			return err
		}
		if hasCF && op.Kind != OpCreateTask {
			return &approval.NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: "custom_fields"}
		}
		cur := outbox.PayloadFields(op) // (the values it had: read before it changes)
		next := op
		outbox.OwnPayload(&next)
		next.Base = maps.Clone(op.Base)
		if next.Base == nil {
			next.Base = map[string]any{}
		}
		var touched, drop []string
		upd := map[string]any{}
		agent := a.edits.Entries[strconv.Itoa(r.Seq)].AgentAfter
		for _, k := range slices.Sorted(maps.Keys(set)) {
			agentNil := false
			if v, ok := agent[k]; ok && v == nil { // (back at the agent's value: none)
				agentNil = true
			}
			// (a field not sent is removed: Remove; a field's value none clears it)
			if set[k] == nil && !agentNil && !((op.Kind == OpSetCustomField || op.Kind == outbox.KindGitHubSetField) && k == "value") {
				return &approval.NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: k}
			}
			if old, ok := outbox.Field(op, k); ok && sameJSON(old, set[k]) {
				continue
			}
			upd[k] = set[k]
			touched = append(touched, k)
		}
		for _, k := range r.Remove {
			if _, ok := outbox.Field(op, k); ok && !slices.Contains(touched, k) {
				drop = append(drop, k)
				touched = append(touched, k)
			}
		}
		if op.Kind == OpCreateSection || op.Kind == OpInsertSection {
			upd, drop, touched = onePosition(op, upd, drop, touched)
		}
		if hasCF && len(cfSet) > 0 {
			v, _ := outbox.Field(op, "custom_fields")
			was, _ := v.(map[string]any)
			project := outbox.FieldStr(op, "project")
			if p, ok := upd["project"].(string); ok {
				project = p
			}
			now, err := createFieldsTx(ctx, tx, project, was, cfSet)
			if err != nil {
				return err
			}
			if !sameJSON(was, now) {
				if len(now) == 0 {
					drop = append(drop, "custom_fields")
				} else {
					upd["custom_fields"] = now
				}
				touched = append(touched, "custom_fields")
			}
		}
		if err := outbox.MergeFields(&next, upd); err != nil {
			return err
		}
		if err := outbox.DropFields(&next, drop...); err != nil {
			return err
		}
		if len(touched) == 0 {
			return nil
		}
		if nothingLeft(next) {
			return &approval.NothingLeftError{Seq: op.ApprovalSeq}
		}
		if err := outbox.CheckFields(op.Kind, next.Payload); err != nil {
			return err
		}
		if op.Kind == OpInsertSection && outbox.FieldStr(next, "before") == "" && outbox.FieldStr(next, "after") == "" {
			return editErr(tEditNeedPos)
		}
		if err := checkEntryTx(ctx, tx, a, op, &next, touched); err != nil {
			return err
		}
		dates := map[string]any{}
		for _, k := range []string{"start_on", "due_on", "resource_subtype"} {
			if slices.Contains(touched, k) {
				v, ok := outbox.Field(next, k)
				if !ok && op.Kind == OpUpdateTask { // (left out: the task keeps the value it has)
					v, ok = op.Base[k]
				}
				if !ok || v == nil { // (none: an agent's null, put back)
					v = zeroField(k)
				}
				dates[k] = v
			}
		}
		if err := checkEditDatesTx(ctx, tx, op, dates); err != nil {
			return err
		}
		if err := checkProjectDatesTx(ctx, tx, op, next, touched); err != nil {
			return err
		}
		// (of the fields changed alone, as they were and as they are)
		if err := stackedLaterTx(ctx, tx, op, slices.Concat(editKeysOf(op, touched), editKeysOf(next, touched)), nil); err != nil {
			return err
		}
		key := strconv.Itoa(r.Seq)
		if a.edits.Entries == nil {
			a.edits.Entries = map[string]approval.EntryEdit{}
		}
		ee := a.edits.Entries[key]
		var addedFields []string
		for _, k := range touched {
			had, has := outbox.Field(op, k)
			to, holds := outbox.Field(next, k)
			ee.Touch(k, had, has, to, holds, sameJSON)
			if !has && holds && slices.Contains(ee.Added, k) {
				addedFields = append(addedFields, key+":"+k)
			}
		}
		if ee.Empty() {
			delete(a.edits.Entries, key)
		} else {
			a.edits.Entries[key] = ee
		}
		if len(a.edits.Entries) == 0 {
			a.edits.Entries = nil
		}
		b, err := json.Marshal(next.Payload)
		if err != nil {
			return err
		}
		// (the payload first: what is queued on the task is applied again from the outbox)
		if _, err := tx.ExecContext(ctx, "UPDATE outbox SET payload = ? WHERE id = ?", string(b), op.ID); err != nil {
			return err
		}
		if err := refreshEntryTx(ctx, tx, a, op, &next, touched); err != nil {
			return err
		}
		if err := saveBaseTx(ctx, tx, op.ID, next.Base); err != nil {
			return err
		}
		if op.Kind == OpAddComment || op.Kind == OpUpdateStory {
			if err := applyEditTx(ctx, tx, op, next); err != nil {
				return err
			}
		}
		if err := rebaseSameApprovalTx(ctx, tx, a, op, next, touched); err != nil {
			return err
		}
		recordEdit(who, tx, cur, op.Base, next)
		return finishEditTx(ctx, tx, r.ID, by, r.At, &a.edits,
			approval.EditStep{Seqs: []int{r.Seq}, AddedFields: addedFields})
	}
}

// checkEditDatesTx checks the dates a person sets on a task's entry op (set) as a write
// checks them: with the task's other date as the cache has it, and no start date on a
// milestone (task.CheckMilestoneStart, task.CheckDates).
func checkEditDatesTx(ctx context.Context, tx *sql.Tx, op Op, set map[string]any) error {
	_, setsStart := set["start_on"]
	_, setsDue := set["due_on"]
	if (op.Kind != OpUpdateTask && op.Kind != OpCreateTask) || (!setsStart && !setsDue) {
		return nil
	}
	var subtype, start, due string
	err := tx.QueryRowContext(ctx, "SELECT resource_subtype, start_on, due_on FROM tasks WHERE gid = ?", op.TaskGID).Scan(&subtype, &start, &due)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if s, ok := set["start_on"].(string); ok {
		start = s
	}
	cleared := false
	if d, ok := set["due_on"].(string); ok {
		due, cleared = d, d == ""
	}
	if err := task.CheckMilestoneStart(subtype, start, set); err != nil {
		return err
	}
	return task.CheckDates(start, due, cleared)
}

// applyEditTx shows in the cache what a comment's entry next (op changed) does, and
// applies again what was queued later on the same task (a task's entries: refreshEntryTx).
func applyEditTx(ctx context.Context, tx *sql.Tx, op, next Op) error {
	switch op.Kind {
	case OpAddComment:
		p, _ := outbox.BestEffortPayload[outbox.AddComment](next)
		if p.StoryGID != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE stories SET text = ?, html_text = ? WHERE gid = ?", p.Text, p.HTMLText, p.StoryGID); err != nil {
				return err
			}
		}
		return reapplyStoryOps(ctx, tx, op.TaskGID)
	case OpUpdateStory:
		return reapplyStoryOps(ctx, tx, op.TaskGID)
	}
	return nil
}

// recordEdit keeps the record's queued line (Issue #190) of a person's change of entry op
// (now next): from the values it had (had, as its kind's struct read them; base) to the
// person's, by the writer of ctx.
func recordEdit(ctx context.Context, tx *sql.Tx, had, base map[string]any, next Op) {
	buf, err := recording(ctx, tx)
	if buf == nil || err != nil {
		return
	}
	r := entryRecord(ctx, tx, &next, audit.EventQueued)
	r.Changes, r.Item = opChanges(next.Kind, had, outbox.PayloadFields(next), base, true)
	buf.lines = append(buf.lines, pendingLine{ctx, r})
}

// finishEditTx writes who changed approval id (by, at) and what (edits, with step: the
// entries changed and what was added), and makes its summary and fingerprint again. The
// cache changed: a running TUI reads it again (Asana's revision).
func finishEditTx(ctx context.Context, tx *sql.Tx, id string, by approval.ApprovedBy, at time.Time, edits *approval.Edits, step approval.EditStep) error {
	t := formatTime(at)
	step.By, step.At = string(by), t
	edits.AddStep(step)
	doc, err := edits.JSON()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE approvals SET edited_by = ?, edited_at = ?, edits = ? WHERE id = ?",
		string(by), t, doc, id); err != nil {
		return err
	}
	if err := summarizeApprovalTx(ctx, tx, id); err != nil {
		return err
	}
	return bumpAsanaRev(ctx, tx)
}

// summarizeApprovalTx writes the summary and the fingerprint of approval id again from the
// entries it holds now, whatever its state (an entry sent is as its copy says). One that
// holds nothing any more keeps what it said.
func summarizeApprovalTx(ctx context.Context, tx *sql.Tx, id string) error {
	var account string
	if err := tx.QueryRowContext(ctx, "SELECT account FROM approvals WHERE id = ?", id).Scan(&account); err != nil {
		return err
	}
	ops, err := opsWhere(ctx, tx, nil, "approval_id = ?", id)
	if err != nil || len(ops) == 0 {
		return err
	}
	slices.SortStableFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	rows, err := approvalFPRows(ops, nil)
	if err != nil {
		return err
	}
	fp, err := approval.Fingerprint(account, rows)
	if err != nil {
		return err
	}
	summary, err := summaryOfOps(ctx, tx, ops)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE approvals SET summary = ?, fingerprint = ? WHERE id = ?", summary, fp, id)
	return err
}

// stackedLaterTx is an approval.StackedError when an entry queued after op, not sent, of
// another approval or the user's, and not among skip (outbox IDs), changes one of op's
// fields keys (approval.FieldKey: a description's or a comment's text are one): a task's
// field, a custom field, a GitHub item's field, or a comment's text.
func stackedLaterTx(ctx context.Context, tx *sql.Tx, op Op, keys []string, skip map[int64]bool) error {
	want := map[string]bool{}
	for _, k := range keys {
		want[approval.FieldKey(k)] = true
	}
	var later []Op
	var err error
	switch op.Kind {
	case outbox.KindGitHubAddComment: // its own text: no later entry changes it
		return nil
	case OpAddComment, OpUpdateStory:
		story := ""
		if op.Kind == OpAddComment {
			p, _ := outbox.BestEffortPayload[outbox.AddComment](op)
			story = p.StoryGID
		} else {
			p, _ := outbox.BestEffortPayload[outbox.UpdateStory](op)
			story = p.Story
		}
		if story == "" {
			return nil
		}
		later, err = opsWhere(ctx, tx, nil, "id > ? AND "+stateSQL("state", outbox.Undelivered)+" AND approval_id <> ? AND kind IN (?, ?) AND instr(payload, ?) > 0",
			op.ID, op.ApprovalID, OpUpdateStory, OpDeleteStory, `"`+story+`"`)
		if err != nil {
			return err
		}
		for _, l := range later {
			if !skip[l.ID] && want["text"] {
				return &approval.StackedError{ID: l.ApprovalID, Field: "text"}
			}
		}
		return nil
	}
	later, err = opsWhere(ctx, tx, nil, "task_gid = ? AND id > ? AND "+stateSQL("state", outbox.Undelivered)+" AND approval_id <> ?",
		op.TaskGID, op.ID, op.ApprovalID)
	if err != nil {
		return err
	}
	slices.SortStableFunc(later, func(a, b Op) int { return int(a.ID - b.ID) })
	for _, l := range later {
		if skip[l.ID] || l.Kind == OpCreateTask {
			continue
		}
		for _, k := range entryKeys(l) {
			if want[approval.FieldKey(k)] {
				return &approval.StackedError{ID: l.ApprovalID, Field: approval.FieldKey(k)}
			}
		}
	}
	return nil
}

// editKeys are the fields entry op changes, as stackedLaterTx compares them (entryKeys, and
// a comment's text).
func editKeys(op Op) []string { return editKeysOf(op, payloadKeys(op)) }

// editKeysOf is editKeys for payload keys ks of op.
func editKeysOf(op Op, ks []string) []string {
	switch op.Kind {
	case OpAddComment, OpUpdateStory:
		return []string{"text"}
	}
	return entryKeysOf(op, ks)
}

// ApprovalExcludeRange is what taking entries seqs of approval id out takes with them
// (readmodel.ExcludeRange): the TUI says it before it asks. It writes nothing.
func (s *Store) ApprovalExcludeRange(ctx context.Context, id string, seqs []int) (readmodel.ExcludeRange, error) {
	var rng readmodel.ExcludeRange
	err := s.tx(ctx, func(tx *sql.Tx) error {
		a, err := editableApprovalTx(ctx, tx, id)
		if err != nil {
			return err
		}
		rng, _, err = excludeRangeTx(ctx, tx, id, a, seqs)
		return err
	})
	return rng, err
}

// excludeRangeTx gathers what taking entries seqs of approval a (id) out takes with them
// (design-edit.md 3.2): the entries that name what one of them makes, and the local
// subtasks of those (entryClosureTx), the values of a field one of them adds to the
// project (losesFieldTx), and the entries of the same groups (Edits.Groups), again for
// what that adds, until nothing more is added. inside are the entries gathered.
func excludeRangeTx(ctx context.Context, tx *sql.Tx, id string, a editedApproval, seqs []int) (readmodel.ExcludeRange, []Op, error) {
	rng := readmodel.ExcludeRange{Seqs: sortedSeqs(seqs)}
	if len(rng.Seqs) == 0 {
		return rng, nil, &approval.NoEntryError{}
	}
	cur := map[int]bool{}
	for _, seq := range rng.Seqs {
		if _, ok := a.entry(seq); !ok {
			return rng, nil, &approval.NoEntryError{Seq: seq}
		}
		cur[seq] = true
	}
	why := map[int]string{} // what added it: "group" or "dep"
	var inside []Op
	for {
		in, outside, err := entryClosureTx(ctx, tx, id, slices.Sorted(maps.Keys(cur)))
		if err != nil {
			return rng, nil, err
		}
		inside, rng.Outside = in, outside
		grew := false
		for _, op := range in {
			if !cur[op.ApprovalSeq] {
				cur[op.ApprovalSeq], why[op.ApprovalSeq], grew = true, "dep", true
			}
		}
		// the values of a field that an entry taken out adds to the project (Issue #442):
		// without it Asana refuses them
		var adds []Op // the entries taken out that add a field to a project
		for _, e := range a.ops {
			if cur[e.ApprovalSeq] && e.Kind == OpAddFieldSetting {
				adds = append(adds, e)
			}
		}
		for _, x := range a.ops {
			if cur[x.ApprovalSeq] || len(adds) == 0 {
				continue
			}
			lost, err := losesFieldTx(ctx, tx, adds, x)
			if err != nil {
				return rng, nil, err
			}
			if lost {
				cur[x.ApprovalSeq], why[x.ApprovalSeq], grew = true, "dep", true
			}
		}
		for _, seq := range slices.Sorted(maps.Keys(cur)) {
			for _, g := range a.edits.GroupsOf(seq) {
				for _, op := range a.ops {
					if !cur[op.ApprovalSeq] && slices.Contains(a.edits.GroupsOf(op.ApprovalSeq), g) {
						cur[op.ApprovalSeq], why[op.ApprovalSeq], grew = true, "group", true
						if !slices.Contains(rng.Groups, g) {
							rng.Groups = append(rng.Groups, g)
						}
					}
				}
			}
		}
		if !grew {
			break
		}
	}
	rng.All = slices.Sorted(maps.Keys(cur))
	for _, seq := range rng.All {
		switch why[seq] {
		case "group":
			rng.Grouped = append(rng.Grouped, seq)
		case "dep":
			rng.Dependent = append(rng.Dependent, seq)
		}
	}
	slices.SortStableFunc(inside, func(x, y Op) int { return x.ApprovalSeq - y.ApprovalSeq })
	for _, op := range inside {
		if approval.MaybeSent(op) {
			rng.MaybeSent = append(rng.MaybeSent, op.ApprovalSeq)
		}
	}
	for _, op := range a.ops {
		if !cur[op.ApprovalSeq] && op.State != outbox.StateSent {
			rng.Rest++
		}
	}
	return rng, inside, nil
}

// losesFieldTx reports whether x sets a value of a field that adds (entries taken out
// together) add to projects, on a task that has the field by those projects only: taking
// them out leaves x a value Asana refuses. A task in another project with the field keeps
// it (the cache has the field in the projects of adds too, until they are taken out).
func losesFieldTx(ctx context.Context, tx *sql.Tx, adds []Op, x Op) (bool, error) {
	if x.TaskGID == "" {
		return false, nil
	}
	gone := map[string]map[string]bool{} // field → the projects it is taken off
	for _, e := range adds {
		if f := outbox.SetsAddedField(e, x); f != "" {
			if gone[f] == nil {
				gone[f] = map[string]bool{}
			}
			gone[f][e.TaskGID] = true
		}
	}
	for f, projects := range gone {
		with, err := queryStrings(ctx, tx, `SELECT m.project_gid FROM task_memberships m
			JOIN project_custom_fields f ON f.project_gid = m.project_gid
			WHERE m.task_gid = ? AND f.field_gid = ? ORDER BY m.project_gid`, x.TaskGID, f)
		if err != nil {
			return false, err
		}
		in, others := false, false
		for _, p := range with {
			if projects[p] {
				in = true
			} else {
				others = true
			}
		}
		if in && !others {
			return true, nil
		}
	}
	return false, nil
}

// sortedSeqs is seqs sorted, each once.
func sortedSeqs(seqs []int) []int {
	s := slices.Clone(seqs)
	slices.Sort(s)
	return slices.Compact(s)
}

// outsideNames names what is not the approval's but would go with entries taken out.
func outsideNames(outside []readmodel.ApprovalOutside) []string {
	var out []string
	for _, o := range outside {
		s := o.Name + " (" + o.GID + ")"
		if o.Kind == readmodel.OutsideEntry {
			s = o.Op + " " + s
			if o.ApprovalID != "" {
				s += " " + o.ApprovalID + " [" + strconv.Itoa(o.Seq) + "]"
			}
		}
		out = append(out, s)
	}
	return out
}

// ExcludeApprovalEntries takes entries r.Seqs of approval r.ID out, with what goes with
// them (excludeRangeTx), as a person of a human entry point (editorOf), in one
// transaction: only when it may be changed and holds what was shown (changed, and
// nothing is written, else), when what goes is r.Range (changed else: the person was not
// told), none of it may have reached Asana (approval.MaybeSentError), nothing of what is
// not the approval's would go (approval.OutsideError), something is left to send
// (approval.ErrExcludeAll: discard it instead) and no entry queued later and not sent
// changes a field of one of them (approval.StackedError). The entries are removed and the
// cache goes back as when an approval is discarded; each is kept as the agent wrote it
// (Edits.Excluded, one step), its count goes down, and who and when are written.
func (s *Store) ExcludeApprovalEntries(ctx context.Context, r readmodel.ExcludeRequest) (changed bool, err error) {
	by, err := editorOf(ctx)
	if err != nil {
		return false, err
	}
	r.Before = cleanBefore(r.Before)
	ctx = withDropWhy(approval.Managing(ctx), audit.ReasonUserDiscarded)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		changed, err = excludeEntriesTx(ctx, tx, by, r, true)
		return err
	})
	return changed, err
}

// excludeEntriesTx is ExcludeApprovalEntries' taking out in tx (ctx the approvals' own,
// with why the entries are dropped): with shown, only when the approval holds what was
// shown (changed else).
func excludeEntriesTx(ctx context.Context, tx *sql.Tx, by approval.ApprovedBy, r readmodel.ExcludeRequest, shown bool) (changed bool, err error) {
	a, err := editableApprovalTx(ctx, tx, r.ID)
	if err != nil {
		return false, err
	}
	if shown {
		if same, err := a.sameShown(r.Fingerprint, r.Before); err != nil || !same {
			return err == nil, err
		}
	}
	rng, inside, err := excludeRangeTx(ctx, tx, r.ID, a, r.Seqs)
	if err != nil {
		return false, err
	}
	switch {
	case len(rng.Outside) > 0:
		return false, &approval.OutsideError{Names: outsideNames(rng.Outside)}
	case len(rng.MaybeSent) > 0:
		return false, &approval.MaybeSentError{Seq: rng.MaybeSent[0]}
	case !slices.Equal(rng.All, sortedSeqs(r.Range)):
		return true, nil // more (or less) goes than the person was told
	case rng.Rest == 0:
		return false, approval.ErrExcludeAll
	}
	return false, excludeBodyTx(ctx, tx, by, r, a, rng, inside)
}

// excludeBodyTx takes the entries inside (rng) out of a (read in tx).
func excludeBodyTx(ctx context.Context, tx *sql.Tx, by approval.ApprovedBy, r readmodel.ExcludeRequest, a editedApproval, rng readmodel.ExcludeRange, inside []Op) error {
	{
		ids := map[int64]bool{}
		for _, op := range inside {
			ids[op.ID] = true
		}
		for _, op := range inside {
			if err := stackedLaterTx(ctx, tx, op, editKeys(op), ids); err != nil {
				return err
			}
		}
		step := 0
		for _, x := range a.edits.Excluded {
			step = max(step, x.Step)
		}
		step++
		for _, op := range inside {
			key := strconv.Itoa(op.ApprovalSeq)
			ee := a.edits.Entries[key]
			delete(a.edits.Entries, key)
			if a.edits.AddedRow(op.ApprovalSeq) { // a person's: gone, not kept (design-fields.md 6.2)
				a.edits.AddedRows = slices.DeleteFunc(a.edits.AddedRows, func(s int) bool { return s == op.ApprovalSeq })
				continue
			}
			kept, err := readKeptTx(ctx, tx, op, a.kept(op.ApprovalSeq))
			if err != nil {
				return err
			}
			agent := ee.AgentPayload(outbox.PayloadFields(op)) // (a map of its own)
			a.edits.Excluded = append(a.edits.Excluded, approval.ExcludedEntry{Seq: op.ApprovalSeq, Kind: string(op.Kind),
				Target: op.TaskGID, AgentAfter: agent, Step: step, OutboxID: op.ID, Place: op.Place, Base: op.Base,
				Payload: op.Payload, CreatedAt: op.CreatedAt, Edit: ee, Kept: kept})
		}
		if len(a.edits.AddedRows) == 0 {
			a.edits.AddedRows = nil
		}
		if len(a.edits.Entries) == 0 {
			a.edits.Entries = nil
		}
		if err := undoApprovalOpsTx(ctx, tx, slices.Clone(inside), a.edits.Kept, discardOpTx); err != nil {
			return err
		}
		for _, op := range inside {
			a.keep(op.ApprovalSeq, nil)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE approvals SET op_count = max(0, op_count - ?) WHERE id = ?", len(inside), r.ID); err != nil {
			return err
		}
		return finishEditTx(ctx, tx, r.ID, by, r.At, &a.edits, approval.EditStep{Seqs: rng.All})
	}
}
