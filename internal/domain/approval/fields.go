package approval

import (
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// The fields a person changes, adds or removes of an entry of an approval (Issue #294,
// openspec/changes/archive/2026-12-18-approval-edit-batch design-fields.md 2・6 章), by kind: as a person writes
// them (a doc field: the description is one field, notes, whatever its payload holds), and
// how (FieldType). Stage 4a has the entries of tasks, 4b those of projects, sections, tags,
// status updates, time and GitHub; the others are taken out only.

// FieldType is how a person writes a field (design-fields.md 3 章).
type FieldType string

// The types of the fields.
const (
	TypeText         FieldType = "text"          // a short text (a name)
	TypeLong         FieldType = "long"          // Markdown (a description, a comment)
	TypeDate         FieldType = "date"          // YYYY-MM-DD or none
	TypeBool         FieldType = "bool"          // true or false
	TypePerson       FieldType = "person"        // a member of the workspace
	TypeProject      FieldType = "project"       // a project of the workspace
	TypeSection      FieldType = "section"       // a section of the entry's project
	TypeTask         FieldType = "task"          // a task (a parent, a dependency, a place)
	TypeTag          FieldType = "tag"           // a tag of the workspace
	TypeSubtype      FieldType = "subtype"       // default_task, milestone, approval
	TypeApproval     FieldType = "approval"      // an approval status
	TypeCustomType   FieldType = "custom_type"   // a custom type of the task's projects
	TypeCustomStatus FieldType = "custom_status" // a status of the custom type
	TypeFieldValue   FieldType = "field"         // a custom field's value, as its type

	// Stage 4b (design-fields.md 2・3 章): the entries of projects, sections, tags, status
	// updates, time and GitHub.
	TypeColor       FieldType = "color"        // a project's or a tag's color
	TypeStatusType  FieldType = "status_type"  // on_track, at_risk, …
	TypeNumber      FieldType = "number"       // minutes of a time entry
	TypeMySection   FieldType = "my_section"   // a section of My Tasks
	TypeGitHubValue FieldType = "github_value" // a GitHub Projects field's value, as its type
	TypeRepo        FieldType = "repo"         // a GitHub repository ("owner/name")
)

// CustomFieldPrefix is the doc field of one custom field of a create (custom_fields.<gid>).
const CustomFieldPrefix = "custom_fields."

// MaxEntries is how many entries an approval holds at most, those a person added among
// them (design-fields.md 6.1).
const MaxEntries = 100

// taskDoc are the doc fields of a task's update, in the order they are listed.
var taskDoc = []string{"name", "notes", "due_on", "start_on", "completed", "liked", "assignee",
	"resource_subtype", "approval_status", "custom_type", "custom_type_status_option"}

// projectDoc are the doc fields of a project's update.
var projectDoc = []string{"notes", "owner", "start_on", "due_on", "color"}

// kindSpec is how a person changes the entries of a kind (Issue #387, openspec/changes/
// outbox-core design-edit.md 3 章).
type kindSpec struct {
	// doc are the doc fields changed (custom_fields.<gid> of a create aside).
	doc []string
	// optional are those of doc a person may add when it lacks them, or remove
	// (design-fields.md 1・6.1 章).
	optional []string
	// addOnly: the optional fields are added but not removed.
	addOnly bool
	// row: a person may add an entry of the kind (RowKinds, which has them in order).
	row bool
}

// kinds are the kinds of entry a person changes. One not here is taken out only.
var kinds = map[outbox.Kind]kindSpec{
	outbox.KindUpdateTask: {doc: taskDoc, optional: taskDoc},
	outbox.KindCreateTask: {
		doc:      append(slices.Clone(taskDoc), "project", "section", "parent"),
		optional: append(slices.Clone(taskDoc[1:]), "project", "section", "parent"),
	},
	outbox.KindMoveTask: {
		doc:      []string{"project", "section", "insert_before", "insert_after"},
		optional: []string{"insert_before", "insert_after"}, row: true,
	},
	outbox.KindSetParent: {
		doc:      []string{"parent", "insert_before", "insert_after"},
		optional: []string{"insert_before", "insert_after"}, row: true,
	},
	outbox.KindAddProject:       {doc: []string{"project", "section"}, optional: []string{"section"}, row: true},
	outbox.KindRemoveProject:    {doc: []string{"project"}, row: true},
	outbox.KindAddTag:           {doc: []string{"tag"}, row: true},
	outbox.KindRemoveTag:        {doc: []string{"tag"}, row: true},
	outbox.KindAddFollower:      {doc: []string{"user"}, row: true},
	outbox.KindRemoveFollower:   {doc: []string{"user"}, row: true},
	outbox.KindAddDependency:    {doc: []string{"dependency"}, row: true},
	outbox.KindRemoveDependency: {doc: []string{"dependency"}, row: true},
	outbox.KindSetCustomField:   {doc: []string{"value"}, row: true},
	outbox.KindAddComment:       {doc: []string{"text"}},
	outbox.KindUpdateStory:      {doc: []string{"text"}},

	outbox.KindCreateStatus:       {doc: []string{"title", "text", "status_type"}},
	outbox.KindUpdateProject:      {doc: projectDoc, optional: projectDoc},
	outbox.KindUpdateProjectBrief: {doc: []string{"title", "text"}},
	// (a section's position: one of them, the other goes; a create's none, at the end)
	outbox.KindCreateSection:    {doc: []string{"name", "before", "after"}, optional: []string{"before", "after"}},
	outbox.KindRenameSection:    {doc: []string{"name"}},
	outbox.KindInsertSection:    {doc: []string{"before", "after"}, optional: []string{"before", "after"}, addOnly: true},
	outbox.KindUpdateTag:        {doc: []string{"name", "color"}, optional: []string{"name", "color"}, addOnly: true},
	outbox.KindCreateEnumOption: {doc: []string{"name"}},
	outbox.KindMoveMySection:    {doc: []string{"section"}},
	outbox.KindAddTimeEntry:     {doc: []string{"duration_minutes", "entered_on"}},
	outbox.KindUpdateTimeEntry:  {doc: []string{"duration_minutes", "entered_on"}},

	outbox.KindGitHubSetField:    {doc: []string{"value"}},
	outbox.KindGitHubCreateDraft: {doc: []string{"title", "body"}},
	outbox.KindGitHubCreateIssue: {doc: []string{"title", "body", "repo"}, optional: []string{"body"}, addOnly: true},
	outbox.KindGitHubAddComment:  {doc: []string{"body"}}, // (never where it goes)
}

// RowKinds are the kinds of entry a person may add to an approval, in the order they are
// listed (design-fields.md 6.1): those with row in kinds.
var RowKinds = []outbox.Kind{outbox.KindAddTag, outbox.KindRemoveTag, outbox.KindAddFollower, outbox.KindRemoveFollower,
	outbox.KindAddProject, outbox.KindRemoveProject, outbox.KindAddDependency, outbox.KindRemoveDependency,
	outbox.KindSetCustomField, outbox.KindSetParent, outbox.KindMoveTask}

// notTask are the kinds of entry changed whose target is not a task (a project, a section,
// a tag, an option): no change of a task is added next to them.
var notTask = []outbox.Kind{outbox.KindCreateStatus, outbox.KindUpdateProject, outbox.KindUpdateProjectBrief,
	outbox.KindCreateSection, outbox.KindRenameSection, outbox.KindInsertSection, outbox.KindUpdateTag,
	outbox.KindCreateEnumOption}

// TargetIsTask reports whether an entry of kind k is about a task (an Asana task: the
// changes a person adds are of it).
func TargetIsTask(k outbox.Kind) bool {
	return !slices.Contains(notTask, k) && !strings.HasPrefix(string(k), "github.")
}

// HasField reports whether an entry of kind k may have doc field f, whatever it holds now
// (DocFields: those it holds): one of its kind's, or a custom field of a create.
func HasField(k outbox.Kind, f string) bool {
	if g, ok := strings.CutPrefix(f, CustomFieldPrefix); ok {
		return k == outbox.KindCreateTask && g != ""
	}
	return slices.Contains(kinds[k].doc, f)
}

// TypeOf is the type of doc field f of an entry of kind k. (One its kind does not have,
// see HasField, is a text.)
func TypeOf(k outbox.Kind, f string) FieldType {
	switch {
	case k == outbox.KindGitHubSetField && f == "value":
		return TypeGitHubValue
	case k == outbox.KindMoveMySection && f == "section":
		return TypeMySection
	case (k == outbox.KindCreateSection || k == outbox.KindInsertSection) && (f == "before" || f == "after"):
		return TypeSection
	case strings.HasPrefix(f, CustomFieldPrefix), f == "value":
		return TypeFieldValue
	}
	switch f {
	case "name", "title":
		return TypeText
	case "notes", "text", "body":
		return TypeLong
	case "due_on", "start_on", "entered_on":
		return TypeDate
	case "completed", "liked":
		return TypeBool
	case "assignee", "user", "owner":
		return TypePerson
	case "color":
		return TypeColor
	case "status_type":
		return TypeStatusType
	case "duration_minutes":
		return TypeNumber
	case "repo":
		return TypeRepo
	case "project":
		return TypeProject
	case "section":
		return TypeSection
	case "parent", "dependency", "insert_before", "insert_after":
		return TypeTask
	case "tag":
		return TypeTag
	case "resource_subtype":
		return TypeSubtype
	case "approval_status":
		return TypeApproval
	case "custom_type":
		return TypeCustomType
	case "custom_type_status_option":
		return TypeCustomStatus
	}
	return TypeText
}

// PayloadKeys are the keys of the payload doc field f is written to: the description's
// plain and rich text, a comment's, the custom fields of a create (one map).
func PayloadKeys(f string) []string {
	switch {
	case f == "notes":
		return []string{"notes", "html_notes"}
	case f == "text":
		return []string{"text", "html_text"}
	case strings.HasPrefix(f, CustomFieldPrefix):
		return []string{"custom_fields"}
	}
	return []string{f}
}

// has reports whether payload p holds doc field f (a custom field of a create: in its map).
func has(p map[string]any, f string) bool {
	if g, ok := strings.CutPrefix(f, CustomFieldPrefix); ok {
		m, _ := p["custom_fields"].(map[string]any)
		_, ok := m[g]
		return ok
	}
	for _, k := range PayloadKeys(f) {
		if _, ok := p[k]; ok {
			return true
		}
	}
	return false
}

// appends reports whether a set_custom_field entry appends to a text (its texts are not
// changed here: it is taken out only).
func appends(op outbox.Op) bool {
	switch a := op.Payload["append"].(type) {
	case nil:
		return false
	case []any:
		return len(a) > 0
	case []string:
		return len(a) > 0
	}
	return true
}

// DocFields are the doc fields entry op holds, in order (a create's custom fields last,
// by gid): what a person changes. None for a kind not changed.
func DocFields(op outbox.Op) []string {
	if op.Kind == outbox.KindSetCustomField && appends(op) {
		return nil
	}
	var out []string
	for _, f := range kinds[op.Kind].doc {
		if has(op.Payload, f) {
			out = append(out, f)
		}
	}
	if op.Kind == outbox.KindCreateTask {
		m, _ := op.Payload["custom_fields"].(map[string]any)
		keys := make([]string, 0, len(m))
		for g := range m {
			keys = append(keys, CustomFieldPrefix+g)
		}
		slices.Sort(keys)
		out = append(out, keys...)
	}
	return out
}

// AddableFields are the doc fields a person may add to entry op (its kind's it lacks; a
// create's custom field is added as custom_fields.<gid>, not listed here).
func AddableFields(op outbox.Op) []string {
	var out []string
	for _, f := range kinds[op.Kind].optional {
		if !has(op.Payload, f) {
			out = append(out, f)
		}
	}
	return out
}

// Removable reports whether a person may remove doc field f of entry op (not send it).
func Removable(op outbox.Op, f string) bool {
	if op.Kind == outbox.KindCreateTask && strings.HasPrefix(f, CustomFieldPrefix) {
		return has(op.Payload, f)
	}
	s := kinds[op.Kind]
	return !s.addOnly && slices.Contains(s.optional, f) && has(op.Payload, f)
}

// EditableFields are the payload keys of entry op a person may change (those of its doc
// fields it holds).
func EditableFields(op outbox.Op) []string {
	var out []string
	for _, f := range DocFields(op) {
		for _, k := range PayloadKeys(f) {
			if _, ok := op.Payload[k]; ok && !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// Editable reports whether entry op may be changed: of a kind whose fields are, holding
// one of them or able to take one, and not maybe sent.
func Editable(op outbox.Op) bool {
	return (len(DocFields(op)) > 0 || len(AddableFields(op)) > 0) && !MaybeSent(op)
}

// OneField is the doc field an unsent change of the user's own (op) changes, when it is one a
// person may write another value of before it is sent (Issue #326): a task's name, assignee
// or date alone, a custom field (not a text appended to it), a comment's text, or a field of
// GitHub's project. false: the change is dropped and made again instead.
func OneField(op outbox.Op) (string, bool) {
	fields := DocFields(op)
	if len(fields) != 1 {
		return "", false
	}
	f := fields[0]
	switch op.Kind {
	case outbox.KindSetCustomField, outbox.KindGitHubSetField, outbox.KindAddComment, outbox.KindUpdateStory:
		return f, true
	case outbox.KindUpdateTask:
		if !slices.Contains([]string{"name", "assignee", "due_on", "start_on"}, f) {
			return "", false
		}
		for k := range op.Payload { // (nothing else goes with it)
			if k != f && k != f+"_name" {
				return "", false
			}
		}
		return f, true
	}
	return "", false
}

// allowedKey reports whether payload key k may be written to entry op (a key of one of its
// kind's doc fields, held or to add).
func allowedKey(op outbox.Op, k string) bool {
	if op.Kind == outbox.KindSetCustomField && appends(op) {
		return false
	}
	if op.Kind == outbox.KindCreateTask && k == "custom_fields" {
		return true
	}
	for _, f := range kinds[op.Kind].doc {
		if slices.Contains(PayloadKeys(f), k) {
			return true
		}
	}
	return false
}

// CheckEdit checks that set (payload key → new value) changes only fields of entry op a
// person may change or add, and remove only fields it holds and may remove (payload keys):
// the first error found, else nil.
func CheckEdit(op outbox.Op, set map[string]any, remove ...string) error {
	if MaybeSent(op) {
		return &MaybeSentError{Seq: op.ApprovalSeq}
	}
	if !Editable(op) {
		return &NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind)}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !allowedKey(op, k) {
			return &NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: k}
		}
	}
	for _, k := range remove {
		f := FieldKey(k)
		if !Removable(op, f) {
			return &NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: k}
		}
	}
	return nil
}

var (
	tReselect = i18n.New("[%d] の %s を選び直してください (前の値はもう使えません)",
		"choose the %[2]s of [%[1]d] again (the value it has can no longer be used)")
	tNothingLeft = i18n.New("[%d] に送る欄が残りません。外す (x) ことはできます",
		"[%d] would have no field left to send; take it out (x) instead")
	tTooMany       = i18n.New("1 つの承認待ちは %d 行までです", "an approval holds up to %d entries")
	tNotOfApproval = i18n.New("%s はこの承認待ちの変えるタスクではありません",
		"%s is not a task this approval changes")
	tRowKind = i18n.New("%s の行は足せません", "an entry %s cannot be added")
)

// ReselectError is a change after which fields Fields of entry Seq no longer go with the
// others (a section of the project before, a status of another custom type, design-fields.md
// 3.1): the person chooses them again, or removes them.
type ReselectError struct {
	Seq    int
	Fields []string
}

func (e *ReselectError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *ReselectError) Localize(l i18n.Lang) string {
	return tReselect.F(l, e.Seq, strings.Join(e.Fields, ", "))
}

// NothingLeftError: removing fields would leave entry Seq with nothing to send.
type NothingLeftError struct{ Seq int }

func (e *NothingLeftError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NothingLeftError) Localize(l i18n.Lang) string { return tNothingLeft.F(l, e.Seq) }

// ErrTooMany: an addition past MaxEntries.
var ErrTooMany = i18n.Errorf(tTooMany, MaxEntries)

// NotOfApprovalError: an entry added for a task the approval does not change (Target).
type NotOfApprovalError struct{ Target string }

func (e *NotOfApprovalError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NotOfApprovalError) Localize(l i18n.Lang) string { return tNotOfApproval.F(l, e.Target) }

// RowKindError: an entry of a kind a person does not add (Kind).
type RowKindError struct{ Kind string }

func (e *RowKindError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *RowKindError) Localize(l i18n.Lang) string { return tRowKind.F(l, e.Kind) }
