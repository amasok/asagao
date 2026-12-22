package readmodel

// The ops of a row of asana_changes (Issue #279, design-asana.md 3 章).
const (
	AsanaChangeTaskAdded    = "task_added"
	AsanaChangeTaskChanged  = "task_changed"
	AsanaChangeTaskRemoved  = "task_removed"
	AsanaChangeWriteDropped = "write_dropped"
)

// The names of what changed (AsanaChange.Changed), in the order they are listed.
const (
	ChangedName            = "name"
	ChangedNotes           = "notes"
	ChangedCompleted       = "completed"
	ChangedAssignee        = "assignee"
	ChangedDue             = "due"
	ChangedStartOn         = "start_on"
	ChangedResourceSubtype = "resource_subtype"
	ChangedParent          = "parent"
	ChangedProjects        = "projects"
	ChangedTags            = "tags"
	ChangedCustomFields    = "custom_fields"
	// ChangedOther: only Asana's modified_at moved (a comment, an attachment, ...).
	ChangedOther = "other"
)

// AsanaChange is a row of asana_changes: a change a sync found to one of my Asana tasks or
// to anyone's listed in a local project by reference (Issue #319), or an Asana write
// dropped. It holds no string that came from Asana but gids and times.
type AsanaChange struct {
	ID          int64
	At          string
	Op          string
	TaskGID     string
	ProjectGIDs []string
	// LocalProjectGIDs are the local projects (desk:) listing the task, or one above it, by
	// reference when the row was written, sorted; nil for none. A row of a task not
	// assigned to me always has some.
	LocalProjectGIDs []string
	Changed          []string
	ModifiedAt       string
	Place            string
	WriteKind        string
	DiscardID        int64
}

// AsanaChangesPage is a read of the rows after an id (store.AsanaChangesAfter): Rows
// oldest first, HasMore when more follow, MaxID the newest id ever given (0: none),
// Dropped the newest id no longer kept: a reader that read up to after < Dropped lost rows.
type AsanaChangesPage struct {
	Rows    []AsanaChange
	HasMore bool
	MaxID   int64
	Dropped int64
}
