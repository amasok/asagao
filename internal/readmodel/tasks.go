package readmodel

import (
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// PRFieldMismatch is what only one side has of a task's linked pull requests and its PR
// field (Issue #167): their URLs, built by asagao. MoreLinked is how many more only
// linked ones there are than OnlyLinked lists.
type PRFieldMismatch struct {
	Field       string   `json:"field"`
	OnlyLinked  []string `json:"only_linked,omitempty"`
	OnlyInField []string `json:"only_in_field,omitempty"`
	MoreLinked  int      `json:"more_linked,omitempty"`
}

// PRFieldValue is a task's PR field as the store reads it: the field's name (the first
// one's, in the task's order of fields, when several match) and its value (theirs joined
// by line breaks). Cut: a value was longer than the store reads of it.
type PRFieldValue struct {
	Field string
	Text  string
	Cut   bool
}

type MembershipView struct {
	ProjectGID  string `json:"project_gid"`
	ProjectName string `json:"project_name"`
	SectionGID  string `json:"section_gid,omitempty"`
	SectionName string `json:"section_name,omitempty"`
	// OrderUnknown: the task's place in the section is not known yet (made or moved
	// elsewhere since its order was read; Issue #330). Not in the JSON: the CLI's and MCP's
	// output stay the same.
	OrderUnknown bool `json:"-"`
}

type TaskSummary struct {
	GID             string           `json:"gid"`
	Name            string           `json:"name"`
	ResourceSubtype string           `json:"resource_subtype"`
	Completed       bool             `json:"completed"`
	CompletedAt     string           `json:"completed_at,omitempty"`
	DueOn           string           `json:"due_on,omitempty"`
	DueAt           string           `json:"due_at,omitempty"`
	StartOn         string           `json:"start_on,omitempty"`
	Assignee        *UserRef         `json:"assignee"`
	Memberships     []MembershipView `json:"memberships"`
	Tags            []string         `json:"tags"`
	// TagColors[i] is the Asana color name of Tags[i] ("" for none; Issue #268). Not in
	// the JSON: the CLI's and MCP's output stay the same. May be shorter than Tags when
	// the summary is made elsewhere: the missing ones have no color.
	TagColors  []string `json:"-"`
	ParentGID  string   `json:"parent_gid,omitempty"`
	ParentName string   `json:"parent_name,omitempty"`
	// Ancestors are the task's parents in the cache, the root first and the parent last
	// (#168); nil for a task with no parent, or whose parent is not in the cache.
	// AncestorsPartial: the chain stops before the root (a parent not in the cache, a
	// loop, or deeper than MaxAncestors).
	Ancestors        []TaskRef `json:"ancestors,omitempty"`
	AncestorsPartial bool      `json:"ancestors_partial,omitempty"`
	NumSubtasks      int       `json:"num_subtasks"`
	PermalinkURL     string    `json:"permalink_url"`
	ModifiedAt       string    `json:"modified_at"`
	// Pending is true while local changes to this task have not been sent to Asana.
	Pending bool `json:"pending"`
	// AwaitingApproval is true while an agent's change to this task waits for the user's
	// approval (Issue #246); such a change is not Pending.
	AwaitingApproval bool `json:"awaiting_approval,omitempty"`
	Liked            bool `json:"liked"`
	NumLikes         int  `json:"num_likes"`
	// ApprovalStatus of an approval task: pending, approved, rejected or changes_requested.
	ApprovalStatus string `json:"approval_status,omitempty"`
	// CustomType and CustomTypeStatus are the custom task type and its status of a task
	// whose ResourceSubtype is "custom" (#59); nil for the other tasks, or when not known.
	CustomType       *CustomTypeRef        `json:"custom_type,omitempty"`
	CustomTypeStatus *CustomTypeStatusView `json:"custom_type_status,omitempty"`
	// MySection is the section of My Tasks the task is in (tasks assigned to me; nil when
	// unknown).
	MySection *SectionView `json:"my_section,omitempty"`
	// OpenDependencies is how many incomplete tasks this task waits for.
	OpenDependencies int `json:"open_dependencies,omitempty"`
	// OpenDependents is, for a local-only task (Issue #296), how many incomplete
	// local-only tasks not sent wait on it; WaitingAgents how many of them are an agent's
	// (assignee agent).
	OpenDependents int `json:"open_dependents,omitempty"`
	WaitingAgents  int `json:"waiting_agents,omitempty"`
	// CustomFields: in lists, the fields that have a value; in a task's detail, every field
	// of the task (and of its projects), with the choices of enum fields.
	CustomFields []CustomFieldView `json:"custom_fields,omitempty"`
	// PRFieldMismatch is where the task's linked pull requests and its PR field differ
	// (Issue #167); nil when they do not, or are not compared. Set by the reads that show
	// it (app.Query.FillPRFieldMismatch), not by the store.
	PRFieldMismatch *PRFieldMismatch `json:"pr_field_mismatch,omitempty"`
	// Place is where the task is (Issue #107): Asana's (the zero value), or a local-only
	// (desk:) task, kept on this computer and never sent to Asana (Issue #99). It is
	// written in JSON as the "local_only" flag the views have always had (gid.Place).
	// CreatedBy and ChangedBy are the front end that wrote it ("tui", "cli", "cli:agent",
	// "mcp:<client>"), ChangedAt when it last changed (RFC 3339); they are set for
	// local-only tasks only.
	Place     gid.Place `json:"local_only,omitzero"`
	CreatedBy string    `json:"created_by,omitempty"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt string    `json:"changed_at,omitempty"`
	// LocalAssignee is who does a local-only task (Issue #296): "me" (the user) or
	// "agent"; "" when not decided, and for the other tasks (their Assignee is a person).
	// LocalAssigneeBy is the writer who decided it, LocalAssigneeAt when.
	LocalAssignee   string `json:"local_assignee,omitempty"`
	LocalAssigneeBy string `json:"local_assignee_by,omitempty"`
	LocalAssigneeAt string `json:"local_assignee_at,omitempty"`
	// SendingTo is, for a local-only task being sent to Asana, the Asana task it is queued
	// as (a "local:" gid until the sync creates it), or, being sent to GitHub, the item it
	// is queued as ("gh:new:…"); "" otherwise.
	SendingTo string `json:"sending_to,omitempty"`
	// MaybeInAsana: a local-only task whose earlier send came back without knowing whether
	// Asana made it; the next sync looks for it there, and it cannot be sent until then.
	MaybeInAsana bool `json:"maybe_in_asana,omitempty"`
	// MaybeOnGitHub: the same, of a send to GitHub; sending it again to the same project
	// (or repository) looks for it there first (Issue #106).
	MaybeOnGitHub bool `json:"maybe_on_github,omitempty"`
	// PlacedInAsana: a local-only task placed in an Asana project, or under an Asana task
	// (Issue #151): it can have the custom fields of where it is (段 3).
	PlacedInAsana bool `json:"placed_in_asana,omitempty"`
	// ProjectName is, for a local-only subtask, the local-only project it is in (its
	// parent's): its Memberships are empty, as an Asana subtask's are. "" otherwise.
	ProjectName string `json:"project_name,omitempty"`
	// Linked: an Asana task listed in a local project by reference (Issue #313, design.md
	// 3.3), in a list of that local project; Link is where in it. Missing: the task is not
	// in the cache (deleted in Asana, no access, not fetched): only its GID, its name as
	// last seen and Link are set.
	Linked  bool      `json:"linked,omitempty"`
	Link    *TaskLink `json:"link,omitempty"`
	Missing bool      `json:"missing,omitempty"`
	// GitHub is, for an item of a GitHub Project (Place gid.PlaceGitHub, Issue #105), what
	// the Asana fields do not hold; nil for the other tasks.
	GitHub *GitHubItem `json:"github,omitempty"`
	// AwaitingReply: the task's local conversation awaits the user's reply (Issue #282):
	// an agent's comment (AwaitingReplyBy, at AwaitingReplyAt) has no reply after it. Set
	// by the reads that show it (app.Query), not by the store's lists.
	AwaitingReply   bool   `json:"awaiting_reply,omitempty"`
	AwaitingReplyAt string `json:"awaiting_reply_at,omitempty"`
	AwaitingReplyBy string `json:"awaiting_reply_by,omitempty"`
	// LocalComments is how many comments the local conversation of a task awaiting a reply
	// has (only the TUI shows it).
	LocalComments int `json:"-"`
}

type StoryView struct {
	GID             string   `json:"gid"`
	Type            string   `json:"type"`
	ResourceSubtype string   `json:"resource_subtype"`
	Text            string   `json:"text"`
	CreatedBy       *UserRef `json:"created_by"`
	CreatedAt       string   `json:"created_at"`
	Pending         bool     `json:"pending"`
	// HTMLText is the comment as Asana rich text (empty for comments posted offline).
	HTMLText string `json:"html_text,omitempty"`
	// Reactions are the emoji reactions on the comment, as Asana last returned them.
	Reactions []Reaction `json:"reactions,omitempty"`
	// SourceBy is, on a local-only task's comment copied from Asana, who wrote the Asana
	// comment: the name at the start of Text, which Redactor replaces (Issue #183).
	SourceBy string `json:"-"`
}

// Reaction is one emoji's reactions on a comment (Asana's reaction_summary item).
type Reaction = model.Reaction

// TaskNote is a task's description (plain text; Markdown for a local-only task) and when
// its details were last fetched ("" if never, and for a local-only task), as the material
// of a question to an agent reads them for many tasks at once (Issue #262).
type TaskNote struct {
	Notes            string
	DetailsFetchedAt string
}

type TaskDetail struct {
	TaskSummary
	Notes string `json:"notes"`
	// HTMLNotes is the description as Asana rich text (HTML subset); empty if unknown.
	HTMLNotes   string           `json:"html_notes,omitempty"`
	CreatedAt   string           `json:"created_at"`
	Parent      *TaskRef         `json:"parent"`
	Subtasks    []TaskSummary    `json:"subtasks"`
	Stories     []StoryView      `json:"stories"`
	Attachments []AttachmentView `json:"attachments"`
	Followers   []UserRef        `json:"followers"`
	// CustomTypes are the custom task types the task's projects offer (#59), to choose its
	// type and status from.
	CustomTypes []CustomTypeView `json:"custom_types,omitempty"`
	// Dependencies are the tasks this task waits for; Dependents the tasks waiting for it.
	Dependencies []DependencyView `json:"dependencies"`
	Dependents   []DependencyView `json:"dependents"`
	// DetailsFetchedAt is when subtasks/stories were last fetched; empty if never.
	DetailsFetchedAt string `json:"details_fetched_at,omitempty"`
	// DetachedFields are a local-only task's local values of custom fields it can no longer
	// have (Issue #151 段 3): the field left its project or Asana task, its definition is
	// gone or changed type. Shown as written; they can only be cleared, never sent.
	DetachedFields []CustomFieldView `json:"detached_fields,omitempty"`
	// AwaitingFields are the fields an entry awaiting approval changes (Issue #246), by
	// AwaitingKey: what the screens mark, and what a human edit of one starts from.
	AwaitingFields map[string]AwaitingField `json:"-"`
	// LocalProjects are the local projects an Asana task is listed in by reference (Issue
	// #313, design.md 3.3), on this computer only; empty for the others.
	LocalProjects []LocalProjectRef `json:"local_projects,omitempty"`
}

// TaskLink is where an Asana task listed in a local project by reference is (Issue #313):
// the local project and its section (desk: gids).
type TaskLink struct {
	ProjectGID  string `json:"project_gid"`
	SectionGID  string `json:"section_gid"`
	SectionName string `json:"section_name"`
}

// LocalProjectRef is a local project an Asana task is listed in (Issue #313), and the
// section of it.
type LocalProjectRef struct {
	GID         string `json:"gid"`
	Name        string `json:"name"`
	SectionGID  string `json:"section_gid"`
	SectionName string `json:"section_name"`
}

// DeskLinkRow is a row of desk_links (Issue #313): Asana task TaskGID listed in local
// project ProjectGID's section SectionGID (named SectionName), at Position; Name is the
// task's name (the cache's, else as last seen). Missing: the task is not in the cache.
type DeskLinkRow struct {
	TaskGID     string `json:"task_gid"`
	ProjectGID  string `json:"project_gid"`
	SectionGID  string `json:"section_gid"`
	SectionName string `json:"section_name"`
	Position    int    `json:"position"`
	Name        string `json:"name"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	Missing     bool   `json:"missing,omitempty"`
	// AsanaProjects is the task's Asana projects as last seen (desk_links.asana_projects):
	// only what a delete keeps of the reference has it (to sync them again when it is put
	// back, design.md 7・8 章).
	AsanaProjects []string `json:"asana_projects,omitempty"`
}

// LinkPlace is where to list an Asana task (Issue #313): a local project, and its section
// ("": the first one for a new reference; an existing one stays).
type LinkPlace struct{ ProjectGID, SectionGID string }

// DeskLinkResult is what a listing of Asana tasks in a local project did (Issue #313):
// the tasks listed or moved to the section (Linked), and those already there (Unchanged).
type DeskLinkResult struct {
	ProjectGID  string
	ProjectName string
	SectionGID  string
	SectionName string
	Linked      []string
	Moved       []string
	Unchanged   []string
}

type TaskRef struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// SubtaskNode is a task under one of a list's rows (#166): its parent, and how many
// levels below the row it is (1: the row's subtask).
type SubtaskNode struct {
	GID       string
	ParentGID string
	Depth     int
}

// MaxAncestors is how many levels of parents a row's Ancestors (and a list's subtasks)
// follow at most (#166, #168): deeper than Asana is used, it stops a loop in the cache.
const MaxAncestors = 32

// TaskFilter selects tasks from the store. Zero values mean "no filter".
type TaskFilter struct {
	WorkspaceGID string
	// AssigneeGIDs keep tasks assigned to any of them (none: anyone's).
	AssigneeGIDs []string
	// LocalAssignees keep the local-only tasks whose assignee (Issue #296) is any of them:
	// "me", "agent", or "" (not decided). nil: the local-only tasks are not filtered by
	// their assignee. Never saved (the search's own words are).
	LocalAssignees []string `json:"-"`
	// AssigneeLocalValues: the assignees asked for include one that names local-only tasks
	// only (agent, none: readmodel.LocalOnlyAssignee). With no AssigneeGIDs besides, no
	// Asana task (nor GitHub item) matches (design.md 5.1・5.3). Never saved.
	AssigneeLocalValues bool `json:"-"`
	ProjectGID          string
	SectionGID          string
	ParentGID           string
	// Completed: nil = both, true = completed only, false = incomplete only.
	Completed *bool
	DueBefore string // inclusive, YYYY-MM-DD
	DueAfter  string // inclusive, YYYY-MM-DD
	// ModifiedAfter keeps tasks modified at or after this time (RFC 3339).
	ModifiedAfter string
	// SortByModified orders by last modification, newest first (instead of due date).
	SortByModified bool
	// Tags (names or gids) keep tasks with any of them, or with all of them when TagsAll.
	Tags    []string
	TagsAll bool
	// Fields keep tasks that match each of them (Issue #240).
	Fields []FieldMatch
	// Subtype keeps the tasks whose resource_subtype is this (#166): "milestone",
	// "approval" or "default_task".
	Subtype string `json:",omitempty"`
	// Query is a full-text search over task name, notes and comments.
	Query string
	// GIDs, when not nil, keeps only these tasks (an empty list keeps none): the tasks a
	// search in Asana found (Issue #36). Only set for one read, never saved, so it is left
	// out of the JSON (which views_test.go fixes) when empty.
	GIDs []string `json:",omitempty"`
	// ParentGIDs, when not empty, keeps the subtasks of any of these tasks, each parent's
	// in the order ParentGID reads them (#223: the TUI's expanded tasks, in one read). Only
	// set for one read, never saved.
	ParentGIDs []string `json:",omitempty"`
	Limit      int
	// AwaitingReply keeps the tasks awaiting the user's reply (Issue #282), newest
	// question first: app.Query decides it (the store does not look at it). Never saved.
	AwaitingReply bool `json:"-"`
	// Blocked keeps the tasks that wait on a dependency not done (Issue #296, design.md
	// 5.2): Asana's (OpenDependencies) and the local-only ones. Blocking keeps the
	// local-only tasks an incomplete local-only task waits on, BlockingAgent those an
	// agent's (assignee agent) waits on; no Asana task nor GitHub item. Never saved.
	Blocked       bool `json:"-"`
	Blocking      bool `json:"-"`
	BlockingAgent bool `json:"-"`
}

// OnlyLocalAssignees reports whether f's assignees name local-only tasks only, so that it
// selects no Asana task nor GitHub item (Issue #296).
func (f TaskFilter) OnlyLocalAssignees() bool {
	return f.AssigneeLocalValues && len(f.AssigneeGIDs) == 0
}

// OnlyLocal reports whether f selects local-only tasks only (Issue #296): its assignees
// are local-only ones, or it keeps the tasks others wait on (Blocking, BlockingAgent).
func (f TaskFilter) OnlyLocal() bool {
	return f.OnlyLocalAssignees() || f.Blocking || f.BlockingAgent
}

// LocalOnlyValues reports whether f asks for something only local-only tasks have (an
// assignee agent or none, Blocking, BlockingAgent): a list without where then reads the
// local-only tasks too, and one of Asana's or GitHub's only is refused (design.md 5.1).
func (f TaskFilter) LocalOnlyValues() bool {
	return f.AssigneeLocalValues || f.Blocking || f.BlockingAgent
}

// FieldMatch keeps tasks whose custom field Field (its gid or name) has one of Values (its
// text, or one of its options), or any value when Values is empty (Issue #240).
type FieldMatch struct {
	Field  string
	Values []string
}

// FieldMatches groups a normalized FilterSpec's custom field filters ("name=value" or
// "name") by field, compared as Normalize compares them (ASCII case and spaces ignored), in
// the order first written. A field written without a value too matches any value.
func FieldMatches(fields []string) []FieldMatch {
	var out []FieldMatch
	at := map[string]int{}
	anyValue := map[string]bool{}
	for _, s := range fields {
		name, value := ParseFieldFilter(s)
		k := asciiLower(name)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, FieldMatch{Field: name})
		}
		if value == "" {
			anyValue[k] = true
		} else {
			out[i].Values = append(out[i].Values, value)
		}
	}
	for k, i := range at {
		if anyValue[k] {
			out[i].Values = nil
		}
	}
	return out
}

// RemoteSearchResult is what a search in Asana found (Issue #36).
type RemoteSearchResult struct {
	// GIDs are the tasks found (now in the cache), in Asana's order.
	GIDs []string
	// ByName is set when the workspace's plan lacks the search API and typeahead was used:
	// tasks were matched by the start of their name only, not by their description.
	ByName bool
}

// TagCount is a tag with the number of incomplete tasks that have it.
type TagCount struct {
	GID   string `json:"gid"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"` // one of Asana's tag colors, "" for none
	Open  int    `json:"open_tasks"`
	Total int    `json:"tasks"`
}

type AttachmentView struct {
	GID       string `json:"gid"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	ViewURL   string `json:"view_url,omitempty"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	IsImage   bool   `json:"is_image"`
	// LocalPath is set once the file has been downloaded (viewable offline).
	LocalPath string `json:"local_path,omitempty"`
}

// DependencyView is a task linked to another by a dependency.
type DependencyView struct {
	GID             string `json:"gid"`
	Name            string `json:"name"`
	Completed       bool   `json:"completed"`
	ResourceSubtype string `json:"resource_subtype,omitempty"`
	// Pending: the link was added here and not sent yet.
	Pending bool `json:"pending,omitempty"`
	// SentTo is, for a local-only task's dependency sent to Asana (Issue #296), the
	// Asana task it was sent as: whether it is done is that task's in the cache, and
	// NotInCache says the cache does not have it (not synced: taken as not done).
	SentTo     string `json:"sent_to,omitempty"`
	NotInCache bool   `json:"not_in_cache,omitempty"`
	// LocalAssignee is, for a local-only task, its own assignee (me, agent; "" not
	// decided): the TUI's detail shows it by the link.
	LocalAssignee string `json:"local_assignee,omitempty"`
}

// FieldOption is a choice of an enum / multi_enum field that tasks in the store use, for
// choosing a filter: "field name: option name".
type FieldOption struct {
	FieldGID  string `json:"field_gid"`
	FieldName string `json:"field_name"`
	Option    string `json:"option"`
	Color     string `json:"color,omitempty"`
	Tasks     int    `json:"tasks"` // incomplete tasks with this value
}

// FieldName is a custom field the cache knows, by gid (a GitHub field's id) and name
// (Issue #188: the fields --allow-write names are looked up among them).
type FieldName struct {
	GID  string
	Name string
}

// DeletePlan is what deleting a task does: the task, its subtasks (counted with theirs),
// and the changes queued for them, which are dropped with it.
type DeletePlan struct {
	GID      string `json:"gid"`
	Name     string `json:"name"`
	Subtasks int    `json:"subtasks"`
	// Queued is the number of queued changes to the task or its subtasks that are dropped
	// (once the delete is sent; at once for a task never sent).
	Queued int `json:"queued"`
	// Local: the task was never sent to Asana, so it is removed at once and nothing is queued.
	Local bool `json:"local"`
}

// DeleteAll, for how many subtasks (tasks, of a project) a delete was said to take: it
// takes those there are.
const DeleteAll = -1

// ErrMoreSubtasks and ErrMoreTasks refuse a delete of a task or a local project that would
// take more subtasks, or tasks, than the user was asked about: nothing is deleted.
var (
	ErrMoreSubtasks = i18n.Errorf(tMoreSubtasks)
	ErrMoreTasks    = i18n.Errorf(tMoreTasks)
)

// CustomTypeRef is a custom task type (#59) by gid and name.
type CustomTypeRef struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// CustomTypeStatusView is a status of a custom task type. Complete: a task in it is done.
type CustomTypeStatusView struct {
	GID      string `json:"gid"`
	Name     string `json:"name"`
	Color    string `json:"color,omitempty"`
	Complete bool   `json:"complete,omitempty"`
}

// CustomTypeView is a custom task type a project offers, with the statuses that can be
// chosen.
type CustomTypeView struct {
	GID      string                 `json:"gid"`
	Name     string                 `json:"name"`
	Statuses []CustomTypeStatusView `json:"statuses"`
}
