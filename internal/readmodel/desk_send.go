package readmodel

import (
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// Sending local-only (desk) tasks and projects to Asana, and copying Asana tasks to the
// desk (Issue #99, design.md 5 章 "上げる流れ", "戻す", "写す・移す").

// DeskSendTarget is where a local-only task is sent: one of Project (with Section),
// Parent (an Asana task) or MyTasks (the default workspace's, assigned to Assignee, the
// user). A subtask sent with its local-only parent has ParentDesk instead: the parent's
// desk gid, whose sent_to is the Asana parent once that is created. It is kept as JSON in
// desk_tasks.send_target, also after the task comes back, to look for it in Asana.
type DeskSendTarget struct {
	Project    string `json:"project,omitempty"`
	Section    string `json:"section,omitempty"`
	Parent     string `json:"parent,omitempty"`
	MyTasks    bool   `json:"my_tasks,omitempty"`
	Workspace  string `json:"workspace,omitempty"`
	Assignee   string `json:"assignee,omitempty"`
	ParentDesk string `json:"parent_desk,omitempty"`
}

// DeskSentValues are the values a local-only task was sent with (desk_tasks.sent_values,
// JSON): when the send comes back, only what changed in the cache since is written back.
type DeskSentValues struct {
	Name      string `json:"name"`
	HTMLNotes string `json:"html_notes"`
	Notes     string `json:"notes"`
	Completed bool   `json:"completed"`
	DueOn     string `json:"due_on"`
	StartOn   string `json:"start_on"`
	// ResourceSubtype is the kind it was sent as (Issue #293); "" in a send recorded
	// before the desk had kinds, which is an ordinary task (desk.SubtypeOf).
	ResourceSubtype string `json:"resource_subtype,omitempty"`
	// NotesMD is the desk's description as it was sent (Markdown): a task found in Asana
	// after it came back keeps what the desk changed since (desk.KeptNotes).
	NotesMD string `json:"notes_md,omitempty"`
	// Fields are the local values of custom fields sent with it (field gid → the value as
	// Asana takes it); KeptFields the lines of those not sent, which its memo task keeps
	// once it is in Asana (desk.KeptFieldsNotes; Issue #151 段 4).
	Fields     map[string]any `json:"fields,omitempty"`
	KeptFields []string       `json:"kept_fields,omitempty"`
}

// DeskDroppedField is a local value of a custom field not sent with its task (Issue #151
// 段 4): Reason is a desk.Dropped* code (desk.DroppedReasonText says it in words).
type DeskDroppedField struct {
	TaskGID  string `json:"task_gid"`
	TaskName string `json:"task_name"`
	FieldGID string `json:"field_gid"`
	Field    string `json:"field"`
	Display  string `json:"display"`
	Reason   string `json:"reason"`
}

// DeskSentField is a local value of a custom field sent with its task: API as Asana takes
// it, Display as it is shown (Text: the field is a text).
type DeskSentField struct {
	TaskGID, FieldGID, Field, Display string
	Text                              bool
	API                               any
}

// DeskSendPlan is what a send of a local-only task sends, read in one transaction: the
// confirmation shows it, and the send is let through (DeskSend.Check) only while it is
// what was shown. Tasks is the task and its subtasks that go; Comments those a send with
// the comments sends; Deps the links any of the tasks is a side of (sent when both are).
// A field added here, or to its rows, is to be told sent or not in app's fingerprint of
// it (desk_send_shown.go), whose test fails until it is.
type DeskSendPlan struct {
	Target          DeskSendTarget
	Tasks           []DeskTaskRow
	Comments        []DeskCommentRow
	Fields          []DeskSentField
	DroppedFields   []DeskDroppedField
	SubtaskProjects []DeskSubtaskProject
	Deps            []DeskDepRow
}

// DeskProjectSendPlan is DeskSendPlan of a local project: its top-level tasks still to go,
// each with its subtasks, and the Asana tasks listed in it by reference.
type DeskProjectSendPlan struct {
	Name string
	// SentTo is the Asana project it was made as by an earlier send ("" not made yet):
	// what is left of it then is only a part of what that send was shown.
	SentTo string
	// SentToTeam is the gid of SentTo's team, as the cache has it ("" none, or not known).
	SentToTeam string
	Sections   []DeskSectionRow
	Tasks      []DeskSendPlan
	Links      []DeskLinkRow
	Deps       []DeskDepRow // the links any of all its tasks is a side of
}

// DeskSubtaskProject is a project a subtask sent with its values is put in too (to have
// them: with_subtask_fields).
type DeskSubtaskProject struct {
	TaskGID     string `json:"task_gid"`
	TaskName    string `json:"task_name"`
	ProjectGID  string `json:"project_gid"`
	ProjectName string `json:"project_name"`
}

// DeskSend is a local-only task to send to Asana. TaskNotes and Comment convert the
// Markdown of a description and of a comment to Asana's rich text and its plain text (the
// application's rich text conversion; the store does not convert). Author is the user, as
// the comments sent are shown in the cache until Asana answers.
type DeskSend struct {
	TaskGID         string
	Target          DeskSendTarget
	IncludeSubtasks bool
	IncludeComments bool
	// WithSubtaskFields sends the local values of the tasks that go as Asana subtasks too,
	// putting them in the project of those fields (by default they are kept in the memo).
	WithSubtaskFields bool
	Author            UserRef
	// PlacedAt is where the task was placed when Target was taken from that (a send
	// without a destination of a task placed on Asana, Issue #157): the store sends it
	// only while it is still placed there, read in the same transaction as the send, and
	// refuses with ErrDeskPlaceChanged otherwise. nil: Target was given.
	PlacedAt *DeskSendPlace
	// Check (nil: none) is given what is sent in the transaction that queues it, before
	// anything is written: an error refuses the send. It is not asked about a task sent
	// before (Already).
	Check func(DeskSendPlan) error `json:"-"`

	TaskNotes func(md string) (html, plain string) `json:"-"`
	// Comment converts a comment written by by (its desk_comments.created_by): an agent's
	// ends with [write] agent_comment_footer (Issue #248). An error refuses the send.
	Comment func(md, by string) (html, plain string, err error) `json:"-"`
}

// DeskSendPlace is where a local-only task is placed: its project and section, and its
// parent (desk_tasks' columns).
type DeskSendPlace struct {
	Project, Section, Parent string
}

// ErrDeskPlaceChanged refuses a send whose destination was taken from where the task was
// placed when it is no longer placed there (moved meanwhile, Issue #157): nothing is queued.
var ErrDeskPlaceChanged = i18n.Errorf(tDeskPlaceChanged)

// DeskMove is where a local-only task went: From its desk gid To the Asana task (a
// "local:" gid until it is created in Asana).
type DeskMove struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// DeskSendResult is what sending a local-only task did: TaskGID is the Asana task it is
// sent as (a "local:" gid until it is created), Moved each task sent (the subtasks too),
// KeptLocal what stayed on the desk (subtasks left out, comments not sent). Already is
// set when it had been sent before: nothing was queued again, and the rest is that send.
type DeskSendResult struct {
	TaskGID   string     `json:"task_gid"`
	Moved     []DeskMove `json:"moved"`
	KeptLocal []string   `json:"kept_local"`
	Already   bool       `json:"already,omitempty"`
	// DroppedFields are the local values not sent (kept in the memo task once it is in
	// Asana); SubtaskProjects the projects subtasks were put in to have theirs.
	DroppedFields   []DeskDroppedField   `json:"dropped_fields,omitempty"`
	SubtaskProjects []DeskSubtaskProject `json:"subtask_projects,omitempty"`
	// DependenciesSent are the links between local-only tasks (Issue #296) both sent in
	// this send, queued as Asana's dependencies (by their desk gids).
	DependenciesSent []DeskDepRow `json:"dependencies_sent,omitempty"`
}

// ErrDeskMoveWhole refuses to move an Asana task to the desk without its subtasks or its
// comments: deleting the Asana task deletes them too, so they would be lost.
var ErrDeskMoveWhole = i18n.Errorf(tDeskMoveWhole)

// ErrDeskCopySending refuses to copy or move to the desk a task being sent from it (a
// local: task, not created in Asana yet): the desk task it is sent from is still there,
// and a copy would make it twice (*DeskCopySendingError names it).
var ErrDeskCopySending = errors.New("being sent to Asana from the desk")

// DeskCopySendingError is ErrDeskCopySending for task GID, being sent from desk task Desk.
type DeskCopySendingError struct {
	GID, Desk string
}

func (e *DeskCopySendingError) Error() string {
	return fmt.Sprintf("task %s is being sent to Asana from local-only task %s, which is still on the desk: use %s (or copy it after the sync)",
		e.GID, e.Desk, e.Desk)
}

func (e *DeskCopySendingError) Unwrap() error { return ErrDeskCopySending }

// ErrDeskMaybeInAsana refuses to send a task that may be in Asana already: an earlier
// send came back without knowing whether Asana made it, and that is checked first (after
// the next sync), so that it is not made twice.
var ErrDeskMaybeInAsana = i18n.Errorf(tDeskMaybeInAsana)

// ErrDeskSentTaken refuses to settle a desk task that may be in Asana as an Asana task
// another desk task was sent (or settled) as: it is not both, so it is looked for again.
var ErrDeskSentTaken = i18n.Errorf(tDeskSentTaken)

// SentTaskQuery looks in Asana for a task a send may have made: named Name, created
// (by the user) at or after Since (by this computer's clock) in Project, under Parent, or
// assigned to Assignee in Workspace.
type SentTaskQuery struct {
	Project   string
	Parent    string
	Assignee  string
	Workspace string
	Name      string
	Since     time.Time
	// Taken are Asana tasks that other desk tasks were sent as: not this one's.
	Taken []string
}

// SentTask is what looking for a task a send may have made found: GID is the Asana task
// ("" when it is not there); Several reports that more than one task of its name was made
// by the user since the send, and GID is the earliest of them.
type SentTask struct {
	GID     string
	Several bool
}

// DeskMaybe is a local-only task that may be in Asana (maybe_in_asana_since): Query is
// where to look. Clear is set when there is no need to look: its parent came back to the
// desk, so it cannot have been made under it.
type DeskMaybe struct {
	GID   string
	Name  string
	Query SentTaskQuery
	Clear bool
}

// DeskProjectClaim is the state of sending a local project, as DeskClaimProjectSend took
// it: Claimed (this call creates the Asana project), InProgress (another call is creating
// it), Unknown (an earlier try may have made it: look for it since Since; Checks is how
// often it was looked for), or Created (SentTo is the Asana project: send its tasks).
type DeskProjectClaim struct {
	Name       string
	Since      time.Time
	Checks     int
	SentTo     string
	Claimed    bool
	InProgress bool
	Unknown    bool
}

// DeskCopy is an Asana task (in the cache) to copy to the desk: into ProjectGID's
// SectionGID (the default project, 作業メモ, when both are ""). ToMarkdown converts the
// rich text of the description and of the comments to Markdown. RemoveFromAsana also
// queues the Asana task's delete, in the same transaction (moving it): it needs
// IncludeSubtasks and IncludeComments, as the delete takes them from Asana too
// (ErrDeskMoveWhole).
type DeskCopy struct {
	TaskGID         string
	ProjectGID      string
	SectionGID      string
	IncludeSubtasks bool
	IncludeComments bool
	RemoveFromAsana bool

	ToMarkdown func(html string) string `json:"-"`
}

// DeskCopied is what copying an Asana task to the desk made: TaskGID the new local-only
// task (Tasks: it and its subtasks), Comments how many comments were copied, and Dropped
// what could not be copied ("attachments: 2", "assignee", "tags", "custom_fields",
// "followers", "dependencies").
type DeskCopied struct {
	TaskGID  string   `json:"task_gid"`
	Tasks    []string `json:"tasks"`
	Comments int      `json:"comments"`
	Dropped  []string `json:"dropped"`
	Removed  bool     `json:"removed,omitempty"`
}
