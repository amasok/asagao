package readmodel

import (
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
)

// The local-only (desk) data of Issue #99: projects, sections, tasks and comments kept on
// this computer only. The store reads them as the views of the cache (TaskSummary,
// TaskDetail, ProjectView, with Place set to gid.PlaceDesk); the rows below are the
// tables as they are, for what is deleted (written to backups/desk-deleted.jsonl first, to
// restore it) and what is overwritten.

// DeskProjectRow is a row of desk_projects.
type DeskProjectRow struct {
	GID          string `json:"gid"`
	Name         string `json:"name"`
	NotesMD      string `json:"notes_md"`
	Color        string `json:"color"`
	Archived     bool   `json:"archived"`
	Position     int64  `json:"position"`
	CreatedAt    string `json:"created_at"`
	CreatedBy    string `json:"created_by"`
	ChangedAt    string `json:"changed_at"`
	ChangedBy    string `json:"changed_by"`
	SentTo       string `json:"sent_to"`
	SendingSince string `json:"sending_since"`
	SendChecks   int    `json:"send_checks"`
}

// DeskSectionRow is a row of desk_sections.
type DeskSectionRow struct {
	GID        string `json:"gid"`
	ProjectGID string `json:"project_gid"`
	Name       string `json:"name"`
	Position   int64  `json:"position"`
}

// DeskTaskRow is a row of desk_tasks. SendTarget and SentValues are JSON (where a send
// goes, and the values sent), "" when none.
type DeskTaskRow struct {
	GID               string `json:"gid"`
	ProjectGID        string `json:"project_gid"`
	SectionGID        string `json:"section_gid"`
	ParentGID         string `json:"parent_gid"`
	Name              string `json:"name"`
	NotesMD           string `json:"notes_md"`
	Completed         bool   `json:"completed"`
	CompletedAt       string `json:"completed_at"`
	DueOn             string `json:"due_on"`
	StartOn           string `json:"start_on"`
	Position          int64  `json:"position"`
	CreatedAt         string `json:"created_at"`
	CreatedBy         string `json:"created_by"`
	ChangedAt         string `json:"changed_at"`
	ChangedBy         string `json:"changed_by"`
	SentTo            string `json:"sent_to"`
	SentAt            string `json:"sent_at"`
	SendTarget        string `json:"send_target"`
	SentValues        string `json:"sent_values"`
	MaybeInAsanaSince string `json:"maybe_in_asana_since"`
	ReturnedAt        string `json:"returned_at"`
	MemoFor           string `json:"memo_for"`
	// ResourceSubtype is the task's kind: default_task or milestone (Issue #293). A backup
	// written before it has none, which restores as default_task.
	ResourceSubtype string `json:"resource_subtype"`
	// Assignee is who does the task (Issue #296): "me" (the user), "agent", or "" (not
	// decided). AssigneeBy is the writer who decided it (desk.IsAI tells an agent's),
	// AssigneeAt when (RFC 3339). A backup written before it has none: not decided.
	Assignee   string `json:"assignee,omitempty"`
	AssigneeBy string `json:"assignee_by,omitempty"`
	AssigneeAt string `json:"assignee_at,omitempty"`
	// MaybePlace is where it may be ("asana", "github") while MaybeInAsanaSince is set: read
	// from its send's record, not written to a backup (the record's target says it).
	MaybePlace string `json:"-"`
}

// DeskCommentRow is a row of desk_comments.
type DeskCommentRow struct {
	GID       string `json:"gid"`
	TaskGID   string `json:"task_gid"`
	TextMD    string `json:"text_md"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
	ChangedAt string `json:"changed_at"`
	// SourceBy is who wrote the Asana comment this one was copied from (copy_to_local),
	// whose name starts TextMD; "" for any other comment (Issue #183). Kept in the trash, so
	// that a restored copy is redacted too.
	SourceBy string `json:"source_by,omitempty"`
	// ReplyWaivedAt is when the user said, in the TUI, that this comment of an agent's needs
	// no reply (Issue #326): its task is not awaiting one then. "" otherwise.
	ReplyWaivedAt string `json:"reply_waived_at,omitempty"`
	SentTo        string `json:"sent_to"`
	// MaybeInAsanaSince is set on a comment that came back after it was sent at least
	// once (Asana may have added it to its task): it stays on the desk and is not sent
	// again, so that it is not added twice.
	MaybeInAsanaSince string `json:"maybe_in_asana_since,omitempty"`
	// A thread comment sent to Asana as a comment (Issue #151 段 4): when it was sent and
	// by whom (desk.ByTUI, an agent…), and when it came back not sent (returned).
	SentAt     string `json:"sent_at,omitempty"`
	SentBy     string `json:"sent_by,omitempty"`
	ReturnedAt string `json:"returned_at,omitempty"`
}

// The states of a comment's send to Asana (DeskCommentRow.SendState).
const (
	CommentSending  = "sending"  // queued, not answered yet
	CommentSent     = "done"     // in Asana (SentTo is its story)
	CommentMaybe    = "maybe"    // came back after it was sent: being looked for in Asana
	CommentReturned = "returned" // came back not sent: it may be sent again
)

// SendState is where c's send to Asana is ("" never sent).
func (c DeskCommentRow) SendState() string {
	switch {
	case c.SentTo != "" && gid.IsLocal(c.SentTo):
		return CommentSending
	case c.SentTo != "":
		return CommentSent
	case c.MaybeInAsanaSince != "":
		return CommentMaybe
	case c.ReturnedAt != "":
		return CommentReturned
	}
	return ""
}

// DeskCommentSend is a thread comment to send to its Asana task (Issue #151 段 4, design 7
// 章): Text and HTML as Asana gets them (signed when Auto), Author and Me the user it is
// sent as (Me also for the check of a send that came back). Auto is a send by an agent by
// itself: counted (desk.MaxAgentSendsPerHour), only the writer's own comment. Check, in
// the write's transaction, is handed the comment as it is then (nil: none): an error
// refuses the send (a confirmation made for another text).
type DeskCommentSend struct {
	GID        string
	Text, HTML string
	Author     UserRef
	Me         string
	Auto       bool
	Check      func(c DeskCommentRow, anchorName string) error
}

// DeskCommentSent is a thread comment sent (or sent before: Already), as the story it is
// (a local gid until Asana has it) and its state.
type DeskCommentSent struct {
	GID      string `json:"gid"`
	TaskGID  string `json:"task_gid"`
	StoryGID string `json:"story_gid,omitempty"`
	State    string `json:"state"`
	Already  bool   `json:"already,omitempty"`
}

// DeskMaybeComment is a thread comment that came back after it was sent (maybe in Asana),
// with what was sent (Text, HTML, as Me) since Since, and when it came back. Taken are the
// Asana stories other comments were found to be.
type DeskMaybeComment struct {
	GID, TaskGID      string
	Text, HTML, Me    string
	Since, ReturnedAt string
	Taken             []string
}

// SentCommentQuery is what to look for in Asana of a thread comment that came back: a
// comment on Task by Me with Text and HTML, made since Since, not one of Taken; Returned is
// when it came back (not found before a while after it is not believed).
type SentCommentQuery struct {
	Task, Text, HTML, Me string
	Since, Returned      time.Time
	Taken                []string
}

// AgentSendLimitError refuses an agent's send by itself past desk.MaxAgentSendsPerHour
// (PerTask: past desk.MaxAgentSendsPerTaskHour to one Asana task): Next is when one may
// be sent again.
type AgentSendLimitError struct {
	PerTask bool
	Next    time.Time
}

func (e *AgentSendLimitError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the message in l.
func (e *AgentSendLimitError) Localize(l i18n.Lang) string {
	return tAgentSendLimit.F(l, desk.MaxAgentSendsPerHour, desk.MaxAgentSendsPerTaskHour, e.Next.Local().Format("15:04"))
}

// DeskRows are rows of the desk tables: what a delete removes (the store hands them to
// the caller to keep before it deletes them). Anchors are the names of the Asana tasks
// the rows hang on (Issue #151), so that they can be shown again when restored after the
// task left the cache.
type DeskRows struct {
	Projects []DeskProjectRow `json:"projects,omitempty"`
	Sections []DeskSectionRow `json:"sections,omitempty"`
	Tasks    []DeskTaskRow    `json:"tasks,omitempty"`
	Comments []DeskCommentRow `json:"comments,omitempty"`
	Anchors  []DeskAnchorRow  `json:"anchors,omitempty"`
	// Fields are the tasks' local values of Asana's custom fields (Issue #151 段 3).
	Fields []DeskFieldRow `json:"fields,omitempty"`
	// Deps are the dependencies between local-only tasks (Issue #296) of the tasks: each
	// link where one of them waits or is waited on.
	Deps []DeskDepRow `json:"deps,omitempty"`
	// Links are the Asana tasks listed in the projects by reference (Issue #313): a
	// project's delete keeps them, and its restore puts them back.
	Links []DeskLinkRow `json:"links,omitempty"`
}

// DeskDepRow is a row of desk_task_deps (Issue #296): local-only task TaskGID waits on
// DependencyGID.
type DeskDepRow struct {
	TaskGID       string `json:"task_gid"`
	DependencyGID string `json:"dependency_gid"`
	CreatedAt     string `json:"created_at,omitempty"`
	CreatedBy     string `json:"created_by,omitempty"`
}

// DeskFieldSet is a local value to set (Issue #151 段 3): Value in the stored form, nil
// clears it.
type DeskFieldSet struct {
	FieldGID string
	Value    any
	// Append, when not "", appends this text to the local value of a text field instead
	// of setting Value (Issue #165).
	Append string
	// Separator puts Append after the value: "\n", or a space for anything else (Issue
	// #187).
	Separator string
	// Check: the local value must be Expect (stored form), else nothing is written
	// (ErrFieldConfirm).
	Check  bool
	Expect any
}

// DeskFieldRow is a row of desk_field_values (Issue #151 段 3): the local value of Asana's
// custom field FieldGID on local-only task TaskGID, Value as JSON in the form of
// task_custom_fields.value, Display as written.
type DeskFieldRow struct {
	TaskGID   string `json:"task_gid"`
	FieldGID  string `json:"field_gid"`
	FieldType string `json:"field_type"`
	Value     string `json:"value"`
	Display   string `json:"display"`
	ChangedAt string `json:"changed_at"`
	ChangedBy string `json:"changed_by"`
}

// DeskAnchorRow is a row of desk_anchors (Issue #151): an Asana task that local-only
// subtasks or a thread hang on, with its name as last known.
type DeskAnchorRow struct {
	GID        string `json:"gid"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	ProjectGID string `json:"project_gid,omitempty"`
	CreatedAt  string `json:"created_at"`
	ChangedAt  string `json:"changed_at"`
}

// DeskAnchored is what hangs on one Asana task on this computer (Issue #151, design 5
// 章): its local-only subtasks (right under it) and its thread, the newest comments
// (oldest first) of CommentsTotal. Name is the task's name as last known (the cache's
// when it is there). Empty when nothing hangs on it.
type DeskAnchored struct {
	TaskGID       string           `json:"task_gid"`
	Name          string           `json:"name"`
	Subtasks      []TaskSummary    `json:"subtasks"`
	Comments      []DeskCommentRow `json:"comments"`
	CommentsTotal int              `json:"comments_total"`
}

// Empty reports whether nothing hangs on the task.
func (a DeskAnchored) Empty() bool { return len(a.Subtasks) == 0 && a.CommentsTotal == 0 }

// DeskAnchorSummary is what hangs on one Asana task, in brief (Issue #151, design 8 章):
// a list row's "⌂ 2/4 AI·2分", a row of ⌂ 進み具合 and of ⌂ 置き場所が見つからない.
type DeskAnchorSummary struct {
	TaskGID string
	// Name is the task's name, the cache's when Found, else as last known; Project is the
	// name of its first project in the cache ("" for none).
	Name, Project string
	Found         bool // the task is in the cache
	Completed     bool // (the cache's)
	// Done of Subtasks: its local-only subtasks right under it (completed, all).
	Done, Subtasks int
	Comments       int // its thread
	// LastBy, LastAt: who changed what hangs on it last (a subtask right under it or a
	// comment), and when (RFC 3339).
	LastBy, LastAt string
	// LastText is the text of the newest comment ("" for none), as kept: cut it to a line.
	LastText string
	// AwaitingReply: its thread awaits the user's reply (Issue #282), since AwaitingAt
	// (the agent's last comment, RFC 3339).
	AwaitingReply bool
	AwaitingAt    string
}

// AwaitingReply is a task (local-only, or an Asana task's thread) that awaits the user's
// reply (Issue #282, design 2 章): its last counted comment is an agent's.
type AwaitingReply struct {
	TaskGID string // desk:… or the Asana task's gid
	At      string // when the agent's last comment was written
	By      string // who it counts as (who sent it to Asana, else who wrote it), cut to a line of 64 characters
	Text    string // its text, at most 400 characters (cut it to a line to show it)
	// Comment is that comment (desk:…) and ChangedAt when it was last written: what a "no
	// reply needed" is said of (Issue #326). Comments is how many the task's local
	// conversation has.
	Comment, ChangedAt string
	Comments           int
	// WaivedAt is when the user said it needs no reply: "" in every list of those awaiting
	// one, set only in what a waive returns.
	WaivedAt string
}

// Empty reports whether nothing hangs on the task.
func (a DeskAnchorSummary) Empty() bool { return a.Subtasks == 0 && a.Comments == 0 }

// DeskRestored is what putting back something deleted did: the projects, tasks and
// comments put back (their gids), and the tasks that went to another place than they
// were in, because their project (or section, or parent) is gone.
type DeskRestored struct {
	Projects []string `json:"projects,omitempty"`
	Tasks    []string `json:"tasks,omitempty"`
	Comments []string `json:"comments,omitempty"`
	// Moved: tasks put in the default project (作業メモ) or the first section, or made
	// top-level, since where they were is gone.
	Moved []string `json:"moved,omitempty"`
	// DepsDropped is how many links between local-only tasks (Issue #296) were not put
	// back: the other task is gone or sent, the gids are not of local-only tasks, or a
	// task would have more than desk.MaxDependencies.
	DepsDropped int `json:"deps_dropped,omitempty"`
	// Links is how many Asana tasks listed by reference (Issue #313) were put back;
	// LinksSkipped how many were not: over desk.MaxProjectLinks, MaxLinks or MaxTaskLinks,
	// listed there already, or not an Asana task's gid (a backup is a file one may edit).
	Links        int `json:"links,omitempty"`
	LinksSkipped int `json:"links_skipped,omitempty"`
}

// DeskSendSource is the local-only task being sent to Asana as a placeholder ("local:…")
// of an approval's create (Issue #296, design-tui.md 7.6): its own assignee (not sent)
// and how many prerequisites it has on the desk (Deps: those the approval sends with it
// as well as those it leaves, sent before or being sent by another approval).
type DeskSendSource struct {
	GID        string
	Assignee   string
	AssigneeBy string
	Deps       int
}

// DeskActivity is a row of desk_activity: who (By, as CreatedBy) did what (Action, the
// store's desk.Action) to which (TargetGID, named Name then) in which project.
type DeskActivity struct {
	ID         int64  `json:"id"`
	At         string `json:"at"`
	By         string `json:"by"`
	Action     string `json:"action"`
	TargetGID  string `json:"target_gid"`
	ProjectGID string `json:"project_gid,omitempty"`
	Name       string `json:"name"`
	// CommentGID is the local comment (desk:) the row is about: added, changed, deleted or
	// sent to Asana (Issue #324); "" for the other rows and those from before it.
	CommentGID string `json:"comment_gid,omitempty"`
	// ProjectGIDs are the projects the row is of, decided when it was written (Issue #292,
	// design 5.1): never nil once read; a row from before them has [ProjectGID] (or []).
	ProjectGIDs []string `json:"project_gids"`
	// LocalProjectGIDs are the local projects (desk:) listing the row's Asana task, or one
	// above its task, by reference, decided when it was written (Issue #319); nil for none.
	LocalProjectGIDs []string `json:"local_project_gids,omitempty"`
	// SentTo is where a send went (the Asana or GitHub gid made), "" for none.
	SentTo string `json:"sent_to,omitempty"`
	// ApprovalID and ApprovalKind are an approval's row's (desk.ActionApprovalSent, …).
	ApprovalID   string `json:"approval_id,omitempty"`
	ApprovalKind string `json:"approval_kind,omitempty"`
	// Edited: an approval's row, of an approval a person changed before approving it
	// (Issue #294); never its values nor its reason.
	Edited bool `json:"edited,omitempty"`
	// Lane is the lane of the TUI, MCP server or CLI that wrote it, an approval's row the
	// approval's (Issue #315); "" for none. An unchecked label, always approval.ValidLane.
	Lane string `json:"lane,omitempty"`
}

// DeskActivityPage is a read of the activity rows after an id (store.DeskActivityAfter):
// Rows oldest first, HasMore when more follow them, MaxID the newest id there is (0: none),
// Dropped the newest id of the rows no longer kept (0: none).
type DeskActivityPage struct {
	Rows    []DeskActivity
	HasMore bool
	MaxID   int64
	Dropped int64
}

// The fields of a change that can be put back (DeskChangedField.Field): those of a
// local-only task, and the text of a comment.
const (
	DeskFieldName      = "name"
	DeskFieldCompleted = "completed" // "true" or "false"
	DeskFieldDueOn     = "due_on"
	DeskFieldStartOn   = "start_on"
	DeskFieldAssignee  = "assignee"
	DeskFieldNotes     = "notes"
	DeskFieldText      = "text"
)

// DeskChanged is what an activity row changed (store.DeskActivityBefore, Issue #329): for
// the TUI alone, never listed by the CLI or the MCP server. No Fields: nothing is kept.
type DeskChanged struct {
	Fields []DeskChangedField
	// Refused is why nothing of it can be put back (what it changed is gone, or was sent
	// or is being sent): nil when it can.
	Refused error
}

// DeskChangedField is one field an activity row changed: what it was Before and what it is
// Now. TooBig: Before was too long to keep. Later: it changed again since, so that it is
// not put back.
type DeskChangedField struct {
	Field, Before, Now string
	TooBig, Later      bool
}

// CanUndo reports whether f can be put back.
func (f DeskChangedField) CanUndo() bool { return !f.TooBig && !f.Later }

// DeskUndone is what putting a change back did: the fields Restored, and those left as they
// are because they changed since (Later).
type DeskUndone struct {
	Restored, Later []string
}

// ErrNoBefore reports a change to put back of which nothing is kept (any more).
var ErrNoBefore = errors.New("what it was before is not kept")

// ErrDeskSending reports a delete of local-only data refused because something it would
// remove is being sent to Asana (it waits for the sync).
var ErrDeskSending = errors.New("being sent to Asana; wait for the sync before deleting it")

// NotAuthorError is a comment of a local-only task (Issue #324) or of a thread (Thread,
// Issue #151) changed (Edit) or deleted by someone who may not: only who wrote it changes
// it, and who wrote it or the user (in the TUI) deletes it. Author is who wrote it
// (desk_comments.created_by, as it is).
type NotAuthorError struct {
	Author string
	Edit   bool
	Thread bool
}

// notAuthorRunes is the most characters of the author Error shows (an MCP client's name is
// its own, of any length), as of an activity item's by.
const notAuthorRunes = 64

func (e *NotAuthorError) Error() string {
	what := "local comment"
	if e.Thread {
		what = "local thread comment"
	}
	// (a name from an older version may have line breaks or a bar)
	author := desk.OneLine(e.Author)
	if r := []rune(author); len(r) > notAuthorRunes {
		author = string(r[:notAuthorRunes])
	}
	if author == "" {
		author = "?"
	}
	if e.Edit {
		return fmt.Sprintf("this %s was written by %s; only they can change it (write a new comment instead)", what, author)
	}
	return fmt.Sprintf("this %s was written by %s; only they (or the user, in the TUI) can delete it", what, author)
}

func (e *NotAuthorError) Unwrap() error { return desk.ErrNotAuthor }

// ErrDeskFull reports a write to the desk refused because one of its limits is reached
// (the comments of a thread, the subtasks of an Asana task: Issue #151).
var ErrDeskFull = errors.New("the desk's limit is reached")

// ErrNotLinked is a move of an Asana task's reference in a local project that does not list
// the task (any more): nothing was written (Issue #313).
var ErrNotLinked = errors.New("not listed in the local project")

// ErrDeskExists reports a restore of something that is on the desk already (it was put
// back before, or never deleted).
var ErrDeskExists = errors.New("already on the desk")

// ErrDeskSent reports a write to a local-only task, comment or project that was sent to
// Asana, or is being sent (DeskSentError says which, and where to).
var ErrDeskSent = errors.New("no longer local-only")

// DeskSentError is ErrDeskSent for one thing: What ("task", "comment", "project") GID was
// sent to Asana as SentTo (an Asana gid), or is being sent (SentTo is "local:...", or ""
// while a project is being created in Asana).
type DeskSentError struct {
	What, GID, SentTo string
}

func (e *DeskSentError) Error() string {
	switch {
	case e.SentTo == "" || gid.IsLocal(e.SentTo):
		if e.SentTo == "" {
			return fmt.Sprintf("%s %s is being sent to Asana; wait for sync", e.What, e.GID)
		}
		return fmt.Sprintf("%s %s is being sent to Asana (%s); wait for sync, or use %s", e.What, e.GID, e.SentTo, e.SentTo)
	default:
		return fmt.Sprintf("%s %s was sent to Asana as %s; it is no longer local-only. Use %s to change it in Asana",
			e.What, e.GID, e.SentTo, e.SentTo)
	}
}

func (e *DeskSentError) Unwrap() error { return ErrDeskSent }

// Revs are the store's revisions, read in one statement (Issue #283): the desk's
// (desk_meta.rev) and Asana's cache's (desk_meta.asana_rev). AsanaMine says the process
// that last started raising Asana's is this one, from revision AsanaStart.
type Revs struct {
	Desk       int64
	Asana      int64
	AsanaMine  bool
	AsanaStart int64
}

// DeskCounts is how much is on the desk (sync_status): the local-only projects and tasks
// (Tasks, OpenTasks: not being sent), and the tasks being sent to Asana (Sending: queued
// as an Asana task, not created there yet).
type DeskCounts struct {
	Projects  int `json:"projects"`
	Tasks     int `json:"tasks"`
	OpenTasks int `json:"open_tasks"`
	Sending   int `json:"sending"`
}
