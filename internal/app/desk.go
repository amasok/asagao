package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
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
	DeskCheckDeleteSection(ctx context.Context, g string) (readmodel.SectionOf, error)

	DeskCreateTask(ctx context.Context, nt desk.NewTask, by string, now time.Time) (string, error)
	// With the local values of the fields of where it is placed (Issue #280).
	DeskCreateTaskFields(ctx context.Context, nt desk.NewTask, sets []readmodel.DeskFieldSet, by string, now time.Time) (string, error)
	DeskResolvePlacedField(ctx context.Context, nt desk.NewTask, arg string) (readmodel.CustomFieldView, error)
	DeskUpdateTask(ctx context.Context, g string, c desk.TaskChanges, by string, now time.Time,
		keep func(readmodel.DeskTaskRow) error) (*readmodel.DeskTaskRow, error)
	DeskMoveTask(ctx context.Context, g, project, section string, pos model.Position, by string, now time.Time) error
	DeskSetParent(ctx context.Context, g, parent string, pos model.Position, by string, now time.Time) error
	DeskTaskRecord(ctx context.Context, g string) (readmodel.DeskTaskRow, error)
	DeskPlaceNames(ctx context.Context, project, section string) (string, string, error)
	// The local values of custom fields (Issue #151 段 3).
	DeskResolveField(ctx context.Context, g, arg string) (readmodel.CustomFieldView, error)
	DeskSetField(ctx context.Context, g, fieldGID string, value any, by string, now time.Time) (string, error)
	DeskSetFields(ctx context.Context, g string, sets []readmodel.DeskFieldSet, by string, now time.Time) ([]string, error)
	DeskCheckFields(ctx context.Context, g string, sets []readmodel.DeskFieldSet, by string, now time.Time) error
	DeskHasFields(ctx context.Context, g string) (bool, error)

	DeskAddComment(ctx context.Context, task, textMD string, by string, now time.Time) (string, error)
	DeskEditComment(ctx context.Context, g, textMD string, by string, now time.Time) error
	// The same, written only while what a confirm token was made from is still there
	// (Issue #191), and what that is made from.
	DeskAddCommentExpect(ctx context.Context, task, textMD string, by string, expect *readmodel.CommentsMine, now time.Time) (string, error)
	DeskEditCommentExpect(ctx context.Context, g, textMD string, by string, expect *readmodel.CommentExpect, now time.Time) error
	DeskDeleteCommentExpect(ctx context.Context, g string, by string, expect *readmodel.CommentExpect, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskCommentRecord(ctx context.Context, g, by string, edit bool, now time.Time) (readmodel.DeskCommentRow, error)
	DeskCommentTarget(ctx context.Context, task, by string) (readmodel.CommentTarget, error)
	// "No reply needed" (Issue #326): only by the user in the TUI.
	DeskWaiveReply(ctx context.Context, shown readmodel.AwaitingReply, waive bool, by string, now time.Time) (readmodel.AwaitingReply, bool, error)

	DeskTaskDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	DeskProjectDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	DeskCommentDeletion(ctx context.Context, g string) (readmodel.DeskRows, error)
	// Whether by may delete the tasks (Issue #296): not one the user must check.
	DeskCheckAgentDelete(ctx context.Context, by string, tasks []readmodel.DeskTaskRow) error
	DeskDeleteTaskShown(ctx context.Context, g string, by string, shown int, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskDeleteProjectShown(ctx context.Context, g string, by string, shown int, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskDeleteComment(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskDeleteAnchored(ctx context.Context, g string, by string, now time.Time, keep func(readmodel.DeskRows) error) (readmodel.DeskRows, error)
	DeskRestore(ctx context.Context, rows readmodel.DeskRows, by string, now time.Time) (readmodel.DeskRestored, error)
	DeskExport(ctx context.Context) (readmodel.DeskRows, error)
	// What an activity row changed, and putting it back (Issue #329): only by the user in
	// the TUI.
	DeskActivityBefore(ctx context.Context, id int64) (readmodel.DeskChanged, error)
	DeskUndoChange(ctx context.Context, id int64, fields []string, by string, now time.Time) (readmodel.DeskUndone, error)

	// Asana tasks listed in local projects by reference (Issue #313).
	DeskLink(ctx context.Context, tasks []string, project, section string, by string, now time.Time) (readmodel.DeskLinkResult, error)
	DeskMoveLink(ctx context.Context, task, project, section string, by string, now time.Time) (bool, error)
	DeskUnlink(ctx context.Context, tasks []string, project string, by string, now time.Time) ([]readmodel.DeskLinkRow, []string, error)
	DeskEditLinks(ctx context.Context, task string, adds []readmodel.LinkPlace, removes []string, by string, now time.Time) ([]readmodel.DeskLinkResult, []readmodel.DeskLinkRow, error)
	DeskCheckEditLinks(ctx context.Context, task string, adds []readmodel.LinkPlace, removes []string, by string, now time.Time) error
	DeskLinkedProjectsOf(ctx context.Context, task string) ([]readmodel.LocalProjectRef, error)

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
	// GitHub is what a send to GitHub needs (its projects, its outbox; nil: none).
	GitHub *GitHubFields
	// AgentSend reads [local] agent_send again (at every send by an agent by itself,
	// Issue #151 段 4): false refuses them. Nil: allowed.
	AgentSend func() (bool, error)
	// AgentFooter reads [write] agent_comment_footer again (Issue #248): the line an
	// agent's comments sent to Asana end with ({by} not filled in; nil or "": none).
	AgentFooter func() (string, error)
	// SendWarnWords reads [local] send_warn_words again, at every preview of a send (Issue
	// #328; nil: none); Fold is Ports.Fold (warnwords.go).
	SendWarnWords func() ([]string, error)
	Fold          func(string) string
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
	// CLI is Msg in the CLI's words (CLIText, an i18n.Errorf said in the CLI's language);
	// nil for Msg itself.
	CLI error
	// TUI is Msg in the TUI's words (saying why, TUIText) for the refusals of CreateHere,
	// its quick add; nil: the TUI says only that local-only data cannot.
	TUI error
}

// Error is MCP's words. The gid is the agent's, so the text has no terminal control
// characters (Issue #201): MCP's refusal before a tool (receive) writes it as it is.
func (e *DeskUnsupportedError) Error() string { return termsafe.String(e.words()) }

func (e *DeskUnsupportedError) words() string {
	switch {
	case e.Msg != "":
		return e.Msg
	case len(e.Fields) > 0:
		what, kind := e.What, capability.Task
		if what == "" {
			what = "task"
		}
		if what == "project" {
			kind = capability.Project
		}
		supported := Capabilities(gid.PlaceDesk).Fields(kind)
		return fmt.Sprintf("%s %s: %s cannot be set on a local-only %s (supported: %s); send_to_asana it first",
			what, e.GID, strings.Join(e.Fields, ", "), what, strings.Join(supported, ", "))
	default:
		return fmt.Sprintf("%s works on Asana only; %s is local-only (send_to_asana it first)", e.Op, e.GID)
	}
}

func (e *DeskUnsupportedError) Unwrap() error { return ErrDeskUnsupported }

// CLIText is the refusal in the CLI's words (Issue #118): Error names MCP's tools
// (send_to_asana, ...), which the CLI does not have.
func (e *DeskUnsupportedError) CLIText(l i18n.Lang) string {
	switch {
	case e.Msg != "":
		if e.CLI != nil {
			return i18n.Message(l, e.CLI)
		}
		return e.Msg
	case len(e.Fields) > 0:
		kind, t := capability.Task, tDeskTaskFields
		if e.What == "project" {
			kind, t = capability.Project, tDeskProjectFields
		}
		supported := Capabilities(gid.PlaceDesk).Fields(kind)
		return t.F(l, e.GID, cliFields(l, kind, e.Fields), cliFields(l, kind, supported))
	default:
		return tDeskAsanaOnly.F(l, e.GID)
	}
}

// TUIText is the refusal in the TUI's words, in l ("" when it has none: the TUI then says
// only that local-only data cannot).
func (e *DeskUnsupportedError) TUIText(l i18n.Lang) string {
	if e.TUI == nil {
		return ""
	}
	return i18n.Message(l, e.TUI)
}

// cliTaskFields and cliProjectFields are the fields as the CLI says them: the flag that
// sets one, else its name in words (not MCP's arguments: due_on, start_on, ...).
var (
	cliTaskFields = map[string]i18n.Text{
		capability.FieldName: tFieldName, capability.FieldNotes: tFlagNotes, capability.FieldCompleted: tFieldCompleted,
		capability.FieldDueOn: tFlagDue, capability.FieldStartOn: tFlagStart,
		capability.FieldAssignee: tFieldAssignee, capability.FieldTags: tFieldTags, capability.FieldFollowers: tFieldFollowers,
		capability.FieldLiked: tFieldLiked, capability.FieldProjects: tFieldProjects, capability.FieldResourceSubtype: tFieldSubtype,
		capability.FieldCustomType: tFieldCustomType, capability.FieldCustomTypeStatus: tFieldCustomTypeStatus,
		capability.FieldApprovalStatus: tFieldApproval, capability.FieldDependencies: tFieldDependencies,
		capability.FieldDependents: tFieldDependents, capability.FieldCustomFields: tFieldCustomFields,
	}
	cliProjectFields = map[string]i18n.Text{
		capability.FieldName: tFlagName, capability.FieldNotes: tFlagNotes, capability.FieldColor: tFlagColor,
		capability.FieldArchived: tFieldArchived, capability.FieldOwner: tFlagOwner, capability.FieldMembers: tFieldMembers,
		capability.FieldDueOn: tFlagDue, capability.FieldStartOn: tFlagStart,
	}
)

// cliFields is fields of kind k as the CLI says them in l, joined.
func cliFields(l i18n.Lang, k capability.Kind, fields []string) string {
	words := cliTaskFields
	if k == capability.Project {
		words = cliProjectFields
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		w := f
		if t, ok := words[f]; ok {
			w = t.In(l)
		}
		if !slices.Contains(out, w) { // dependencies and dependents are one command's
			out = append(out, w)
		}
	}
	return strings.Join(out, tListSep.In(l))
}

// fieldWords is cliFields as an argument of i18n.Errorf: it is an error only so that the
// error writes it in the language of whoever shows it (Localize).
type fieldWords struct {
	kind   capability.Kind
	fields []string
}

func (f fieldWords) Error() string               { return f.Localize(i18n.Default()) }
func (f fieldWords) Localize(l i18n.Lang) string { return cliFields(l, f.kind, f.fields) }

// joined is items (data: names) joined by sep in the language of whoever shows it, as an
// argument of i18n.Errorf (as fieldWords).
type joined struct {
	items []string
	sep   i18n.Text
}

func (j joined) Error() string               { return j.Localize(i18n.Default()) }
func (j joined) Localize(l i18n.Lang) string { return strings.Join(j.items, j.sep.In(l)) }

// textList is words joined, as an argument of i18n.Errorf (as fieldWords).
type textList []i18n.Text

func (t textList) Error() string { return t.Localize(i18n.Default()) }
func (t textList) Localize(l i18n.Lang) string {
	out := make([]string, len(t))
	for i, w := range t {
		out[i] = w.In(l)
	}
	return strings.Join(out, tListSep.In(l))
}

// CLIWorded is an error whose own words are MCP's (its tools and arguments, in English):
// CLIText says it in the CLI's (its commands and flags), in l. The CLI shows that instead
// (Issue #118).
type CLIWorded interface {
	error
	CLIText(l i18n.Lang) string
}

// wordedError is an error with words for the CLI (CLIWorded), still matching what err
// matches. msg is MCP's words (English, as MCP's tools are); cli is an i18n.Errorf, said
// in the CLI's language.
type wordedError struct {
	msg string
	cli error
	err error
}

func (e *wordedError) Error() string              { return e.msg }
func (e *wordedError) CLIText(l i18n.Lang) string { return i18n.Message(l, e.cli) }
func (e *wordedError) Unwrap() error              { return e.err }

// worded is the error msg (MCP's words), cli in the CLI's (an i18n.Errorf), wrapping err
// (nil: none).
func worded(err error, cli error, msg string) error {
	return &wordedError{msg: msg, cli: cli, err: err}
}

// needOp refuses a gid whose place lacks op, for a use case (named name in the error) that
// needs it: a desk: gid given to a use case that works on Asana only.
func needOp(op capability.Op, name string, gids ...string) error {
	for _, g := range gids {
		if !CapabilitiesOf(g).Can(op) {
			return &DeskUnsupportedError{Op: name, GID: g}
		}
	}
	return nil
}

// deskCross is the refusal of an operation across the desk and Asana: cli is it in the
// CLI's words (CLIText, an i18n.Errorf).
func deskCross(cli error, format string, args ...any) error {
	return &DeskUnsupportedError{Msg: fmt.Sprintf(format, args...), CLI: cli}
}

// DeskNotSavedError reports a change to a local-only task or comment that could not be
// saved (it was deleted, or is being sent to Asana): what was given was written to Path
// (backups/desk-overwritten.jsonl) first, so that nothing typed is lost.
type DeskNotSavedError struct {
	Err  error
	Path string
}

func (e *DeskNotSavedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *DeskNotSavedError) Localize(l i18n.Lang) string {
	if e.Path == "" {
		return tDeskNotSaved.F(l, i18n.Message(l, e.Err))
	}
	return tDeskNotSavedKept.F(l, i18n.Message(l, e.Err), e.Path)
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

// CheckDeleteSection is DeleteSection's checks without the delete (a dry run): the
// section with its project. It writes nothing.
func (d *Desk) CheckDeleteSection(ctx context.Context, g string) (readmodel.SectionOf, error) {
	if err := d.ready(); err != nil {
		return readmodel.SectionOf{}, err
	}
	return d.Store.DeskCheckDeleteSection(ctx, g)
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

// CreateTaskFields is CreateTask with the local values fields (resolved for where the task
// is placed, Issue #280), written with the task: both, or neither.
func (d *Desk) CreateTaskFields(ctx context.Context, nt desk.NewTask, fields []FieldValue) (string, error) {
	if len(fields) == 0 {
		return d.CreateTask(ctx, nt)
	}
	sets, err := d.fieldSets(fields)
	if err != nil {
		return "", err
	}
	return d.Store.DeskCreateTaskFields(ctx, nt, sets, d.By, d.Clock())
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
// still saved with c, and what it was is kept in backups/desk-overwritten.jsonl in the
// same transaction (as a delete keeps what it removes), so a change written between the
// read and the save is kept too, and nothing is saved when it cannot be kept: the caller
// tells the user, it does not ask. When the task cannot be saved (deleted, or being or
// already sent to Asana), c is kept in the same file and the error is a
// *DeskNotSavedError with its path.
func (d *Desk) UpdateTask(ctx context.Context, g string, c desk.TaskChanges) (DeskSaved, error) {
	if err := d.ready(); err != nil {
		return DeskSaved{}, err
	}
	now := d.Clock()
	var out DeskSaved
	var keepErr error
	keep := func(before readmodel.DeskTaskRow) error {
		out.BackupPath, keepErr = d.keepOverwritten(g, before, now)
		return keepErr
	}
	before, err := d.Store.DeskUpdateTask(ctx, g, c, d.By, now, keep)
	if keepErr != nil {
		return DeskSaved{}, i18n.Errorf(tDeskKeepFailed, keepErr)
	}
	if err != nil {
		return DeskSaved{}, d.notSaved(g, "task", deskChanges(c), err, now)
	}
	out.Overwritten = before != nil // kept by keep, in the transaction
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
	return d.addComment(ctx, task, md, nil)
}

// AddCommentExpect is AddComment written only while d.By's comments on task are still
// expect (Query.CommentsMine): else readmodel.ErrCommentChanged, and nothing is written.
// The Chrome extension's host adds with it, so that a message sent twice adds one comment
// (Issue #436).
func (d *Desk) AddCommentExpect(ctx context.Context, task, md string, expect readmodel.CommentsMine) (string, error) {
	return d.addComment(ctx, task, md, &expect)
}

// addComment is AddComment, written only while d.By's comments on task are expect's (nil:
// whatever they are), for a write with a confirm token (Issue #191).
func (d *Desk) addComment(ctx context.Context, task, md string, expect *readmodel.CommentsMine) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	now := d.Clock()
	g, err := d.Store.DeskAddCommentExpect(ctx, task, md, d.By, expect, now)
	if err != nil {
		return "", d.notSaved(task, "comment", map[string]string{"text_md": md}, err, now)
	}
	return g, nil
}

// EditComment replaces the text (Markdown) of a comment of a local-only task. As
// AddComment, a text that cannot be saved is kept first.
func (d *Desk) EditComment(ctx context.Context, g, md string) error {
	return d.editComment(ctx, g, md, nil)
}

// editComment is EditComment, written only while the comment is expect (nil: whatever it
// is), for a write with a confirm token (Issue #191).
func (d *Desk) editComment(ctx context.Context, g, md string, expect *readmodel.CommentExpect) error {
	if err := d.ready(); err != nil {
		return err
	}
	now := d.Clock()
	if err := d.Store.DeskEditCommentExpect(ctx, g, md, d.By, expect, now); err != nil {
		return d.notSaved(g, "comment", map[string]string{"text_md": md}, err, now)
	}
	return nil
}

// WaiveReply says that the agent's comment shown (as an awaiting list, or an earlier
// WaiveReply, gave it) needs no reply, or (waive false) that it does after all. Only the
// user in the TUI may (desk.CanWaiveReply); the CLI and the MCP server have no way to. When
// the conversation has gone on since (a new comment, or that one edited), nothing is
// written and changed is true: read it again. Else it returns the comment as it is now.
func (d *Desk) WaiveReply(ctx context.Context, shown readmodel.AwaitingReply, waive bool) (now readmodel.AwaitingReply, changed bool, err error) {
	if err := d.ready(); err != nil {
		return shown, false, err
	}
	if !desk.CanWaiveReply(d.By) {
		return shown, false, desk.ErrOnlyTUI
	}
	return d.Store.DeskWaiveReply(ctx, shown, waive, d.By, d.Clock())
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
		return i18n.Errorf(tDeskNotKeptEither, &DeskNotSavedError{Err: err}, kerr)
	}
	return &DeskNotSavedError{Err: err, Path: path}
}

// deskTime formats a time as the desk's rows have it (RFC 3339 in UTC, with nanoseconds),
// so that a backup's time matches the activity row of the same write.
func deskTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
