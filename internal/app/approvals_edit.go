package app

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A person changes an approval before approving it (Issue #294, openspec/changes/
// approval-edit-batch design-edit.md 3 章), from a human entry point (the TUI): Edit
// changes the values of one entry as the person wrote them (EditDoc), Exclude takes
// entries out with what goes with them (ExcludeClosure says what that is first). Both are
// done only while the approval holds what was shown (Shown); then its fingerprint
// changes, and it is shown again to be approved.

// ApprovalEditStore is the store's part of changing an approval.
type ApprovalEditStore interface {
	EditApprovalEntry(ctx context.Context, r readmodel.EditRequest) (changed bool, err error)
	ExcludeApprovalEntries(ctx context.Context, r readmodel.ExcludeRequest) (changed bool, err error)
	ApprovalExcludeRange(ctx context.Context, id string, seqs []int) (readmodel.ExcludeRange, error)
}

// EditDoc is an entry's fields as a person reads and writes them (approval.DocFields:
// name, notes and text as Markdown, due_on and start_on as dates, completed as true or
// false), by field.
type EditDoc map[string]string

var (
	tEditNotesLong = i18n.New("説明が%w（%d 文字まで、%d 文字あります）", "the description is %w (up to %d characters, it has %d)")
	tEditTextEmpty = i18n.New("本文を空にはできません (外すなら x)", "the text cannot be empty (take it out with x)")
	tEditBadDate   = i18n.New("%s の日付が正しくありません: %s", "the date of %s is not valid: %s")
	tEditBadBool   = i18n.New("completed は true か false です: %s", "completed is true or false: %s")
	tEditNoText    = i18n.New("承認の書き換えに使う文の変換がありません", "no text conversion to change an approval with")
)

// Edit changes entry seq of approval shown.ID, by the human entry point of ctx: the fields
// of after that are not as before (what the person was shown, field by field) are checked
// as the writes check them and replace those of its payload (a description or a text
// written as Markdown again: only the fields changed, never the others, so that a field
// not touched stays byte for byte what the agent wrote). changed: what it holds changed
// since it was shown (nothing was written: show it again).
func (a *Approvals) Edit(ctx context.Context, shown Shown, seq int, before, after EditDoc) (changed bool, err error) {
	if _, err := human(ctx); err != nil {
		return false, err
	}
	es, ok := a.Store.(ApprovalEditStore)
	if a.Store == nil || !ok {
		return false, approval.ErrNotEditor
	}
	rec, err := a.Store.GetApprovalRecord(ctx, shown.ID)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(rec.Ops, func(op outbox.Op) bool { return op.ApprovalSeq == seq })
	if i < 0 {
		return false, &approval.NoEntryError{Seq: seq}
	}
	op := rec.Ops[i]
	set := map[string]any{}
	for _, f := range approval.DocFields(op) {
		v, ok := after[f]
		if !ok || v == before[f] {
			continue
		}
		if err := a.editField(op, f, v, set); err != nil {
			return false, err
		}
	}
	if len(set) == 0 {
		return false, nil
	}
	if err := approval.CheckEdit(op, set); err != nil {
		return false, err
	}
	return es.EditApprovalEntry(ctx, readmodel.EditRequest{ID: shown.ID, Fingerprint: shown.Fingerprint,
		Before: shown.Before, Seq: seq, Set: set, At: a.now()})
}

// editField puts in set the payload's values of field f of entry op written as v,
// checked as the writes check them.
func (a *Approvals) editField(op outbox.Op, f, v string, set map[string]any) error {
	has := func(k string) bool { _, ok := op.Payload[k]; return ok }
	switch f {
	case "name":
		v = strings.TrimSpace(v)
		if err := desk.CheckSectionName(v); err != nil { // (a name's rule: not empty, 1,024 characters)
			return err
		}
		set["name"] = v
	case "due_on", "start_on":
		d, err := dates.Parse(strings.TrimSpace(v), a.now())
		if err != nil {
			return i18n.Errorf(tEditBadDate, f, v)
		}
		set[f] = d
	case "completed":
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "yes", "x", "完了":
			set[f] = true
		case "false", "no", "", "未完了":
			set[f] = false
		default:
			return i18n.Errorf(tEditBadBool, v)
		}
	case "notes":
		v = strings.TrimSpace(v)
		if n := utf8.RuneCountInString(v); n > desk.MaxTextLen {
			return i18n.Errorf(tEditNotesLong, desk.ErrTooLong, desk.MaxTextLen, n)
		}
		if has("html_notes") {
			if a.Text == nil {
				return i18n.Errorf(tEditNoText)
			}
			html, plain := a.Text.TaskNotes(v)
			set["html_notes"] = html
			if has("notes") {
				set["notes"] = plain
			}
		} else {
			set["notes"] = v
		}
	case "text":
		v = strings.TrimSpace(v)
		if v == "" {
			return i18n.Errorf(tEditTextEmpty)
		}
		if err := desk.CheckComment(v); err != nil {
			return err
		}
		if has("html_text") {
			if a.Text == nil {
				return i18n.Errorf(tEditNoText)
			}
			html, plain := a.Text.Comment(v)
			set["html_text"] = html
			if has("text") {
				set["text"] = plain
			}
		} else {
			set["text"] = v
		}
	}
	return nil
}

// ExcludeClosure is what taking entries seqs of approval id out takes with them (the
// entries of the same groups, those that name a task they create) and what of it is not
// the approval's or may have reached Asana (then they are not taken out): the TUI says it
// before it asks.
func (a *Approvals) ExcludeClosure(ctx context.Context, id string, seqs []int) (readmodel.ExcludeRange, error) {
	if _, err := human(ctx); err != nil {
		return readmodel.ExcludeRange{}, err
	}
	es, ok := a.Store.(ApprovalEditStore)
	if a.Store == nil || !ok {
		return readmodel.ExcludeRange{}, approval.ErrNotEditor
	}
	return es.ApprovalExcludeRange(ctx, id, seqs)
}

// Exclude takes the entries of rng (ExcludeClosure's, which the person was shown before
// saying yes) out of approval shown.ID, by the human entry point of ctx. changed: what it
// holds, or what would go with them, changed since (nothing was taken out: show it again).
func (a *Approvals) Exclude(ctx context.Context, shown Shown, rng readmodel.ExcludeRange) (changed bool, err error) {
	if _, err := human(ctx); err != nil {
		return false, err
	}
	es, ok := a.Store.(ApprovalEditStore)
	if a.Store == nil || !ok {
		return false, approval.ErrNotEditor
	}
	return es.ExcludeApprovalEntries(ctx, readmodel.ExcludeRequest{ID: shown.ID, Fingerprint: shown.Fingerprint,
		Before: shown.Before, Seqs: rng.Seqs, Range: rng.All, At: a.now()})
}
