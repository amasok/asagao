package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// What the desk keeps (design.md 5 章 "消えないこと"): a delete writes what it removes to
// backups/desk-deleted.jsonl first, in the store's transaction, and removes nothing when
// that fails; a restore puts a deleted thing back from that file with the same gids. A
// change that overwrites another process's (or cannot be saved) keeps the other side in
// backups/desk-overwritten.jsonl. `asagao local export` is made from Export.

// DeskDeletedRecord is a line of backups/desk-deleted.jsonl: what one delete removed.
// At is the time of the delete as the activity row has it, so that the row's restore
// finds its record (RestoreActivity).
type DeskDeletedRecord struct {
	At   string `json:"at"`
	By   string `json:"by"`
	Kind string `json:"kind"` // "task", "project", "comment", "anchored" (what is placed on an Asana task)
	GID  string `json:"gid"`
	// TaskGID is a deleted comment's task (the target of its activity row).
	TaskGID string             `json:"task_gid,omitempty"`
	Rows    readmodel.DeskRows `json:"rows"`
}

// Name is the name of what the record removed: the project's, or the task's (a comment's
// task's), or the Asana task's whose placed things it removed.
func (r DeskDeletedRecord) Name() string {
	switch {
	case r.Kind == "anchored" && len(r.Rows.Anchors) > 0:
		return r.Rows.Anchors[0].Name
	case len(r.Rows.Projects) > 0:
		return r.Rows.Projects[0].Name
	case len(r.Rows.Tasks) > 0:
		return r.Rows.Tasks[0].Name
	}
	return ""
}

// deskOverwrittenRecord is a line of backups/desk-overwritten.jsonl: a task as it was
// before a change overwrote it (Kind "overwritten"), or what could not be saved (Kind
// "not_saved", with why).
type deskOverwrittenRecord struct {
	At     string                 `json:"at"`
	By     string                 `json:"by"`
	Kind   string                 `json:"kind"`
	What   string                 `json:"what"` // "task", "comment"
	GID    string                 `json:"gid"`
	Reason string                 `json:"reason,omitempty"`
	Task   *readmodel.DeskTaskRow `json:"task,omitempty"`
	Given  any                    `json:"given,omitempty"`
}

// ViewsKeptFile is the file in BackupDir that keeps the named views (views.toml) the CLI
// and the MCP server overwrite or delete (Issue #255), a ViewKeptRecord a line.
const ViewsKeptFile = "views-kept.jsonl"

// ViewKeptRecord is a line of backups/views-kept.jsonl: a view as it was before it was
// overwritten (Kind "overwritten") or deleted ("deleted"), and who did it.
type ViewKeptRecord struct {
	At   string              `json:"at"`
	By   string              `json:"by"`
	Kind string              `json:"kind"`
	View readmodel.SavedView `json:"view"`
}

// KeepView keeps the view v before it is overwritten or deleted (kind ViewKeptOverwritten
// or ViewKeptDeleted): it is Views.Keep for the CLI and the MCP server. An error (no
// BackupDir, a line not written whole) keeps the view from being changed.
func (d *Desk) KeepView(kind string, v readmodel.SavedView) error {
	if d == nil || d.Store == nil {
		return errNoDesk
	}
	_, err := d.keepLine(ViewsKeptFile, ViewKeptRecord{At: deskTime(d.Clock()), By: d.By, Kind: kind, View: v})
	return err
}

// keepLine appends v as one JSON line to the file name in BackupDir.
func (d *Desk) keepLine(name string, v any) (string, error) {
	line, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return d.Store.DeskAppendBackup(d.BackupDir, name, line)
}

func (d *Desk) keepOverwritten(g string, before readmodel.DeskTaskRow, now time.Time) (string, error) {
	return d.keepLine(DeskOverwrittenFile, deskOverwrittenRecord{
		At: deskTime(now), By: d.By, Kind: "overwritten", What: "task", GID: g, Task: &before,
	})
}

// deskChanges is c as a backup line keeps it: the changes given (not the unset ones),
// named as the columns.
func deskChanges(c desk.TaskChanges) map[string]any {
	out := map[string]any{}
	for k, v := range map[string]*string{"name": c.Name, "notes_md": c.NotesMD, "due_on": c.DueOn, "start_on": c.StartOn} {
		if v != nil {
			out[k] = *v
		}
	}
	if c.Completed != nil {
		out["completed"] = *c.Completed
	}
	return out
}

// DeskDeleted is what a delete removed, and the file it was kept in.
type DeskDeleted struct {
	Rows       readmodel.DeskRows
	BackupPath string
}

// keeper is the keep function of a delete: it writes the record of kind for g at now.
func (d *Desk) keeper(kind, g, task string, now time.Time, path *string) func(readmodel.DeskRows) error {
	return func(rows readmodel.DeskRows) error {
		p, err := d.keepLine(DeskDeletedFile, DeskDeletedRecord{At: deskTime(now), By: d.By, Kind: kind, GID: g, TaskGID: task, Rows: rows})
		*path = p
		return err
	}
}

// PlanDeleteTask returns what DeleteTask would remove (the task, its subtasks and their
// comments), writing nothing.
func (d *Desk) PlanDeleteTask(ctx context.Context, g string) (readmodel.DeskRows, error) {
	if d == nil || d.Store == nil {
		return readmodel.DeskRows{}, errNoDesk
	}
	rows, err := d.Store.DeskTaskDeletion(ctx, g)
	return d.checkAgentDelete(ctx, rows, err)
}

// checkAgentDelete is rows, or why d's writer may not delete them (an agent, a task the
// user must check; Issue #296): a dry run says what the delete would refuse.
func (d *Desk) checkAgentDelete(ctx context.Context, rows readmodel.DeskRows, err error) (readmodel.DeskRows, error) {
	if err != nil {
		return rows, err
	}
	if err := d.Store.DeskCheckAgentDelete(ctx, d.By, rows.Tasks); err != nil {
		return readmodel.DeskRows{}, err
	}
	return rows, nil
}

// DeleteTask deletes a local-only task with its subtasks and comments, after keeping them
// in backups/desk-deleted.jsonl (when that fails, nothing is deleted). Something being
// sent to Asana is not deleted.
func (d *Desk) DeleteTask(ctx context.Context, g string) (DeskDeleted, error) {
	return d.DeleteTaskShown(ctx, g, readmodel.DeleteAll)
}

// DeleteTaskShown is DeleteTask for a task the user was told that subtasks subtasks
// (counted with theirs) go with: with more by now nothing is deleted
// (readmodel.ErrMoreSubtasks).
func (d *Desk) DeleteTaskShown(ctx context.Context, g string, subtasks int) (DeskDeleted, error) {
	if err := d.ready(); err != nil {
		return DeskDeleted{}, err
	}
	now := d.Clock()
	var out DeskDeleted
	rows, err := d.Store.DeskDeleteTaskShown(ctx, g, d.By, subtasks, now, d.keeper("task", g, "", now, &out.BackupPath))
	out.Rows = rows
	return out, err
}

// PlanDeleteProject returns what DeleteProject would remove, writing nothing.
func (d *Desk) PlanDeleteProject(ctx context.Context, g string) (readmodel.DeskRows, error) {
	if d == nil || d.Store == nil {
		return readmodel.DeskRows{}, errNoDesk
	}
	rows, err := d.Store.DeskProjectDeletion(ctx, g)
	return d.checkAgentDelete(ctx, rows, err)
}

// DeleteProject deletes a local-only project with its sections, tasks and comments, kept
// first as DeleteTask keeps them.
func (d *Desk) DeleteProject(ctx context.Context, g string) (DeskDeleted, error) {
	return d.DeleteProjectShown(ctx, g, readmodel.DeleteAll)
}

// DeleteProjectShown is DeleteProject for a project the user was told that tasks tasks
// (subtasks too) go with: with more by now nothing is deleted (readmodel.ErrMoreTasks).
func (d *Desk) DeleteProjectShown(ctx context.Context, g string, tasks int) (DeskDeleted, error) {
	if err := d.ready(); err != nil {
		return DeskDeleted{}, err
	}
	now := d.Clock()
	var out DeskDeleted
	rows, err := d.Store.DeskDeleteProjectShown(ctx, g, d.By, tasks, now, d.keeper("project", g, "", now, &out.BackupPath))
	out.Rows = rows
	return out, err
}

// DeleteComment deletes a comment of a local-only task, kept first as DeleteTask keeps it.
func (d *Desk) DeleteComment(ctx context.Context, g string) (DeskDeleted, error) {
	return d.deleteComment(ctx, g, nil)
}

// deleteComment is DeleteComment, done only while the comment is expect (nil: whatever it
// is), for a delete with a confirm token (Issue #191).
func (d *Desk) deleteComment(ctx context.Context, g string, expect *readmodel.CommentExpect) (DeskDeleted, error) {
	if err := d.ready(); err != nil {
		return DeskDeleted{}, err
	}
	plan, err := d.Store.DeskCommentDeletion(ctx, g)
	if err != nil {
		return DeskDeleted{}, err
	}
	task := ""
	if len(plan.Comments) > 0 {
		task = plan.Comments[0].TaskGID
	}
	now := d.Clock()
	var out DeskDeleted
	rows, err := d.Store.DeskDeleteCommentExpect(ctx, g, d.By, expect, now, d.keeper("comment", g, task, now, &out.BackupPath))
	out.Rows = rows
	return out, err
}

// DeleteAnchored deletes everything placed on Asana task g (its local-only subtasks and
// its thread) at once, kept first as DeleteTask keeps them (one record, put back at once).
func (d *Desk) DeleteAnchored(ctx context.Context, g string) (DeskDeleted, error) {
	if err := d.ready(); err != nil {
		return DeskDeleted{}, err
	}
	now := d.Clock()
	var out DeskDeleted
	rows, err := d.Store.DeskDeleteAnchored(ctx, g, d.By, now, d.keeper("anchored", g, "", now, &out.BackupPath))
	out.Rows = rows
	return out, err
}

// Deleted returns the records of backups/desk-deleted.jsonl, newest first. A line that
// cannot be read is skipped (the file is the user's too).
func (d *Desk) Deleted(ctx context.Context) ([]DeskDeletedRecord, error) {
	if d == nil || d.Store == nil {
		return nil, errNoDesk
	}
	lines, err := d.Store.DeskReadBackup(d.BackupDir, DeskDeletedFile)
	if err != nil {
		return nil, err
	}
	var out []DeskDeletedRecord
	for _, l := range slices.Backward(lines) {
		var r DeskDeletedRecord
		if termsafe.Unmarshal(l, &r) != nil || r.GID == "" {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// Restore puts back the newest deleted thing (task, project or comment) whose gid is g,
// with the same gids: in its project, section and parent when they are still there, else
// in the default project (作業メモ) or the first section, or as a top-level task
// (readmodel.DeskRestored.Moved). readmodel.ErrNotFound when nothing deleted has that gid.
func (d *Desk) Restore(ctx context.Context, g string) (readmodel.DeskRestored, error) {
	return d.restoreWhere(ctx, func(r DeskDeletedRecord) bool { return r.GID == g }, g)
}

// RestoreActivity puts back what the activity row a (a delete, as the TUI's 手元の動き
// shows it) removed. The record is the one written by that delete (same time); for an
// older one whose time does not match, the newest delete of the same thing.
func (d *Desk) RestoreActivity(ctx context.Context, a readmodel.DeskActivity) (readmodel.DeskRestored, error) {
	var kind string
	switch desk.Action(a.Action) {
	case desk.ActionDeleteTask:
		kind = "task"
	case desk.ActionDeleteProject:
		kind = "project"
	case desk.ActionDeleteComment:
		kind = "comment"
	case desk.ActionDeleteAnchored:
		kind = "anchored"
	default:
		return readmodel.DeskRestored{}, fmt.Errorf("activity %d (%s) is not a delete", a.ID, a.Action)
	}
	target := func(r DeskDeletedRecord) bool {
		if r.Kind != kind {
			return false
		}
		if kind == "comment" {
			return r.TaskGID == a.TargetGID
		}
		return r.GID == a.TargetGID
	}
	recs, err := d.Deleted(ctx)
	if err != nil {
		return readmodel.DeskRestored{}, err
	}
	for _, r := range recs {
		if target(r) && r.At == a.At {
			return d.restore(ctx, r)
		}
	}
	if kind == "comment" { // which comment of the task is not known without the time
		return readmodel.DeskRestored{}, fmt.Errorf("the deleted comment of activity %d: %w", a.ID, readmodel.ErrNotFound)
	}
	return d.restoreWhere(ctx, target, a.TargetGID)
}

func (d *Desk) restoreWhere(ctx context.Context, match func(DeskDeletedRecord) bool, what string) (readmodel.DeskRestored, error) {
	if err := d.ready(); err != nil {
		return readmodel.DeskRestored{}, err
	}
	recs, err := d.Deleted(ctx)
	if err != nil {
		return readmodel.DeskRestored{}, err
	}
	for _, r := range recs {
		if match(r) {
			return d.restore(ctx, r)
		}
	}
	return readmodel.DeskRestored{}, fmt.Errorf("nothing deleted is kept as %s in %s: %w", what, DeskDeletedFile, readmodel.ErrNotFound)
}

func (d *Desk) restore(ctx context.Context, r DeskDeletedRecord) (readmodel.DeskRestored, error) {
	if err := d.ready(); err != nil {
		return readmodel.DeskRestored{}, err
	}
	return d.Store.DeskRestore(ctx, r.Rows, d.By, d.Clock())
}

// Changed is what activity row id changed, field by field: what each was before and is now
// (Issue #329). Only for the user in the TUI (desk.CanUndoChange): the CLI and the MCP
// server never say what a text rewritten or removed was, nor that it is kept.
func (d *Desk) Changed(ctx context.Context, id int64) (readmodel.DeskChanged, error) {
	if d == nil || d.Store == nil {
		return readmodel.DeskChanged{}, errNoDesk
	}
	if !desk.CanUndoChange(d.By) {
		return readmodel.DeskChanged{}, desk.ErrUndoOnlyTUI
	}
	return d.Store.DeskActivityBefore(ctx, id)
}

// UndoChange puts back those of fields (readmodel.DeskField*) that activity row id changed
// and that nobody changed since; those that did change stay, and are told. Only the user in
// the TUI may. readmodel.ErrNoBefore when what they were is not kept.
func (d *Desk) UndoChange(ctx context.Context, id int64, fields []string) (readmodel.DeskUndone, error) {
	if err := d.ready(); err != nil {
		return readmodel.DeskUndone{}, err
	}
	if !desk.CanUndoChange(d.By) {
		return readmodel.DeskUndone{}, desk.ErrUndoOnlyTUI
	}
	return d.Store.DeskUndoChange(ctx, id, fields, d.By, d.Clock())
}

// DeskExport is what `asagao local export` writes: every local-only project with its
// sections, tasks (subtasks after the top-level tasks) and comments. The marks of what was
// sent to Asana are not in it.
type DeskExport struct {
	ExportedAt string              `json:"exported_at"`
	Projects   []DeskExportProject `json:"projects"`
	// Placed is what is placed on Asana tasks (Issue #151): their local-only subtasks and
	// threads, one entry for each task.
	Placed []DeskExportPlaced `json:"placed"`
}

// DeskExportPlaced is what is placed on one Asana task (Kind "task"): its local-only
// subtasks (with theirs, parents first) and the comments of them and of its thread, with
// the task's name as last known; or in one Asana project (Kind "project", Issue #151 段
// 2): its local-only tasks (top-level ones first) and their comments.
type DeskExportPlaced struct {
	Kind     string                     `json:"kind"`
	GID      string                     `json:"gid"`
	Name     string                     `json:"name"`
	Tasks    []readmodel.DeskTaskRow    `json:"tasks"`
	Comments []readmodel.DeskCommentRow `json:"comments"`
	// Fields are the tasks' local values of Asana's custom fields (段 3).
	Fields []readmodel.DeskFieldRow `json:"field_values,omitempty"`
}

// DeskExportProject is a project of DeskExport.
type DeskExportProject struct {
	Project  readmodel.DeskProjectRow   `json:"project"`
	Sections []readmodel.DeskSectionRow `json:"sections"`
	Tasks    []readmodel.DeskTaskRow    `json:"tasks"`
	Comments []readmodel.DeskCommentRow `json:"comments"`
	// Fields are local values its tasks kept when they were moved here from an Asana
	// project (fields they can no longer have, 段 3).
	Fields []readmodel.DeskFieldRow `json:"field_values,omitempty"`
	// Links are the Asana tasks listed in it by reference (Issue #313): where, and the name
	// as last seen; nothing else of the Asana task.
	Links []DeskExportLink `json:"links"`
}

// DeskExportLink is an Asana task listed in a local project by reference (Issue #313,
// design.md 8 章).
type DeskExportLink struct {
	TaskGID    string `json:"task_gid"`
	SectionGID string `json:"section_gid"`
	Position   int    `json:"position"`
	Name       string `json:"name"`
	CreatedBy  string `json:"created_by"`
	CreatedAt  string `json:"created_at"`
}

// Export returns everything on the desk as DeskExport, at the clock's time. It writes
// nothing (the entry point writes the file).
func (d *Desk) Export(ctx context.Context) (DeskExport, error) {
	if d == nil || d.Store == nil {
		return DeskExport{}, errNoDesk
	}
	rows, err := d.Store.DeskExport(ctx)
	if err != nil {
		return DeskExport{}, err
	}
	out := DeskExport{ExportedAt: d.Clock().UTC().Format(time.RFC3339), Projects: []DeskExportProject{}}
	at := map[string]int{}
	for _, p := range rows.Projects {
		at[p.GID] = len(out.Projects)
		out.Projects = append(out.Projects, DeskExportProject{Project: p, Sections: []readmodel.DeskSectionRow{},
			Tasks: []readmodel.DeskTaskRow{}, Comments: []readmodel.DeskCommentRow{}, Links: []DeskExportLink{}})
	}
	for _, l := range rows.Links {
		if i, ok := at[l.ProjectGID]; ok {
			out.Projects[i].Links = append(out.Projects[i].Links, DeskExportLink{TaskGID: l.TaskGID, SectionGID: l.SectionGID,
				Position: l.Position, Name: l.Name, CreatedBy: l.CreatedBy, CreatedAt: l.CreatedAt})
		}
	}
	taskProject := map[string]string{}
	for _, s := range rows.Sections {
		if i, ok := at[s.ProjectGID]; ok {
			out.Projects[i].Sections = append(out.Projects[i].Sections, s)
		}
	}
	for _, t := range rows.Tasks {
		if i, ok := at[t.ProjectGID]; ok {
			out.Projects[i].Tasks = append(out.Projects[i].Tasks, t)
			taskProject[t.GID] = t.ProjectGID
		}
	}
	// What hangs on Asana tasks: a task of no project is under its parent's anchor.
	out.Placed = []DeskExportPlaced{}
	placed := map[string]int{}
	for _, a := range rows.Anchors {
		placed[a.GID] = len(out.Placed)
		out.Placed = append(out.Placed, DeskExportPlaced{Kind: a.Kind, GID: a.GID, Name: a.Name,
			Tasks: []readmodel.DeskTaskRow{}, Comments: []readmodel.DeskCommentRow{}})
	}
	anchorOf := map[string]string{} // a placed task -> its Asana task
	for _, t := range rows.Tasks {
		if desk.IsAnchor(t.ProjectGID) { // placed in an Asana project (Issue #151 段 2)
			if i, ok := placed[t.ProjectGID]; ok {
				anchorOf[t.GID] = t.ProjectGID
				out.Placed[i].Tasks = append(out.Placed[i].Tasks, t)
			}
			continue
		}
		if t.ProjectGID != "" {
			continue
		}
		a := t.ParentGID
		if up, ok := anchorOf[a]; ok { // parents come first
			a = up
		}
		if i, ok := placed[a]; ok {
			anchorOf[t.GID] = a
			out.Placed[i].Tasks = append(out.Placed[i].Tasks, t)
		}
	}
	for _, c := range rows.Comments {
		if i, ok := at[taskProject[c.TaskGID]]; ok {
			out.Projects[i].Comments = append(out.Projects[i].Comments, c)
			continue
		}
		a := c.TaskGID
		if up, ok := anchorOf[a]; ok {
			a = up
		}
		if i, ok := placed[a]; ok {
			out.Placed[i].Comments = append(out.Placed[i].Comments, c)
		}
	}
	for _, f := range rows.Fields {
		if i, ok := at[taskProject[f.TaskGID]]; ok { // kept from where it was placed before
			out.Projects[i].Fields = append(out.Projects[i].Fields, f)
		} else if i, ok := placed[anchorOf[f.TaskGID]]; ok {
			out.Placed[i].Fields = append(out.Placed[i].Fields, f)
		}
	}
	return out, nil
}
