package app

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A person changes an approval before approving it (Issue #294, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-edit.md 3 章), from a human entry point (the TUI): Edit
// changes the values of one entry as the person wrote them (EditDoc), Exclude takes
// entries out with what goes with them (ExcludeClosure says what that is first). Both are
// done only while the approval holds what was shown (Shown); then its fingerprint
// changes, and it is shown again to be approved.

// ApprovalEditStore is the store's part of changing an approval.
type ApprovalEditStore interface {
	EditApprovalEntry(ctx context.Context, r readmodel.EditRequest) (changed bool, err error)
	ExcludeApprovalEntries(ctx context.Context, r readmodel.ExcludeRequest) (changed bool, err error)
	ApprovalExcludeRange(ctx context.Context, id string, seqs []int) (readmodel.ExcludeRange, error)
	AddApprovalRows(ctx context.Context, r readmodel.AddRowsRequest) (changed bool, err error)
	RestoreApprovalEntries(ctx context.Context, r readmodel.RestoreRequest) (changed bool, err error)
	ApprovalEditOptions(ctx context.Context, q readmodel.EditOptionsQuery) ([]readmodel.EditOption, error)
	ResolveUser(ctx context.Context, arg string) (string, error)
	ParseCustomFieldValue(ctx context.Context, fieldGID string, input any, now time.Time) (any, error)
	GitHubFieldDef(ctx context.Context, projectID, field string) (ghmodel.ProjectField, error)
	ApplyApprovalEdits(ctx context.Context, b readmodel.EditBatch) (readmodel.EditBatchResult, error)
}

// EditDoc is an entry's fields as a person reads and writes them (approval.DocFields:
// name, notes and text as Markdown, due_on and start_on as dates, completed as true or
// false), by field.
type EditDoc map[string]string

var (
	tEditTextEmpty = i18n.New("本文を空にはできません", "the text cannot be empty")
	tEditBadDate   = i18n.New("%s の日付が正しくありません: %s", "the date of %s is not valid: %s")
	tEditBadBool   = i18n.New("completed は true か false です: %s", "completed is true or false: %s")
	tEditNoText    = i18n.New("承認の書き換えに使う文の変換がありません", "no text conversion to change an approval with")
	tEditNeedValue = i18n.New("%s を選んでください (送らないなら、その欄を消してください)", "choose the %s (or remove it)")
	tEditBadChoice = i18n.New("%s に %s は使えません", "%[2]s cannot be the %[1]s")
)

// Edit changes entry seq of approval shown.ID, by the human entry point of ctx: the fields
// of after that are not as before (what the person was shown, field by field) are checked
// as the writes check them and replace those of its payload (a description or a text
// written as Markdown again: only the fields changed, never the others, so that a field
// not touched stays byte for byte what the agent wrote). changed: what it holds changed
// since it was shown (nothing was written: show it again).
func (a *Approvals) Edit(ctx context.Context, shown Shown, seq int, before, after EditDoc) (changed bool, err error) {
	return a.EditEntry(ctx, shown, EntryChange{Seq: seq, Before: before, After: after})
}

// EntryChange is a person's change of entry Seq of an approval (design-fields.md 5・6
// 章): its doc fields as shown (Before) and as written (After: a field it lacks is added),
// those not to send (Remove) and those back at the agent's value (Revert: a field a person
// added goes).
type EntryChange struct {
	Seq            int
	Before, After  EditDoc
	Remove, Revert []string
}

// editEntry finds entry seq of approval id, with what a person changed of it.
func (a *Approvals) editEntry(ctx context.Context, id string, seq int) (ApprovalEditStore, outbox.Op, approval.Edits, error) {
	if _, err := human(ctx); err != nil {
		return nil, outbox.Op{}, approval.Edits{}, err
	}
	es, ok := a.Store.(ApprovalEditStore)
	if a.Store == nil || !ok {
		return nil, outbox.Op{}, approval.Edits{}, approval.ErrNotEditor
	}
	rec, err := a.Store.GetApprovalRecord(ctx, id)
	if err != nil {
		return nil, outbox.Op{}, approval.Edits{}, err
	}
	i := slices.IndexFunc(rec.Ops, func(op outbox.Op) bool { return op.ApprovalSeq == seq })
	if seq != 0 && i < 0 {
		return nil, outbox.Op{}, approval.Edits{}, &approval.NoEntryError{Seq: seq}
	}
	var op outbox.Op
	if i >= 0 {
		op = rec.Ops[i]
	}
	return es, op, rec.Edits, nil
}

// EditEntry changes entry ch.Seq of approval shown.ID, by the human entry point of ctx:
// the doc fields of ch.After that are not as ch.Before, read as their type takes them
// (EditDoc), those of ch.Remove taken out of what it sends, those of ch.Revert back at the
// agent's values; the store checks the values against the cache. changed: what it holds
// changed since it was shown (nothing was written: show it again).
func (a *Approvals) EditEntry(ctx context.Context, shown Shown, ch EntryChange) (changed bool, err error) {
	es, op, edits, err := a.editEntry(ctx, shown.ID, ch.Seq)
	if err != nil {
		return false, err
	}
	req, err := a.entryRequest(ctx, es, op, edits, ch)
	if err != nil || req == nil {
		return false, err
	}
	req.ID, req.Fingerprint, req.Before = shown.ID, shown.Fingerprint, shown.Before
	return es.EditApprovalEntry(ctx, *req)
}

// entryRequest is the store's request of a person's change ch of entry op (with what
// people changed of its approval before, edits): each value read as its type takes it.
// nil: nothing changes.
func (a *Approvals) entryRequest(ctx context.Context, es ApprovalEditStore, op outbox.Op, edits approval.Edits, ch EntryChange) (*readmodel.EditRequest, error) {
	set := map[string]any{}
	var remove []string
	cf := map[string]any{}
	fields := approval.DocFields(op)
	agent := edits.Entries[strconv.Itoa(ch.Seq)]
	for _, f := range ch.Revert {
		if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok { // one field of a create's map
			was, _ := agent.AgentAfter["custom_fields"].(map[string]any)
			v, had := was[g]
			if slices.Contains(agent.Added, "custom_fields") || !had {
				cf[g] = nil
				continue
			}
			if m, ok := v.(map[string]any); ok { // (a date field's, as Asana takes it)
				v = m["date"]
			}
			val, err := es.ParseCustomFieldValue(ctx, g, v, a.now())
			if err != nil {
				return nil, err
			}
			cf[g] = val
			continue
		}
		for _, k := range approval.PayloadKeys(f) {
			v, had := agent.AgentAfter[k]
			switch {
			case slices.Contains(agent.Added, k):
				remove = append(remove, k)
			case had:
				set[k] = v
			}
		}
	}
	for _, f := range slices.Sorted(maps.Keys(ch.After)) {
		v := ch.After[f]
		if slices.Contains(ch.Revert, f) || slices.Contains(ch.Remove, f) {
			continue
		}
		if old, shownField := ch.Before[f]; shownField && v == old {
			continue
		}
		if !slices.Contains(fields, f) && !slices.Contains(approval.AddableFields(op), f) &&
			!(op.Kind == outbox.KindCreateTask && strings.HasPrefix(f, approval.CustomFieldPrefix)) {
			return nil, &approval.NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: f}
		}
		if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok {
			val, err := a.fieldValue(ctx, es, g, v)
			if err != nil {
				return nil, err
			}
			cf[g] = val
			continue
		}
		if err := a.editField(ctx, es, op, f, v, set); err != nil {
			return nil, err
		}
	}
	for _, f := range ch.Remove {
		if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok {
			cf[g] = nil
			continue
		}
		for _, k := range approval.PayloadKeys(f) {
			if _, ok := op.Payload[k]; ok {
				remove = append(remove, k)
			}
		}
	}
	if len(cf) > 0 {
		set["custom_fields"] = cf
	}
	if len(set) == 0 && len(remove) == 0 {
		return nil, nil
	}
	return &readmodel.EditRequest{Seq: ch.Seq, Set: set, Remove: remove, At: a.now()}, nil
}

// fieldValue reads v, written for custom field g, as the field's type takes it (the stored
// form; nil: none).
func (a *Approvals) fieldValue(ctx context.Context, es ApprovalEditStore, g, v string) (any, error) {
	return es.ParseCustomFieldValue(ctx, g, strings.TrimSpace(v), a.now())
}

// RowInput is an entry a person adds (design-fields.md 6 章): of Kind, for task Target,
// with its doc fields as written (Doc: tag, user, project and section, dependency, parent
// and its place, field and value).
type RowInput struct {
	Kind   outbox.Kind
	Target string
	Doc    EditDoc
}

// AddRows adds entries rows to approval shown.ID, by the human entry point of ctx: each
// value read as its type takes it, the store checking them against the cache. changed:
// what it holds changed since it was shown.
func (a *Approvals) AddRows(ctx context.Context, shown Shown, rows []RowInput) (changed bool, err error) {
	es, _, _, err := a.editEntry(ctx, shown.ID, 0)
	if err != nil {
		return false, err
	}
	out, err := a.rowRequests(ctx, es, rows)
	if err != nil {
		return false, err
	}
	return es.AddApprovalRows(ctx, readmodel.AddRowsRequest{ID: shown.ID, Fingerprint: shown.Fingerprint,
		Before: shown.Before, Rows: out, At: a.now()})
}

// rowRequests are the store's entries of rows a person adds: each value read as its type
// takes it. A field its kind does not have is an approval.NotEditableError; one left empty
// is not in the entry (but a parent, none, and a custom field's value, cleared).
func (a *Approvals) rowRequests(ctx context.Context, es ApprovalEditStore, rows []RowInput) ([]readmodel.AddRow, error) {
	var out []readmodel.AddRow
	for _, r := range rows {
		if !slices.Contains(approval.RowKinds, r.Kind) {
			return nil, &approval.RowKindError{Kind: string(r.Kind)}
		}
		p := map[string]any{}
		op := outbox.Op{Kind: r.Kind}
		if r.Kind == outbox.KindSetCustomField { // which one: "value" is read as it takes it
			if err := outbox.SetPayload(&op, outbox.SetCustomField{Field: strings.TrimSpace(r.Doc["field"])}); err != nil {
				return nil, err
			}
		}
		for _, f := range slices.Sorted(maps.Keys(r.Doc)) {
			v := strings.TrimSpace(r.Doc[f])
			if f == "field" && r.Kind == outbox.KindSetCustomField {
				p["field"] = v
				continue
			}
			if !approval.HasField(r.Kind, f) {
				return nil, &approval.NotEditableError{Kind: string(r.Kind), Field: f}
			}
			if v == "" && f != "parent" && f != "value" {
				continue
			}
			if err := a.editField(ctx, es, op, f, v, p); err != nil {
				return nil, err
			}
		}
		out = append(out, readmodel.AddRow{Kind: string(r.Kind), Target: r.Target, Fields: p})
	}
	return out, nil
}

// Restore puts back the entries of approval shown.ID taken out at step (one taking out:
// they come back together), by the human entry point of ctx. changed: what it holds
// changed since it was shown.
func (a *Approvals) Restore(ctx context.Context, shown Shown, step int) (changed bool, err error) {
	es, _, _, err := a.editEntry(ctx, shown.ID, 0)
	if err != nil {
		return false, err
	}
	return es.RestoreApprovalEntries(ctx, readmodel.RestoreRequest{ID: shown.ID, Fingerprint: shown.Fingerprint,
		Before: shown.Before, Step: step, At: a.now()})
}

// EditOptions are the values a person may choose for a field of an approval's entry (q),
// from the cache, for the human entry point of ctx.
func (a *Approvals) EditOptions(ctx context.Context, q readmodel.EditOptionsQuery) ([]readmodel.EditOption, error) {
	es, _, _, err := a.editEntry(ctx, q.ID, 0)
	if err != nil {
		return nil, err
	}
	opts, err := es.ApprovalEditOptions(ctx, q)
	if err != nil || approval.FieldType(q.Type) != approval.TypeRepo {
		return opts, err
	}
	watched := a.GitHub.Repos() // (only the repositories a send may go to)
	return slices.DeleteFunc(opts, func(o readmodel.EditOption) bool { return !slices.Contains(watched, o.GID) }), nil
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
