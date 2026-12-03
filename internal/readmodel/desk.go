package readmodel

import (
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/domain/gid"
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
	SentTo    string `json:"sent_to"`
	// MaybeInAsanaSince is set on a comment that came back after it was sent at least
	// once (Asana may have added it to its task): it stays on the desk and is not sent
	// again, so that it is not added twice.
	MaybeInAsanaSince string `json:"maybe_in_asana_since,omitempty"`
}

// DeskRows are rows of the desk tables: what a delete removes (the store hands them to
// the caller to keep before it deletes them).
type DeskRows struct {
	Projects []DeskProjectRow `json:"projects,omitempty"`
	Sections []DeskSectionRow `json:"sections,omitempty"`
	Tasks    []DeskTaskRow    `json:"tasks,omitempty"`
	Comments []DeskCommentRow `json:"comments,omitempty"`
}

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
}

// ErrDeskSending reports a delete of local-only data refused because something it would
// remove is being sent to Asana (it waits for the sync).
var ErrDeskSending = errors.New("being sent to Asana; wait for the sync before deleting it")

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

// DeskCounts is how much is on the desk (sync_status): the local-only projects and tasks
// (Tasks, OpenTasks: not being sent), and the tasks being sent to Asana (Sending: queued
// as an Asana task, not created there yet).
type DeskCounts struct {
	Projects  int `json:"projects"`
	Tasks     int `json:"tasks"`
	OpenTasks int `json:"open_tasks"`
	Sending   int `json:"sending"`
}
