// Package capability is what each place (gid.Place) can do with its tasks and projects
// (Issue #108): which fields they have, and which operations work there. The use cases
// read it to refuse what a place does not have, and the entry points show what it says
// (a key that is not offered, a field left out of a bulk change) instead of keeping their
// own lists. A place added later (GitHub, #104) is one more table here.
package capability

import (
	"slices"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// Kind is what the fields are of.
type Kind int

const (
	// Task: a task's fields.
	Task Kind = iota
	// Project: a project's fields.
	Project
)

// String names the kind as the errors do ("task", "project").
func (k Kind) String() string {
	if k == Project {
		return "project"
	}
	return "task"
}

// The fields of a task, as the MCP tools name them (and the errors list them).
const (
	FieldName             = "name"
	FieldNotes            = "notes"
	FieldCompleted        = "completed"
	FieldDueOn            = "due_on"
	FieldStartOn          = "start_on"
	FieldAssignee         = "assignee"
	FieldTags             = "tags"
	FieldFollowers        = "followers"
	FieldLiked            = "liked"
	FieldProjects         = "projects"
	FieldResourceSubtype  = "resource_subtype"
	FieldCustomType       = "custom_type"
	FieldCustomTypeStatus = "custom_type_status"
	FieldApprovalStatus   = "approval_status"
	FieldDependencies     = "dependencies"
	FieldDependents       = "dependents"
	FieldCustomFields     = "custom_fields"
)

// The fields of a project that are not a task's too.
const (
	FieldColor    = "color"
	FieldArchived = "archived"
	FieldOwner    = "owner"
	FieldMembers  = "members"
)

// Op is an operation that works in some places only.
type Op int

const (
	// OpSend: a write is queued in the outbox and sent to the place's service; a write to
	// a place without it stays on this computer.
	OpSend Op = iota
	// OpFetch: the place's service can be asked for the latest (a task's details, a
	// project's tasks, a search).
	OpFetch
	// OpGroupBy: a project's tasks can be grouped by its fields (a custom field, the
	// assignee).
	OpGroupBy
	// OpRestore: what is deleted is kept in a backup on this computer and can be put back
	// (the desk's activity); in a place without it, a delete is final once sent.
	OpRestore
	// OpEditKeepsFile: a task edited in an editor keeps its file until the change is
	// saved, so that nothing typed is lost when it cannot be (the desk's tasks).
	OpEditKeepsFile
	// OpCommentByActor: whose a comment there is goes by the entry point that wrote it (tui,
	// cli, mcp:<name>; desk.CanEditComment, desk.CanDeleteComment), not by the login;
	// elsewhere the logged-in user's own can be changed or deleted.
	OpCommentByActor
	// The features of the service that a place may lack: duplicating a task or project,
	// attachments, time tracking, status updates, a project's brief and overview, a
	// project's custom fields, templates, the sections of My Tasks, and a page on the web.
	OpDuplicate
	OpAttach
	OpTimeTracking
	OpStatusUpdate
	OpBrief
	OpProjectFields
	OpTemplates
	OpMyTasksSections
	OpWebPage
)

// asanaTaskFields are every field of a task, in the order the errors list them.
var asanaTaskFields = []string{
	FieldName, FieldNotes, FieldCompleted, FieldDueOn, FieldStartOn, FieldAssignee, FieldTags, FieldFollowers,
	FieldLiked, FieldProjects, FieldResourceSubtype, FieldCustomType, FieldCustomTypeStatus, FieldApprovalStatus,
	FieldDependencies, FieldDependents, FieldCustomFields,
}

// asanaProjectFields are every field of a project.
var asanaProjectFields = []string{
	FieldName, FieldNotes, FieldColor, FieldArchived, FieldOwner, FieldStartOn, FieldDueOn, FieldMembers,
}

// Table is what one place can do.
type Table struct {
	place         gid.Place
	task, project []string
	ops           []Op
}

// Of returns the table of place p. A place this version does not know (PlaceUnknown) has
// nothing: no field, no operation.
func Of(p gid.Place) Table {
	switch p {
	case gid.PlaceAsana:
		return Table{place: p, task: asanaTaskFields, project: asanaProjectFields, ops: []Op{OpSend, OpFetch, OpGroupBy, OpDuplicate, OpAttach, OpTimeTracking,
			OpStatusUpdate, OpBrief, OpProjectFields, OpTemplates, OpMyTasksSections, OpWebPage}}
	case gid.PlaceDesk:
		return Table{place: p, task: desk.TaskFields, project: desk.ProjectFields, ops: []Op{OpRestore, OpEditKeepsFile, OpCommentByActor}}
	case gid.PlaceGitHub:
		// A project item's fields can be changed, queued and sent to GitHub (#106; through
		// app.GitHubFields only, the rest stays read only). A project's items can be
		// grouped by its fields, and a project, an item have a page on the web (#105).
		return Table{place: p, task: []string{FieldCustomFields}, ops: []Op{OpSend, OpGroupBy, OpWebPage}}
	default:
		return Table{place: gid.PlaceUnknown}
	}
}

// Place is the place the table is of.
func (t Table) Place() gid.Place { return t.place }

// Fields are the fields of kind k the place has (a copy).
func (t Table) Fields(k Kind) []string {
	if k == Project {
		return slices.Clone(t.project)
	}
	return slices.Clone(t.task)
}

// Has reports whether the place has field of kind k.
func (t Table) Has(k Kind, field string) bool {
	if k == Project {
		return slices.Contains(t.project, field)
	}
	return slices.Contains(t.task, field)
}

// Unsupported returns the fields of given (in its order) that the place does not have for
// kind k; nil when it has them all.
func (t Table) Unsupported(k Kind, given ...string) []string {
	var out []string
	for _, f := range given {
		if !t.Has(k, f) {
			out = append(out, f)
		}
	}
	return out
}

// Can reports whether op works in the place.
func (t Table) Can(op Op) bool { return slices.Contains(t.ops, op) }
