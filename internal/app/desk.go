package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local-only (desk) use cases of Issue #99: projects, sections, tasks and comments
// kept on this computer and never sent to Asana (design.md 2 章). Desk writes them through
// the store's Desk* functions, which never touch the cache nor the outbox. The use cases
// that write Asana (Tasks, TaskOps, Comments, Sections, Projects) hand a desk: gid to Desk
// themselves (desk_route.go), so the entry points do not branch.

// DeskStore is the part of the store the desk use cases need. *store.Store satisfies it.
type DeskStore interface {
	DeskCreateProject(ctx context.Context, p desk.NewProject, by string, now time.Time) (string, error)
	DeskUpdateProject(ctx context.Context, g string, c desk.ProjectChanges, by string, now time.Time) error
	DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error)
	DeskProject(ctx context.Context, g string) (readmodel.ProjectView, error)
	DeskDefaultProject(ctx context.Context, by string, now time.Time) (string, error)

	DeskCreateSection(ctx context.Context, project, name string, pos model.Position, by string, now time.Time) (string, error)
	DeskRenameSection(ctx context.Context, g, name string, by string, now time.Time) error
	DeskMoveSection(ctx context.Context, g string, pos model.Position, by string, now time.Time) error
	DeskDeleteSection(ctx context.Context, g string, by string, now time.Time) error

	DeskCreateTask(ctx context.Context, nt desk.NewTask, by string, now time.Time) (string, error)
	DeskUpdateTask(ctx context.Context, g string, c desk.TaskChanges, by string, now time.Time) (*readmodel.DeskTaskRow, error)
	DeskMoveTask(ctx context.Context, g, project, section string, pos model.Position, by string, now time.Time) error
	DeskSetParent(ctx context.Context, g, parent string, pos model.Position, by string, now time.Time) error
	DeskTaskRecord(ctx context.Context, g string) (readmodel.DeskTaskRow, error)

	DeskAddComment(ctx context.Context, task, textMD string, by string, now time.Time) (string, error)
	DeskEditComment(ctx context.Context, g, textMD string, by string, now time.Time) error

	DeskTaskDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	DeskProjectDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	DeskCommentDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	DeskDeleteTask(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskDeleteProject(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskDeleteComment(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskRestore(ctx context.Context, rows readmodel.DeskRows, by string, now time.Time) (readmodel.DeskRestored, error)
	DeskExport(ctx context.Context) (readmodel.DeskRows, error)

	// The backups (backups/desk-deleted.jsonl, desk-overwritten.jsonl): lines appended
	// (0600, synced) and read back.
	DeskAppendBackup(dir, name string, line []byte) (string, error)
	DeskReadBackup(dir, name string) ([][]byte, error)

	// Sending to Asana and copying from it (desk_send.go).
	DeskSendStore
}

// Desk is the use cases on the local-only projects, sections, tasks and comments. By is
// who writes (desk.ByTUI, desk.ByCLI or desk.ByCLIAgent, desk.ByMCPClient(name)), as the
// entry point says it (UseCases.WithDesk); BackupDir is where what is deleted or
// overwritten is kept (<data>/asagao/backups, as the reset's backups).
type Desk struct {
	Store     DeskStore
	Clock     Clock
	By        string
	BackupDir string
	// Text converts the Markdown of what is sent to Asana (descriptions, comments).
	Text RichText
}

// The files in BackupDir.
const (
	DeskDeletedFile     = "desk-deleted.jsonl"
	DeskOverwrittenFile = "desk-overwritten.jsonl"
)

// errNoDesk: a use case was made without the desk (a test's own struct).
var errNoDesk = errors.New("local-only (desk:) data is not available here")

// errNoActor: the entry point did not say who writes (UseCases.WithDesk).
var errNoActor = errors.New("local-only (desk:) writes need who writes them (UseCases.WithDesk)")

func (d *Desk) ready() error {
	if d == nil || d.Store == nil {
		return errNoDesk
	}
	if d.By == "" {
		return errNoActor
	}
	return nil
}

// ErrDeskUnsupported is what every refusal of something local-only data does not have
// wraps (*DeskUnsupportedError): an Asana-only field or use case given a desk: gid, or an
// operation across the desk and Asana.
var ErrDeskUnsupported = errors.New("not available for local-only (desk:) data")

// DeskUnsupportedError says what local-only data does not have, in the words of
// design.md 3 章 (エラー文):
//
//   - Fields set: "task desk:…: assignee, tags cannot be set on a local-only task
//     (supported: name, notes, completed, due_on, start_on); send_to_asana it first"
//   - Op set: "duplicate_task works on Asana only; desk:… is local-only (send_to_asana it first)"
//   - Msg set: Msg as it is (an operation across the desk and Asana, with what to use instead).
type DeskUnsupportedError struct {
	What   string // "task", "project"
	GID    string
	Fields []string
	Op     string
	Msg    string
}

func (e *DeskUnsupportedError) Error() string {
	switch {
	case e.Msg != "":
		return e.Msg
	case len(e.Fields) > 0:
		what, supported := e.What, desk.TaskFields
		if what == "" {
			what = "task"
		}
		if what == "project" {
			supported = desk.ProjectFields
		}
		return fmt.Sprintf("%s %s: %s cannot be set on a local-only %s (supported: %s); send_to_asana it first",
			what, e.GID, strings.Join(e.Fields, ", "), what, strings.Join(supported, ", "))
	default:
		return fmt.Sprintf("%s works on Asana only; %s is local-only (send_to_asana it first)", e.Op, e.GID)
	}
}

func (e *DeskUnsupportedError) Unwrap() error { return ErrDeskUnsupported }

// deskOnlyAsana refuses a desk: gid given to a use case that works on Asana only (op).
func deskOnlyAsana(op string, gids ...string) error {
	for _, g := range gids {
		if gid.IsDesk(g) {
			return &DeskUnsupportedError{Op: op, GID: g}
		}
	}
	return nil
}

// deskCross is the refusal of an operation across the desk and Asana.
func deskCross(format string, args ...any) error {
	return &DeskUnsupportedError{Msg: fmt.Sprintf(format, args...)}
}

// DeskNotSavedError reports a change to a local-only task or comment that could not be
// saved (it was deleted, or is being sent to Asana): what was given was written to Path
// (backups/desk-overwritten.jsonl) first, so that nothing typed is lost.
type DeskNotSavedError struct {
	Err  error
	Path string
}

func (e *DeskNotSavedError) Error() string {
	if e.Path == "" {
		return "保存できませんでした (" + e.Err.Error() + ")"
	}
	return "保存できませんでした (" + e.Err.Error() + ")。内容は " + e.Path + " に残しました"
}

func (e *DeskNotSavedError) Unwrap() error { return e.Err }

// --- projects ---

// CreateProject creates a local-only project (with one section) and returns its gid.
func (d *Desk) CreateProject(ctx context.Context, p desk.NewProject) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	if p.Color != "" {
		c, err := deskColor(p.Color)
		if err != nil {
			return "", &FieldError{Field: "color", Err: err}
		}
		p.Color = c
	}
	return d.Store.DeskCreateProject(ctx, p, d.By, d.Clock())
}

// UpdateProject changes a local-only project's name, notes (Markdown), color or archived
// state. A color is resolved as an Asana project's (project.NormalizeColor), so that the
// project can be sent to Asana as it is.
func (d *Desk) UpdateProject(ctx context.Context, g string, c desk.ProjectChanges) error {
	if err := d.ready(); err != nil {
		return err
	}
	if c.Color != nil {
		v, err := deskColor(*c.Color)
		if err != nil {
			return &FieldError{Field: "color", Err: err}
		}
		c.Color = &v
	}
	return d.Store.DeskUpdateProject(ctx, g, c, d.By, d.Clock())
}

// deskColor is a project color as the desk keeps it: Asana's name for it (so that the
// project can be sent as it is), "" for none.
func deskColor(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	c, err := project.NormalizeColor(s)
	if c == "none" {
		c = ""
	}
	return c, err
}

// DefaultProject returns the gid of the default local project (作業メモ), creating it
// when there is none.
func (d *Desk) DefaultProject(ctx context.Context) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	return d.Store.DeskDefaultProject(ctx, d.By, d.Clock())
}

// ResolveProject finds a local-only project by gid, exact name, or a unique part of its
// name (case does not matter), among the local-only projects only: readmodel.ErrNotFound
// for none, readmodel.ErrAmbiguous for more than one.
func (d *Desk) ResolveProject(ctx context.Context, arg string) (string, error) {
	if d == nil || d.Store == nil {
		return "", errNoDesk
	}
	ps, err := d.Store.DeskProjects(ctx)
	if err != nil {
		return "", err
	}
	return resolveDeskProject(ps, arg)
}

func resolveDeskProject(ps []readmodel.ProjectView, arg string) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", fmt.Errorf("local-only project %q: %w", arg, readmodel.ErrNotFound)
	}
	for _, p := range ps {
		if p.GID == arg || p.Name == arg {
			return p.GID, nil
		}
	}
	low := strings.ToLower(arg)
	var gids, names []string
	for _, p := range ps {
		if strings.Contains(strings.ToLower(p.Name), low) {
			gids, names = append(gids, p.GID), append(names, p.Name)
		}
	}
	switch len(gids) {
	case 0:
		return "", fmt.Errorf("local-only project %q: %w", arg, readmodel.ErrNotFound)
	case 1:
		return gids[0], nil
	}
	return "", fmt.Errorf("local-only project %q matches %s: %w", arg, strings.Join(names, ", "), readmodel.ErrAmbiguous)
}

// ResolveSection finds a section of the local-only project by gid or exact name.
func (d *Desk) ResolveSection(ctx context.Context, project, arg string) (string, error) {
	if d == nil || d.Store == nil {
		return "", errNoDesk
	}
	p, err := d.Store.DeskProject(ctx, project)
	if err != nil {
		return "", err
	}
	for _, s := range p.Sections {
		if s.GID == arg || s.Name == arg {
			return s.GID, nil
		}
	}
	return "", fmt.Errorf("section %q of local-only project %s: %w", arg, project, readmodel.ErrNotFound)
}

// --- sections ---

// CreateSection adds a section to a local-only project, before pos.Before or after
// pos.After (one of its sections), or at the end.
func (d *Desk) CreateSection(ctx context.Context, project, name string, pos model.Position) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	return d.Store.DeskCreateSection(ctx, project, name, pos, d.By, d.Clock())
}

// RenameSection renames a section of a local-only project.
func (d *Desk) RenameSection(ctx context.Context, g, name string) error {
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskRenameSection(ctx, g, name, d.By, d.Clock())
}

// MoveSection moves a section of a local-only project before pos.Before or after
// pos.After (another of its sections), or to the end.
func (d *Desk) MoveSection(ctx context.Context, g string, pos model.Position) error {
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskMoveSection(ctx, g, pos, d.By, d.Clock())
}

// DeleteSection deletes an empty section of a local-only project (not its last one).
func (d *Desk) DeleteSection(ctx context.Context, g string) error {
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskDeleteSection(ctx, g, d.By, d.Clock())
}

// --- tasks ---

// CreateTask creates a local-only task: a subtask of nt.ParentGID, or in nt.ProjectGID's
// section nt.SectionGID (its first one when ""), or with neither in the default project
// (作業メモ, made when there is none). NotesMD is Markdown, kept as it is.
func (d *Desk) CreateTask(ctx context.Context, nt desk.NewTask) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	return d.Store.DeskCreateTask(ctx, nt, d.By, d.Clock())
}

// DeskSaved is what UpdateTask did beyond saving: Overwritten when the task had changed
// since c.ReadChangedAt (another process wrote it), and the file what it overwrote was
// kept in (backups/desk-overwritten.jsonl).
type DeskSaved struct {
	Overwritten bool
	BackupPath  string
}

// UpdateTask changes fields of a local-only task. With c.ReadChangedAt (the task's
// ChangedAt when the caller read it, as the TUI's editor does), a task changed since is
// still saved with c, and what it was is kept in backups/desk-overwritten.jsonl first: the
// caller tells the user, it does not ask. When the task cannot be saved (deleted, or being
// or already sent to Asana), c is kept in the same file and the error is a
// *DeskNotSavedError with its path.
func (d *Desk) UpdateTask(ctx context.Context, g string, c desk.TaskChanges) (DeskSaved, error) {
	if err := d.ready(); err != nil {
		return DeskSaved{}, err
	}
	now := d.Clock()
	var out DeskSaved
	kept := ""
	if c.ReadChangedAt != "" && !c.Empty() {
		cur, err := d.Store.DeskTaskRecord(ctx, g)
		if err != nil {
			return DeskSaved{}, d.notSaved(g, "task", deskChanges(c), err, now)
		}
		if cur.ChangedAt != c.ReadChangedAt && cur.SentTo == "" {
			if out.BackupPath, err = d.keepOverwritten(g, cur, now); err != nil {
				return DeskSaved{}, fmt.Errorf("上書きされる内容を書き残せなかったため、保存していません: %w", err)
			}
			out.Overwritten, kept = true, cur.ChangedAt
		}
	}
	before, err := d.Store.DeskUpdateTask(ctx, g, c, d.By, now)
	if err != nil {
		return DeskSaved{}, d.notSaved(g, "task", deskChanges(c), err, now)
	}
	if before != nil && before.ChangedAt != kept { // changed again between the read and the write
		path, err := d.keepOverwritten(g, *before, now)
		if err != nil {
			return DeskSaved{}, fmt.Errorf("保存しましたが、上書きした内容を書き残せませんでした: %w", err)
		}
		out.Overwritten, out.BackupPath = true, path
	}
	return out, nil
}

// MoveTask moves a local-only task to section (of project; the first section when "")
// of a local-only project, before pos.Before or after pos.After (a task of that section),
// or to the end. project "" with a section is the section's project; both "" keep the
// task's project. A subtask becomes a top-level task.
func (d *Desk) MoveTask(ctx context.Context, g, project, section string, pos model.Position) error {
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskMoveTask(ctx, g, project, section, pos, d.By, d.Clock())
}

// SetParent makes a local-only task a subtask of parent (another local-only task), or a
// top-level task (parent ""), at pos among the parent's subtasks.
func (d *Desk) SetParent(ctx context.Context, g, parent string, pos model.Position) error {
	if err := d.ready(); err != nil {
		return err
	}
	return d.Store.DeskSetParent(ctx, g, parent, pos, d.By, d.Clock())
}

// --- comments ---

// AddComment adds a comment (Markdown) to a local-only task. When the task cannot take it
// (deleted, or being or already sent to Asana), the text is kept in
// backups/desk-overwritten.jsonl and the error is a *DeskNotSavedError.
func (d *Desk) AddComment(ctx context.Context, task, md string) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	now := d.Clock()
	g, err := d.Store.DeskAddComment(ctx, task, md, d.By, now)
	if err != nil {
		return "", d.notSaved(task, "comment", map[string]string{"text_md": md}, err, now)
	}
	return g, nil
}

// EditComment replaces the text (Markdown) of a comment of a local-only task. As
// AddComment, a text that cannot be saved is kept first.
func (d *Desk) EditComment(ctx context.Context, g, md string) error {
	if err := d.ready(); err != nil {
		return err
	}
	now := d.Clock()
	if err := d.Store.DeskEditComment(ctx, g, md, d.By, now); err != nil {
		return d.notSaved(g, "comment", map[string]string{"text_md": md}, err, now)
	}
	return nil
}

// notSaved keeps what could not be saved (in backups/desk-overwritten.jsonl) when err
// says the task or comment is gone or is no longer local-only, and returns the error for
// it. Other errors (an empty name, a bad date) are returned as they are: nothing was
// lost, the caller may fix the input.
func (d *Desk) notSaved(g, what string, content any, err error, now time.Time) error {
	if !errors.Is(err, readmodel.ErrNotFound) && !errors.Is(err, readmodel.ErrDeskSent) {
		return err
	}
	path, kerr := d.keepLine(DeskOverwrittenFile, deskOverwrittenRecord{
		At: deskTime(now), By: d.By, Kind: "not_saved", What: what, GID: g, Reason: err.Error(), Given: content,
	})
	if kerr != nil {
		return fmt.Errorf("%w (書き残すこともできませんでした: %v)", &DeskNotSavedError{Err: err}, kerr)
	}
	return &DeskNotSavedError{Err: err, Path: path}
}

// deskTime formats a time as the desk's rows have it (RFC 3339 in UTC, with nanoseconds),
// so that a backup's time matches the activity row of the same write.
func deskTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
