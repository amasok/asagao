package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The local-only (desk:) data of Issue #99 as the MCP tools see it (design.md 3 章): the
// tools that create, change, delete and list tasks, comments, sections and projects take
// desk: gids as they are (the use cases route them), the three new tools send a local task
// to Asana, copy an Asana task to the desk and delete a local project, and every other
// tool refuses local-only data before anything is asked of Asana.

// localOnlyOutput is the output of a write to local-only task taskGID ("" for none).
func (s *Server) localOnlyOutput(taskGID string) WriteOutput {
	return WriteOutput{TaskGID: taskGID, Sent: false, LocalOnly: true, Note: tNoteLocalOnly.In(s.Lang)}
}

// deskError words a change to the desk that could not be saved (*app.DeskNotSavedError:
// the task was deleted, or sent to Asana) for an agent: why, in English, and where what it
// gave was kept.
func deskError(err error) error {
	var ns *app.DeskNotSavedError
	if !errors.As(err, &ns) {
		return err
	}
	if ns.Path == "" {
		return ns.Err
	}
	return i18n.Errorf(tErrDeskKept, ns.Err, ns.Path)
}

// --- who writes ---

type actorKey struct{}

// maxClientName bounds the client's name as the desk records it (changed_by).
const maxClientName = 64

// usecases is the use cases for the call of ctx: the desk is written as the MCP client that
// called (mcp:<clientInfo.name>, as the middleware put it in ctx), with what it deletes
// or overwrites kept in BackupDir, and custom fields and comments on Asana are refused
// without a confirm token while one is required (require_confirm.go).
func (s *Server) usecases(ctx context.Context) *app.UseCases {
	return s.app.For(app.AgentCall{By: s.actor(ctx), BackupDir: s.BackupDir, RequireConfirm: s.RequireConfirm})
}

// clientActor is who the client of session ss writes as: "mcp:<name>" by the name it
// gave in initialize (clientInfo.name), "mcp" when it gave none.
func clientActor(ss *mcp.ServerSession) string {
	name := ""
	if ss != nil {
		if p := ss.InitializeParams(); p != nil && p.ClientInfo != nil {
			name = p.ClientInfo.Name
		}
	}
	name = strings.TrimSpace(termsafe.String(name))
	if r := []rune(name); len(r) > maxClientName {
		name = string(r[:maxClientName])
	}
	return desk.ByMCPClient(name)
}

// receive is the server's middleware for the calls of tools: it says who calls (the
// client's name, for the desk's changed_by), and refuses local-only data given to a tool
// that works on Asana only, before the tool asks Asana anything.
func (s *Server) receive(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if !ok {
			return next(ctx, method, req)
		}
		by := clientActor(call.Session)
		ctx = context.WithValue(ctx, actorKey{}, by)
		s.Audit.SetEntry(by)                                // the record's entry point: the client, as it named itself
		asanaURLArgs(call.Params)                           // Asana URLs as gids, before anything reads the arguments (Issue #239)
		if res := s.refusePullOnly(ctx, call); res != nil { // Issue #272
			return res, nil
		}
		if res := s.refuseApprovalHidden(ctx, call); res != nil { // Issue #314 (design.md 4)
			return res, nil
		}
		if res := s.refuseNotAllowed(ctx, call); res != nil {
			return res, nil
		}
		if res := s.refuseNotListed(ctx, call); res != nil { // Issue #314: last (design.md 3.2)
			return res, nil
		}
		if err := s.refuseDesk(ctx, call.Params); err != nil {
			return errorAnswer(err.Error()), nil
		}
		return next(ctx, method, req)
	}
}

// LocalOnlyHookTools lists the tools the hook may allow, sorted.
func LocalOnlyHookTools() []string { return slices.Sorted(maps.Keys(LocalOnlyHookRules)) }

// AllowLocalOnlyCall reports whether the call of toolName ("mcp__<server>__<tool>") with
// input works on the desk only, so that the hook may allow it (app.AllowLocalOnlyCall
// with LocalOnlyHookRules). prefix is the server's --tool-prefix (Issue #258): toolName is
// then "mcp__<server>__<prefix><tool>", and a name without it is not allowed. It is a
// ToolPrefix, so that only a value ParseToolPrefix took gets here.
func AllowLocalOnlyCall(server string, prefix ToolPrefix, toolName string, input map[string]any) bool {
	return app.AllowLocalOnlyCall(LocalOnlyHookRules, server, prefix.String(), toolName, input)
}

// deskTextArgs are the arguments of the tools that work on Asana only that hold text (a
// name, a status update, a brief, a file's path), not a gid: a "desk:" there is the
// user's words, not local-only data. Every other argument (a task, project, section, tag,
// team, goal, ... and the ones a tool adds later) that is a desk: gid is refused.
var deskTextArgs = map[string]bool{"name": true, "text": true, "title": true, "markdown": true, "path": true}

// refuseDesk returns the common error for a call of a tool that works on Asana only with
// a desk: gid, or with a project name that is a local-only project's (and no Asana
// project's); nil otherwise.
func (s *Server) refuseDesk(ctx context.Context, p *mcp.CallToolParamsRaw) error {
	if p == nil || deskTools[p.Name] || len(p.Arguments) == 0 {
		return nil
	}
	var args map[string]any
	if json.Unmarshal(p.Arguments, &args) != nil {
		return nil // the tool reports bad arguments itself
	}
	keys := slices.Sorted(maps.Keys(args)) // the same error for the same call
	for _, k := range keys {
		if deskTextArgs[k] {
			continue
		}
		for _, v := range stringArgs(args[k]) {
			if app.LocalOnly(v) {
				return &app.DeskUnsupportedError{Op: p.Name, GID: v}
			}
		}
	}
	if name, ok := args["project"].(string); ok && strings.TrimSpace(name) != "" {
		if g, local, err := s.query().ResolveProjectSide(ctx, name); err == nil && local {
			return &app.DeskUnsupportedError{Op: p.Name, GID: fmt.Sprintf("project %q (%s)", name, g)}
		}
	}
	return nil
}

// stringArgs is an argument's strings: the string, or the strings of a list.
func stringArgs(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// --- the new tools ---

func (s *Server) addDeskTools(srv *mcp.Server) {
	addTool(s, srv, specOf("send_to_asana"), &mcp.Tool{
		Description: "Send a local-only (desk:) task, with its subtasks, to Asana, where other people see it; or a local-only project " +
			"as a new Asana project with all of its tasks (online only). Use it only when the user asks, " +
			"and call it with dry_run first to show the user what would be sent, then with its confirm. " +
			"A task needs exactly one of project (with section), " +
			"parent or my_tasks; nothing is guessed, but a task placed in an Asana project or under an Asana task goes there " +
			"when none is given. Its local custom field values go where the destination has those fields; the others " +
			"(dropped_fields) and, unless with_subtask_fields, those of subtasks stay in its memo task. " +
			"moved lists where each desk: gid went (use those gids from then on); kept_local what stayed local. " +
			"Calling it again returns the first send."}, s.sendToAsana)
	addTool(s, srv, specOf("copy_to_local"), &mcp.Tool{
		Description: "Copy an Asana task, with its subtasks and comments (as Markdown), into a local-only project " +
			"(project, default \"作業メモ\" or \"Work notes\"), e.g. to work on notes about it. Asana is not changed. Returns the new desk: gid and " +
			"what could not be copied (dropped: attachments, assignee, tags, custom fields, ...)."}, s.copyToLocal)
	addTool(s, srv, specOf("delete_local_project"), &mcp.Tool{
		Description: "Delete a local-only (desk:) project with its sections, tasks and comments, on this computer only. " +
			"Only local-only projects are looked at (Asana projects are never matched, nor changed). Use it only when the user asks for it; " +
			"dry_run tells what would be deleted. What is deleted is kept in a backup the user can restore in the TUI. " +
			"A project with a task being sent to Asana is refused."}, s.deleteLocalProject)
}

type SendToAsanaInput struct {
	GID             string `json:"gid" jsonschema:"the task's gid (same as gid in get_task), or a project's: the local-only (desk:) task or project to send"`
	Project         string `json:"project,omitempty" jsonschema:"for a task: the Asana project (gid or name) to put it in"`
	Section         string `json:"section,omitempty" jsonschema:"for a task: section of project (gid or exact name; default: its first)"`
	Parent          string `json:"parent,omitempty" jsonschema:"for a task: the Asana task (gid) to make it a subtask of"`
	MyTasks         bool   `json:"my_tasks,omitempty" jsonschema:"for a task: put it in My Tasks (default workspace, assigned to me) instead of a project"`
	Team            string `json:"team,omitempty" jsonschema:"for a local-only project: the team (gid or name) of the Asana project it becomes"`
	IncludeSubtasks *bool  `json:"include_subtasks,omitempty" jsonschema:"send the task's subtasks too (default true; false keeps them local)"`
	IncludeComments bool   `json:"include_comments,omitempty" jsonschema:"send the comments too (default false: they stay local)"`
	DryRun          bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be sent (the tasks, the number of comments and how each starts); change nothing"`
	// Issue #313: the Asana tasks listed in the local project by reference.
	IncludeLinks bool `json:"include_links,omitempty" jsonschema:"for a local-only project: also put the Asana tasks it lists by reference into the new Asana project, in the section of the same name (default false: only taken off it)"`
	// Issue #151 段 4: the local values of the tasks that go as Asana subtasks.
	WithSubtaskFields bool `json:"with_subtask_fields,omitempty" jsonschema:"also send the local custom field values of tasks that become Asana subtasks, putting them in those fields' project too (default false: kept in the memo task)"`
	// Issue #442: what is sent is what the dry run told.
	Confirm string `json:"confirm,omitempty" jsonschema:"the dry run's confirm: sends only what it told (same arguments)"`
}

// asanaShown is what a dry run of send_to_asana told (Issue #442): the arguments it was
// called with, and the fingerprint of what the store read then (a task's, or a project's).
// A send with its confirm is let through only with those arguments, while the store reads
// the same (app.ErrDeskSendChanged otherwise).
type asanaShown struct {
	args    string // (asanaArgs)
	task    *app.DeskSendShown
	project *app.DeskProjectSendShown
}

// asanaArgs is a hash of in as a dry run and its send are compared: without dry_run and
// confirm, and with include_subtasks as what it means. A hash, for what a confirm keeps
// is bounded whatever the agent passed (maxConfirms).
func asanaArgs(in SendToAsanaInput) string {
	subtasks := in.IncludeSubtasks == nil || *in.IncludeSubtasks
	in.IncludeSubtasks, in.DryRun, in.Confirm = &subtasks, false, ""
	b, err := json.Marshal(in)
	if err != nil {
		panic(err) // (strings and booleans)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// confirmSend keeps what a dry run of in told (task or project) and returns its confirm.
func (s *Server) confirmSend(in SendToAsanaInput, task *app.DeskSendShown, project *app.DeskProjectSendShown) (string, error) {
	return s.asanaConfirms.put(confirm{task: in.GID,
		asana: &asanaShown{args: asanaArgs(in), task: task, project: project}}, s.Now())
}

// shownSend is what the dry run of in.Confirm told; an error when the confirm is not one
// given for this send (another task, other arguments, too old), nil without a confirm.
func (s *Server) shownSend(in SendToAsanaInput) (*asanaShown, error) {
	if in.Confirm == "" {
		return nil, nil
	}
	if in.DryRun {
		return nil, i18n.Errorf(tErrConfirmNotDryRun)
	}
	v, ok := s.asanaConfirms.peek(in.Confirm, in.GID, s.Now())
	if !ok || v.asana == nil {
		return nil, i18n.Errorf(tErrSendAsanaConfirm)
	}
	if asanaArgs(in) != v.asana.args {
		return nil, i18n.Errorf(tErrSendAsanaConfirm)
	}
	return v.asana, nil
}

type SendToAsanaOutput struct {
	// TaskGID is the Asana task the local task became (a local: gid until it is created
	// in Asana); ProjectGID the Asana project a local project became.
	TaskGID    string `json:"task_gid,omitempty"`
	ProjectGID string `json:"project_gid,omitempty"`
	// Sent is true when what was sent reached Asana; false while it waits for the next sync.
	answerSent
	answerNote
	// Moved is where each local task went; Kept what stayed on this computer (named so,
	// not KeptLocal: an entry point names no field that ends in Local, see archtest).
	Moved []readmodel.DeskMove `json:"moved"`
	Kept  []string             `json:"kept_local"`
	// Progress is how many of a local project's tasks are sent ("12/12").
	Progress string               `json:"progress,omitempty"`
	DryRun   *app.DeskSendPreview `json:"dry_run,omitempty"`
	// Confirm is a dry run's: given back with the same arguments, the send sends only
	// what the dry run told (Issue #442).
	Confirm string `json:"confirm,omitempty"`
	// DroppedFields are the local custom field values not sent (kept in the memo task);
	// SubtaskProjects the projects subtasks were put in to have theirs.
	DroppedFields   []readmodel.DeskDroppedField   `json:"dropped_fields,omitempty"`
	SubtaskProjects []readmodel.DeskSubtaskProject `json:"subtask_projects,omitempty"`
	// LinksAdded are the Asana tasks listed in a local project by reference put in the
	// Asana project too (include_links); LinksDropped how many were taken off without
	// that, not being in the cache (Issue #313).
	LinksAdded   []string `json:"links_added,omitempty"`
	LinksDropped int      `json:"links_dropped,omitempty"`
	answerApproval
}

func (s *Server) sendToAsana(ctx context.Context, _ *mcp.CallToolRequest, in SendToAsanaInput) (*mcp.CallToolResult, SendToAsanaOutput, error) {
	if !app.LocalOnly(in.GID) {
		return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendAsanaNotLocal, in.GID)
	}
	kind, err := s.query().DeskKind(ctx, in.GID)
	if err != nil {
		return nil, SendToAsanaOutput{}, err
	}
	shown, err := s.shownSend(in)
	if err != nil {
		return nil, SendToAsanaOutput{}, err
	}
	if kind == app.DeskKindProject {
		return s.sendProject(ctx, in, shown)
	}
	if in.Team != "" {
		return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendTaskTeam)
	}
	var taskShown *app.DeskSendShown
	if shown != nil {
		if shown.task == nil { // (a project's confirm: the gid is a task's now)
			return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendAsanaConfirm)
		}
		taskShown = shown.task
	}
	d := s.usecases(ctx).Desk(s.Now)
	var check app.DeskChecker // offline: nil (a typed nil would look online)
	if !in.DryRun {
		if syncer, err := s.asana(ctx); err == nil {
			check = syncer
		}
	}
	res, err := d.Send(ctx, app.DeskSendInput{GID: in.GID, Project: in.Project, Section: in.Section, Parent: in.Parent,
		MyTasks: in.MyTasks, IncludeSubtasks: in.IncludeSubtasks == nil || *in.IncludeSubtasks,
		IncludeComments: in.IncludeComments, DryRun: in.DryRun, WithSubtaskFields: in.WithSubtaskFields, Shown: taskShown}, check)
	if err != nil {
		return nil, SendToAsanaOutput{}, sendChangedErr(err)
	}
	if res.DryRun != nil {
		tok, err := s.confirmSend(in, res.DryRun.Shown, nil)
		if err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		return nil, SendToAsanaOutput{Moved: []readmodel.DeskMove{}, Kept: []string{}, DryRun: res.DryRun, Confirm: tok,
			Note: tNoteSendDryRun.In(s.Lang)}, nil
	}
	out := SendToAsanaOutput{TaskGID: res.TaskGID, Moved: res.Moved, Kept: res.Kept(), DroppedFields: res.DroppedFields,
		SubtaskProjects: res.SubtaskProjects}
	if out.Moved == nil {
		out.Moved = []readmodel.DeskMove{}
	}
	if out.Kept == nil {
		out.Kept = []string{}
	}
	if res.Already && !idgid.IsLocal(res.TaskGID) {
		out.Sent = true
		out.Note = tNoteAlreadySentTask.F(s.Lang, in.GID, res.TaskGID)
		return nil, out, nil
	}
	s.pushSent(ctx, &out, in.GID, res.Already)
	return nil, out, nil
}

// pushSent sends what a send queued (the tasks of out.Moved) and words it, with the Asana
// gids in place of the local: ones once they are created.
func (s *Server) pushSent(ctx context.Context, out *SendToAsanaOutput, from string, already bool) {
	// slots are the gids to resolve, in the order given to the push; an empty one is left
	// out (the push drops it), and the report's gids are used only when they line up.
	var slots []*string
	if out.TaskGID != "" {
		slots = append(slots, &out.TaskGID)
	}
	for k := range out.Moved {
		if out.Moved[k].To != "" {
			slots = append(slots, &out.Moved[k].To)
		}
	}
	// the Asana tasks a project's send put in it too (Issue #313): pushed with them, their
	// gids as they are
	for k := range out.LinksAdded {
		slots = append(slots, &out.LinksAdded[k])
	}
	targets := make([]string, len(slots))
	for i, p := range slots {
		targets[i] = *p
	}
	w, rep := s.pushReport(ctx, app.PushTarget{TaskGIDs: targets})
	if len(rep.TaskGIDs) == len(slots) {
		for i, p := range slots {
			*p = rep.TaskGIDs[i]
		}
	}
	out.Sent = w.Sent
	var note []string
	if already {
		note = append(note, tNoteAlreadySent.In(s.Lang))
	}
	switch {
	case w.Sent && out.TaskGID != "":
		note = append(note, tNoteSentAsanaAs.F(s.Lang, out.TaskGID, from))
	case w.Sent:
		note = append(note, tNoteSentAsana.In(s.Lang))
	default:
		note = append(note, w.Note)
	}
	if len(out.Kept) > 0 {
		note = append(note, tNoteKeptLocal.F(s.Lang, len(out.Kept)))
	}
	out.Note = strings.Join(note, "; ")
}

// sendChangedErr is err, a refusal of what a dry run did not tell saying to call it again.
func sendChangedErr(err error) error {
	if errors.Is(err, app.ErrDeskSendChanged) {
		return i18n.Errorf(tErrSendChanged, err)
	}
	return err
}

// sendProject is send_to_asana for a local project: made in Asana right away (online only),
// its tasks queued and pushed.
func (s *Server) sendProject(ctx context.Context, in SendToAsanaInput, shown *asanaShown) (*mcp.CallToolResult, SendToAsanaOutput, error) {
	if in.Project != "" || in.Section != "" || in.Parent != "" || in.MyTasks {
		return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendProjectArgs)
	}
	if in.IncludeSubtasks != nil && !*in.IncludeSubtasks {
		return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendProjectSubtasks)
	}
	// include_links puts existing Asana tasks in the new project: --allow-write must
	// allow that too (a dry run is refused alike, as the send would be)
	if err := s.AllowWrite.checkIncludeLinks(in.IncludeLinks); err != nil {
		return nil, SendToAsanaOutput{}, err
	}
	if in.DryRun {
		// what the send would refuse (Issue #296): a task the user must check
		if err := s.usecases(ctx).Desk(s.Now).CheckAgentSendProject(ctx, in.GID); err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		// the team it is made in, refused here when the send would refuse it (Issue #453)
		team, sentTo, err := s.usecases(ctx).Desk(s.Now).ProjectSendTeam(ctx, in.GID, in.Team)
		unsynced := errors.Is(err, readmodel.ErrNoWorkspace)
		if err != nil && !unsynced {
			return nil, SendToAsanaOutput{}, fmt.Errorf("team: %w", err)
		}
		// The fingerprint is read before what is told: a change made between the two reads
		// refuses the send (told the newer, sent only as the older), never lets it through.
		whole, err := s.usecases(ctx).Desk(s.Now).PreviewProjectSend(ctx, in.GID)
		if err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		tasks, err := s.query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: in.GID}, Where: app.WhereLocal})
		if err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		p := &app.DeskSendPreview{Tasks: []app.DeskPreviewTask{}, Comments: []app.DeskPreviewComment{}, CommentsSent: in.IncludeComments}
		for _, t := range tasks {
			p.Tasks = append(p.Tasks, app.DeskPreviewOf(t.GID, t.Name, t.ResourceSubtype))
		}
		// the whole project is one send (Issue #296, design-send.md 6.3)
		if p.DeskSendDeps, err = s.usecases(ctx).Desk(s.Now).ProjectSendDeps(ctx, in.GID); err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		if p.WarnWords, _, err = s.usecases(ctx).Desk(s.Now).ProjectSendWarnWords(ctx, in.GID, in.IncludeComments); err != nil { // (Issue #328)
			return nil, SendToAsanaOutput{}, err
		}
		note := tNoteSendProjectDryRun.In(s.Lang)
		switch {
		case sentTo != "":
			note = tNoteSendDryRun.In(s.Lang) + tNoteProjectMade.F(s.Lang, sentTo) // (not that it is made)
		case unsynced: // (a confirm of no team: one known by then refuses it)
			note += tNoteProjectTeamUnknown.In(s.Lang)
		case team.GID != "":
			p.Team = &team
			note += tNoteProjectTeam.F(s.Lang, team.Name, team.GID)
		default:
			note += tNoteProjectNoTeam.In(s.Lang)
		}
		// the Asana tasks listed in it by reference (Issue #313, design.md 8 章)
		var found int
		if p.Links, found, err = s.usecases(ctx).Desk(s.Now).ProjectSendLinks(ctx, in.GID); err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		if p.Links > 0 {
			p.LinksIncluded = in.IncludeLinks
			if in.IncludeLinks { // those not found are taken off, not added
				if found > 0 {
					note += tNoteLinksIncluded.F(s.Lang, found)
				}
				if found < p.Links {
					note += tNoteLinksMissing.F(s.Lang, p.Links-found)
				}
			} else {
				note += tNoteLinksNotSent.F(s.Lang, p.Links)
			}
		}
		told := whole.Shown
		if sentTo == "" { // (made already: told as that project, whatever its team)
			told = told.InTeam(team.GID)
		}
		tok, err := s.confirmSend(in, nil, told)
		if err != nil {
			return nil, SendToAsanaOutput{}, err
		}
		return nil, SendToAsanaOutput{ProjectGID: in.GID, Moved: []readmodel.DeskMove{}, Kept: []string{}, DryRun: p, Confirm: tok,
			Note: note}, nil
	}
	var projectShown *app.DeskProjectSendShown
	if shown != nil {
		if shown.project == nil { // (a task's confirm)
			return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendAsanaConfirm)
		}
		projectShown = shown.project
	}
	syncer, err := s.asana(ctx)
	if err != nil {
		return nil, SendToAsanaOutput{}, i18n.Errorf(tErrSendProjectAsana, err)
	}
	team, _, err := s.usecases(ctx).Desk(s.Now).ProjectSendTeam(ctx, in.GID, in.Team)
	if err != nil {
		return nil, SendToAsanaOutput{}, fmt.Errorf("team: %w", err)
	}
	res, err := s.usecases(ctx).Desk(s.Now).SendProject(ctx, app.DeskSendProjectInput{GID: in.GID, Team: team.GID, IncludeComments: in.IncludeComments,
		IncludeLinks: in.IncludeLinks, Shown: projectShown}, syncer)
	if err != nil && res.ProjectGID == "" {
		if errors.Is(err, app.ErrDeskSendChanged) {
			// What the earlier dry runs told is no longer so (the project may be found made in
			// another team): only a dry run from now on may let the rest go there.
			s.asanaConfirms.forget(in.GID)
		}
		return nil, SendToAsanaOutput{}, sendChangedErr(err)
	}
	out := SendToAsanaOutput{ProjectGID: res.ProjectGID, Moved: res.Moved, Kept: res.Kept(), Progress: res.Progress, Sent: true,
		LinksAdded: res.LinksAdded, LinksDropped: res.LinksDropped}
	if len(out.Moved)+len(out.LinksAdded) > 0 {
		s.pushSent(ctx, &out, in.GID, false)
	} else {
		out.Note = tNoteProjectIs.F(s.Lang, res.ProjectGID)
	}
	if err != nil {
		out.Note += tNoteNotEveryTask.F(s.Lang, i18n.Message(s.Lang, err))
	}
	return nil, out, nil
}

type CopyToLocalInput struct {
	GID             string `json:"gid" jsonschema:"the task's gid (same as gid in get_task): the Asana task to copy"`
	Project         string `json:"project,omitempty" jsonschema:"local-only project to copy it into (desk: gid or name; only local-only projects are looked at; default: \"作業メモ\" or \"Work notes\")"`
	Section         string `json:"section,omitempty" jsonschema:"section of that project (gid or exact name; default: its first)"`
	IncludeSubtasks *bool  `json:"include_subtasks,omitempty" jsonschema:"copy its subtasks too (default true)"`
	IncludeComments *bool  `json:"include_comments,omitempty" jsonschema:"copy its comments too (default true)"`
}

type CopyToLocalOutput struct {
	TaskGID   string `json:"task_gid"`
	LocalOnly bool   `json:"local_only"`
	answerSent
	answerNote
	// Tasks is how many tasks were made (the task and its subtasks), Comments how many
	// comments were copied, Dropped what could not be copied.
	Tasks    int      `json:"tasks"`
	Comments int      `json:"comments"`
	Dropped  []string `json:"dropped"`
}

func (s *Server) copyToLocal(ctx context.Context, _ *mcp.CallToolRequest, in CopyToLocalInput) (*mcp.CallToolResult, CopyToLocalOutput, error) {
	if app.LocalOnly(in.GID) {
		return nil, CopyToLocalOutput{}, i18n.Errorf(tErrCopyLocalAlready, in.GID)
	}
	if app.OnGitHub(in.GID) { // nothing is asked of Asana for GitHub's (Issue #105)
		return nil, CopyToLocalOutput{}, i18n.Errorf(tErrCopyGitHub, in.GID)
	}
	note := tNoteLocalOnly.In(s.Lang)
	if err := s.fetchDetails(ctx, in.GID); err != nil { // copy what Asana has now, when it can be reached
		note += tNoteCopiedFromCache.F(s.Lang, i18n.Message(s.Lang, err))
	}
	res, err := s.usecases(ctx).Desk(s.Now).Copy(ctx, app.DeskCopyInput{GID: in.GID, Project: in.Project, Section: in.Section,
		IncludeSubtasks: in.IncludeSubtasks == nil || *in.IncludeSubtasks,
		IncludeComments: in.IncludeComments == nil || *in.IncludeComments})
	if err != nil {
		return nil, CopyToLocalOutput{}, err
	}
	out := CopyToLocalOutput{TaskGID: res.TaskGID, LocalOnly: true, Note: note, Tasks: len(res.Tasks), Comments: res.Comments, Dropped: res.Dropped}
	if out.Dropped == nil {
		out.Dropped = []string{}
	}
	return nil, out, nil
}

type DeleteLocalProjectInput struct {
	Project string `json:"project" jsonschema:"the local-only project: its desk: gid or name (only local-only projects are looked at)"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"only tell what would be deleted; change nothing"`
}

type DeleteLocalProjectOutput struct {
	ProjectGID string `json:"project_gid"`
	Name       string `json:"name"`
	DryRun     bool   `json:"dry_run,omitempty"`
	// What the delete takes (or took) with the project.
	Sections  int  `json:"sections"`
	Tasks     int  `json:"tasks"`
	Comments  int  `json:"comments"`
	Links     int  `json:"links,omitempty"` // Asana tasks listed in it by reference (Issue #313): taken off, not deleted
	LocalOnly bool `json:"local_only"`
	answerSent
	answerNote
}

func (s *Server) deleteLocalProject(ctx context.Context, _ *mcp.CallToolRequest, in DeleteLocalProjectInput) (*mcp.CallToolResult, DeleteLocalProjectOutput, error) {
	d := s.usecases(ctx).Desk(s.Now)
	g, err := d.ResolveProject(ctx, in.Project)
	if err != nil {
		return nil, DeleteLocalProjectOutput{}, err
	}
	out := DeleteLocalProjectOutput{ProjectGID: g, LocalOnly: true, DryRun: in.DryRun}
	var rows readmodel.DeskRows
	if in.DryRun {
		if rows, err = d.PlanDeleteProject(ctx, g); err != nil {
			return nil, DeleteLocalProjectOutput{}, err
		}
		out.Note = tNoteDeleteDryRun.In(s.Lang)
	} else {
		del, err := d.DeleteProject(ctx, g)
		if err != nil {
			return nil, DeleteLocalProjectOutput{}, err
		}
		rows = del.Rows
		out.Note = tNoteDeletedLocal.F(s.Lang, del.BackupPath)
	}
	if len(rows.Projects) > 0 {
		out.Name = rows.Projects[0].Name
	}
	out.Sections, out.Tasks, out.Comments, out.Links = len(rows.Sections), len(rows.Tasks), len(rows.Comments), len(rows.Links)
	return nil, out, nil
}

// --- local projects in the project tools ---

// getDeskProject is get_project for local-only project g: its name, sections, notes
// (Markdown), color and task counts; it has no members, status updates nor custom fields.
func (s *Server) getDeskProject(ctx context.Context, g string) (*mcp.CallToolResult, ProjectOutput, error) {
	v, o, err := s.query().DeskProjectDetail(ctx, g)
	if err != nil {
		return nil, ProjectOutput{}, err
	}
	return nil, ProjectOutput{Project: v, Markdown: o.Notes, Color: o.Color, Counts: o.Counts,
		Members: []readmodel.UserRef{}, Statuses: []StatusOutput{}, CustomFields: []readmodel.ProjectFieldView{},
		Note: tNoteLocalOnlyProject.In(s.Lang)}, nil
}

// updateDeskProject is update_project for local-only project g: name, notes, color and
// archived, changed on this computer only; what it does not have is refused at once.
func (s *Server) updateDeskProject(ctx context.Context, g string, in UpdateProjectInput) (*mcp.CallToolResult, ProjectWriteOutput, error) {
	projects := s.usecases(ctx).Projects(s.Now)
	if err := projects.RefuseUnsupported(g, app.UpdateProjectInput{Owner: in.Owner, StartOn: in.StartOn, DueOn: in.DueOn},
		len(in.AddMembers)+len(in.RemoveMembers) > 0); err != nil {
		return nil, ProjectWriteOutput{}, err
	}
	if in.Name == nil && in.Notes == nil && in.Color == nil && in.Archived == nil {
		return nil, ProjectWriteOutput{}, i18n.Errorf(tErrDeskNothing)
	}
	if _, _, err := s.usecases(ctx).Projects(s.Now).Update(ctx, g, app.UpdateProjectInput{
		Name: in.Name, Notes: in.Notes, Color: in.Color, Archived: in.Archived}); err != nil {
		return nil, ProjectWriteOutput{}, err
	}
	return nil, s.localProjectOutput(g), nil
}
