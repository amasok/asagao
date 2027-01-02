// Package mcpserver exposes asagao's local store and outbox as an MCP server.
//
// Reads come from the local store (fast, works offline). Writes go through the same
// outbox as the TUI and CLI: they are applied locally at once and sent to Asana right
// away when online, or by the next sync otherwise.
//
// The files: register.go registers the tools, io.go has their inputs and outputs, and
// tasks.go, comments.go, attachments.go and projects.go the tools of each kind; this file
// has the server, sync and how a write is pushed and reported.
package mcpserver

import (
	"context"
	"reflect"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// pullOnlyToolNote ends the description of each tool that writes to Asana or GitHub on a
// --pull-only server: what they say of sending (at once, now) does not hold there. The
// descriptions are English, as the instructions are: addTool writes it in i18n.En.
var pullOnlyToolNote = i18n.New(
	" このサーバー (--pull-only) は何も送りません。変更は積まれ、利用者が同期したときに送られます。",
	" On this server (--pull-only) nothing is sent: the change is queued, and sent when the user syncs.")

// Server holds the dependencies of the MCP tools.
type Server struct {
	// app is the use cases over the local cache (SetUseCases): the tools read through them,
	// and write through what they give for a call (usecases: written as the client that
	// calls, with the confirm token asked for), never the store itself. It is not exported,
	// nor does it give the UseCases it is made of: nothing writes around the guards (#385).
	app *app.AgentUseCases
	// Remote is how the tools reach Asana: it connects when a tool first needs it, and
	// gives the attachments downloaded before while offline. nil: offline only.
	Remote *app.Remote
	// ReadOnly hides the write tools (create_task, update_task, add_comment, ...).
	ReadOnly bool
	// PullOnly is `asagao mcp --pull-only` (Issue #272): the write tools are listed (but
	// pullOnlyHidden) and only queue; nothing is sent to Asana or GitHub, sync only pulls.
	// The Remote is restricted (RestrictToPull), so a branch forgotten here sends nothing.
	PullOnly bool
	// ProbePlan is `asagao mcp` (Issue #239): when the cache does not know yet whether the
	// plan offers goals and portfolios, New asks Asana (fetching them), and lists their tools
	// only once Asana told it does. Without it they are listed unless a 402 refused them.
	ProbePlan bool
	// RequireConfirm is `asagao mcp --require-confirm` (Issue #189): a confirm token is
	// required whatever [write] require_confirm says (which also makes it required).
	RequireConfirm bool
	// RequireApproval is `asagao mcp --require-approval` (Issue #246): the writes wait for
	// the user's approval whatever [write] approval says (which also makes them wait).
	RequireApproval bool
	// Lane is `asagao mcp --lane` or ASAGAO_LANE (Issue #303): the lane of the approvals
	// the calls queue and of their local activity rows (Issue #315) when they give none
	// ("" for none; the entry point checked it).
	Lane string
	// AllowWrite is `asagao mcp --allow-write` (Issue #188, allow.go): the writes allowed;
	// nil allows every write. The write tools it does not allow are not listed and are
	// refused by name.
	AllowWrite *WriteAllow
	// Tools is `asagao mcp --tools` or [mcp] tools (Issue #314, toolgroups.go): the tools
	// listed; the others registered are refused by name. nil lists every tool (asagao mcp
	// gives core when neither is set).
	Tools *ToolSet
	// CacheDir is where files to upload are copied before sending.
	CacheDir string
	// Upload limits which files upload_attachment may send (nothing when empty).
	Upload UploadPolicy
	// AuthScopes is config auth.scopes (to explain how to enable the inbox).
	AuthScopes []string
	// ContextDir is the folder .asana.json is looked for from (get_context and the prompts);
	// "" means none is used.
	ContextDir string
	// TUIDir is the folder of the running TUIs' sockets (open_in_tui, Issue #297); ""
	// is tuictl.Dir(). TUIStore is the store's mark (tuictl.StoreMark): only a TUI over
	// the same store is told. TUIFolder is the server's real folder, by which a TUI is
	// chosen as asagao open chooses it ("" is /).
	TUIDir, TUIStore, TUIFolder string
	// Searches is searches.toml, the saved searches (read only; nil: none).
	Searches app.SearchFile
	// Views is views.toml, the projects' named views (Issue #242; nil: none).
	Views app.ViewFile
	// BackupDir is where what is deleted or overwritten of the local-only (desk:) data is
	// kept (<data>/asagao/backups); "" refuses those deletes.
	BackupDir string
	// OutDir is where list_tasks' and get_task's out writes (asagao mcp --out-dir, #163);
	// nil: out is refused.
	OutDir  *privfile.Dir
	Version string
	Now     func() time.Time
	// Audit is the record of the writes of the process (Issue #190; nil: none): the server
	// is its entry point (mcp:<the client's name>), says who calls each tool, records the
	// writes it refuses, and tells in note what the record could not write (audit.go).
	Audit *audit.Log

	// auditStartErr is what the record could not do when the server started (Log.Check),
	// told once, in the note of the first write (auditStartTold).
	auditStartErr  error
	auditStartTold atomic.Bool

	// ToolPrefix is `asagao mcp --tool-prefix` (Issue #258, toolnames.go): the client sees
	// and calls the tools and prompts by their names with it. The zero value: none.
	ToolPrefix ToolPrefix

	// registered are the names of the tools New registered (addTool), in order.
	registered []string
	// registeredPrompts are the names of the prompts New registered (addAgentTools).
	registeredPrompts []string
	// outTypes are the Out types of the tools New registered (addTool), for the test
	// that every field that guides the agent is passed through ToolPrefix.Text (#258).
	outTypes []reflect.Type
	// publicTools are the tools as tools/list shows them with --tool-prefix, made once
	// for each registered tool (publicNames, Issue #258).
	publicToolsMu stdsync.Mutex
	// openTUIMu makes the calls of open_in_tui one at a time (Issue #297): a TUI takes
	// only tuictl.MaxConns connections at once, and calls made together would find it
	// not answering (not_running) instead of over its limit (too_many).
	openTUIMu   stdsync.Mutex
	publicTools map[*mcp.Tool]*mcp.Tool
	// approvalNoted: the writes waited for approval when the server started, and the
	// instructions and the write tools' descriptions say so (Issue #246).
	approvalNoted bool

	// StoreMoved is an error once the store's file was replaced since the server opened it:
	// a wait ends with it (Issue #361; nil: not checked).
	StoreMoved func() error
	// watch is the server as a watcher (watch.go, Issue #361). waitSleep and beatEvery
	// replace what a wait waits with and how often the server says it is there (tests).
	watch     watching
	waitSleep func(ctx context.Context, d time.Duration) error
	beatEvery time.Duration

	once stdsync.Once
	// linkCalls counts link_pull_request and unlink_pull_request (linkCallsPerHour).
	linkCalls callWindow
	// itemFetches counts the details of GitHub Projects' items get_task fetched from GitHub
	// (itemFetchesPerHour).
	itemFetches callWindow
	// githubFieldWrites counts the changes of GitHub items' fields update_task queued
	// (githubFieldWritesPerHour, Issue #106).
	githubFieldWrites callWindow
	// githubSends counts the sends of send_to_github (githubSendsPerHour); githubConfirms
	// are the confirms its dry runs gave.
	githubSends    callWindow
	githubConfirms confirms // (add_comment's on a GitHub item too)
	// asanaConfirms are the confirms the dry runs of send_to_asana gave (Issue #442).
	asanaConfirms confirms
	// githubComments counts add_comment's comments on GitHub items (githubCommentsPerHour).
	githubComments callWindow
	// Lang is the language of the notes and errors of the results (#184; the zero value is
	// Japanese). The descriptions of the tools stay in English.
	Lang i18n.Lang
}

// SetUseCases gives the server the use cases over the local cache (internal/wire builds
// them), before New. It keeps them as an agent's entry point does (app.AgentUseCases).
func (s *Server) SetUseCases(u *app.UseCases) { s.app = u.ForAgents() }

// sendsNothing reports whether the server never sends (--read-only or --pull-only).
func (s *Server) sendsNothing() bool { return s.ReadOnly || s.PullOnly }

// remote is how the tools reach Asana (Server.Remote, or one that never connects). The
// read-only and the pull-only server only pull: the outbox may hold changes the user
// queued in the TUI or the CLI, which an agent must not be able to send.
func (s *Server) remote() *app.Remote {
	s.once.Do(func() {
		if s.Remote == nil {
			s.Remote = app.NewRemote(app.RemoteConfig{})
		}
		if s.sendsNothing() {
			s.Remote.RestrictToPull()
		}
	})
	return s.Remote
}

// asana is Asana, reached (connecting when not yet), or why it cannot be.
func (s *Server) asana(ctx context.Context) (app.AsanaOnline, error) {
	return s.remote().Port(ctx)
}

// query reads the local cache.
func (s *Server) query() app.Query { return s.app.Query() }

func (s *Server) listUsers(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, UsersOutput, error) {
	users, err := s.query().ListUsers(ctx)
	return nil, UsersOutput{Users: users}, err
}

func (s *Server) listTags(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, TagsOutput, error) {
	tags, err := s.query().ListTags(ctx)
	return nil, TagsOutput{Tags: tags}, err
}

func (s *Server) syncStatus(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, SyncStatusOutput, error) {
	out, err := s.status(ctx)
	return nil, out, err
}

func (s *Server) status(ctx context.Context) (SyncStatusOutput, error) {
	var out SyncStatusOutput
	stats, err := s.query().Stats(ctx)
	if err != nil {
		return out, err
	}
	out.LastSync, out.Skipped, out.Tasks, out.Open = stats.LastSync, stats.Skipped, stats.Tasks, stats.OpenTasks
	if out.Pending, out.Conflict, out.Failed, err = s.query().OutboxCounts(ctx); err != nil {
		return out, err
	}
	if out.Outbox, err = s.query().ListOps(ctx); err != nil {
		return out, err
	}
	// returned[].reason is a value of the structured result, which stays English
	// whatever the server's language (design.md 5).
	if out.LocalOnly, err = s.query().DeskStatus(ctx, i18n.En, s.Now()); err != nil {
		return out, err
	}
	if gh, err := s.query().GitHubProviderStatus(ctx); err == nil && gh != nil {
		out.Providers = []readmodel.ProviderStatus{*gh}
	}
	return out, nil
}

func (s *Server) sync(ctx context.Context, _ *mcp.CallToolRequest, in SyncInput) (*mcp.CallToolResult, SyncOutput, error) {
	var out SyncOutput
	remote := s.remote()
	if err := remote.Connect(ctx, idgid.PlaceAsana); err != nil {
		return nil, out, err
	}
	var err error
	// (a read-only or pull-only server's Remote only pulls whatever it is asked)
	pullOnly := in.PullOnly || s.sendsNothing()
	if out.Result, err = remote.Sync(ctx, readmodel.SyncOptions{ForceFull: in.Full, PullOnly: pullOnly}); err != nil {
		if help := remote.Help(err); help != "" {
			return nil, out, i18n.Errorf(tErrSyncNotLoggedIn, help)
		}
		if readmodel.IsErrorIn(err, readmodel.ErrAccountChanged) {
			return nil, out, i18n.Errorf(tErrSyncStopped, s.accountChangedNote(ctx))
		}
		if !readmodel.IsErrorIn(err, readmodel.ErrPushBusy) {
			return nil, out, err
		}
		out.Note = tNoteSyncBusy.In(s.Lang)
	}
	// What a pull-only sync left queued, Asana's and the other places' (#272).
	if n := out.Result.Remaining(); pullOnly && n > 0 {
		out.Note = addNote(out.Note, tNoteSyncPullOnly.F(s.Lang, n))
	}
	// The projects this sync could not sync (#222): result.skipped has them, the note says so.
	out.Note = addNote(out.Note, format.SkippedProjects(s.Lang, out.Result.Skipped))
	out.Status, err = s.status(ctx)
	return nil, out, err
}

// accountChangedNote explains sync.ErrAccountChanged to the model. Resetting is left to
// the user (TUI or CLI): this server never deletes local data.
func (s *Server) accountChangedNote(ctx context.Context) string {
	n, _ := s.query().UnsentCount(ctx)
	return tNoteAccountChanged.F(s.Lang, n, tResetMenu.In(s.Lang), format.AccountChangedHelp(s.Lang, n, "asagao reset"))
}

// push sends the outbox now, after a write to task taskGID ("" for none). A failure is
// reported in the output, not as a tool error: the change is saved and will be sent by
// the next sync.
func (s *Server) push(ctx context.Context, taskGID string) WriteOutput {
	return s.pushTarget(ctx, app.PushTarget{TaskGIDs: []string{taskGID}}) // "" is left out
}

// written is the output of write r to task taskGID ("" for none): when it stays on this
// computer, that it does; else the push right away of what the use case queued.
func (s *Server) written(ctx context.Context, r app.WriteResult, taskGID string) WriteOutput {
	if r.LocalOnly() {
		return s.localOnlyOutput(taskGID)
	}
	return s.push(ctx, taskGID)
}

// discardedNote says how many changes a push dropped, by why ("" for none).
func discardedNote(l i18n.Lang, ds []readmodel.Discard) string {
	returned, cancelled := 0, 0 // sends back on the desk: refused by Asana (Issue #472), cancelled (Issue #480)
	notKept := 0                // what the desk cannot hold of them
	withdrawn := 0              // parts taken out with a reason, nothing deleted (Issue #285)
	changed := 0                // confirmed custom field changes whose value changed in Asana (Issue #165)
	deleted := 0
	for _, d := range ds {
		switch {
		case d.Reason == readmodel.DiscardReasonRejected:
			returned++
		case d.Reason == readmodel.DiscardReasonCancelled:
			cancelled++
		case d.NotKept():
			notKept++
		case d.ConfirmedBeforeChanged():
			changed++
		case d.Withdrawn():
			withdrawn++
		default:
			deleted++
		}
	}
	note := ""
	for _, c := range []struct {
		n    int
		text i18n.Text
	}{{returned, tNoteDiscardedReturned}, {cancelled, tNoteDiscardedCancelled}, {notKept, tNoteDiscardedNotKept},
		{deleted, tNoteDiscardedDeleted}, {withdrawn, tNoteDiscardedWithdrawn}, {changed, tNoteDiscardedConfirmed}} {
		if c.n > 0 {
			note += c.text.F(l, c.n)
		}
	}
	return note
}

// pushTarget is push for a write that names what it made (a section, a time entry).
func (s *Server) pushTarget(ctx context.Context, t app.PushTarget) WriteOutput {
	out, _ := s.pushReport(ctx, t)
	return out
}

// pushReport is pushTarget with the report of the push (the Asana gids of what t names).
func (s *Server) pushReport(ctx context.Context, t app.PushTarget) (WriteOutput, app.PushReport) {
	if s.awaitingPush(ctx) { // its writes wait for approval: nothing to send (addTool says so)
		gid := ""
		if len(t.TaskGIDs) > 0 {
			gid = t.TaskGIDs[0]
		}
		return WriteOutput{TaskGID: gid}, app.PushReport{}
	}
	if s.PullOnly { // queued only: the user's sync sends it (design.md 3.3)
		return s.queuedOutput(t), app.PushReport{}
	}
	pushNow := s.usecases(ctx).PushNow(s.remote().Help)
	// Asana is reached before the push's timeout starts: the connection is kept for later
	// calls, and making it (a 1Password prompt) does not use up the push's time.
	pusher, err := s.remote().Pusher(ctx, idgid.PlaceAsana)
	rep := pushNow.Run(ctx, func(context.Context) (app.Pusher, error) {
		if err != nil {
			return nil, err
		}
		return pusher, nil
	}, t)
	out := WriteOutput{TaskGID: rep.TaskGID(), SectionGID: rep.SectionGID, TimeEntryGID: rep.TimeEntryGID, Sent: rep.Sent}
	if rep.Result != nil {
		out.Discarded = rep.Result.Discarded
	}
	out.Note += discardedNote(s.Lang, out.Discarded)
	switch rep.Outcome {
	case app.PushNotLoggedIn:
		out.Note += tNotePushNotLoggedIn.F(s.Lang, rep.LoginHelp)
	case app.PushNotConnected:
		out.Note += tNotePushNotConnected.F(s.Lang, i18n.Message(s.Lang, rep.Err))
	case app.PushAccountChanged:
		out.Note += tNotePushNotSent.F(s.Lang, s.accountChangedNote(ctx))
	case app.PushLoginRejected:
		out.Note += tNotePushLoginRejected.F(s.Lang, rep.LoginHelp)
	case app.PushBusy:
		out.Note += tNotePushBusy.In(s.Lang)
	case app.PushOffline:
		out.Note += tNotePushOffline.F(s.Lang, i18n.Message(s.Lang, rep.Err))
	case app.PushInboxReadOnly:
		out.Note += tNotePushInboxReadOnly.F(s.Lang, readmodel.InboxReadOnlyMessage(s.Lang, s.AuthScopes))
	case app.PushIncomplete:
		res := rep.Result
		if res.Conflicts > 0 || res.Failed > 0 {
			out.Note += tNotePushConflicts.F(s.Lang, res.Conflicts, res.Failed)
		} else {
			out.Note += tNotePushRemaining.F(s.Lang, res.Remaining)
		}
	}
	switch {
	case rep.Dropped && rep.BeforeChanged:
		out.Sent = false
		out.Note += tNoteBeforeChanged.In(s.Lang)
	case rep.Dropped && rep.Outcome == app.PushSent:
		out.Note += tNoteDroppedDeleted.In(s.Lang)
	}
	return out, rep
}

// queuedOutput is the output of a write on a --pull-only server (design.md 3.3): queued,
// not sent, the user's sync sends it. Nothing is asked of Asana or GitHub.
func (s *Server) queuedOutput(t app.PushTarget) WriteOutput {
	gid := ""
	if len(t.TaskGIDs) > 0 {
		gid = t.TaskGIDs[0]
	}
	// the local gids of what the write made: the later calls name it by them
	return WriteOutput{TaskGID: gid, SectionGID: t.SectionGID, TimeEntryGID: t.TimeEntryGID, Note: tNoteQueuedPullOnly.In(s.Lang)}
}

func (s *Server) fetchDetails(ctx context.Context, gid string) error {
	syncer, err := s.asana(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return syncer.FetchDetails(ctx, gid)
}

func ptr[T any](v T) *T { return &v }

// takeGitHubResend counts resolve_outbox's retry or keep_local of a GitHub entry as the
// write that queued it (#149): both put the entry back in the queue and send it to GitHub
// at once (a read of the item and a mutation), so an agent repeating them would otherwise
// bypass the hour's bound. A field's change counts in githubFieldWrites, a comment in
// githubComments, a create in githubSends; it is refused like those writes when the hour is used up. Other actions and
// Asana's entries count nothing. giveBack forgets the count (for a resolve that failed).
func (s *Server) takeGitHubResend(ctx context.Context, id int64, action app.ResolveAction) (giveBack func(), err error) {
	giveBack = func() {}
	if action != app.Retry && action != app.KeepLocal {
		return giveBack, nil
	}
	op, err := s.usecases(ctx).Outbox().Store.GetOp(ctx, id)
	if err != nil {
		return giveBack, err
	}
	if !app.OnGitHub(op.TaskGID) {
		return giveBack, nil
	}
	now := s.Now()
	if op.Kind == outbox.KindGitHubSetField {
		if !s.githubFieldWrites.take(now, githubFieldWritesPerHour) {
			return giveBack, i18n.Errorf(tGitHubWritesHour, githubFieldWritesPerHour)
		}
		return func() { s.githubFieldWrites.giveBack(now) }, nil
	}
	if op.Kind == outbox.KindGitHubAddComment {
		if !s.githubComments.take(now, githubCommentsPerHour) {
			return giveBack, i18n.Errorf(tGitHubCommentsHour, githubCommentsPerHour)
		}
		return func() { s.githubComments.giveBack(now) }, nil
	}
	if !s.githubSends.take(now, githubSendsPerHour) {
		return giveBack, i18n.Errorf(tGitHubSendsHour, githubSendsPerHour)
	}
	return func() { s.githubSends.giveBack(now) }, nil
}

func (s *Server) resolveOutbox(ctx context.Context, _ *mcp.CallToolRequest, in ResolveOutboxInput) (*mcp.CallToolResult, WriteOutput, error) {
	action, giveBack := app.ResolveAction(in.Action), func() {}
	// With the approvals required, Resolve refuses it, before these checks.
	r, err := s.usecases(ctx).Outbox().Resolve(ctx, in.ID, action, func() error {
		_, err := app.ParseResolveAction(in.Action)
		return err
	}, func() error {
		// --pull-only (Issue #272): discard and keep_remote drop a queued change unsent; on a
		// server that sends nothing, an agent does not drop what the user (or it) queued.
		// retry and keep_local only queue again. The refusal is recorded (reason pull_only).
		if s.PullOnly && (action == app.Discard || action == app.KeepRemote) {
			return &PullOnlyDropError{Action: action}
		}
		return nil
	}, func() (err error) {
		giveBack, err = s.takeGitHubResend(ctx, in.ID, action)
		return err
	})
	if err != nil {
		giveBack()
		return nil, WriteOutput{}, err
	}
	if r.Push && app.OnGitHub(r.Op.TaskGID) { // a GitHub change goes to GitHub (#106)
		return nil, s.pushGitHub(ctx, r.Op.TaskGID), nil
	}
	if r.Push {
		return nil, s.push(ctx, r.Op.TaskGID), nil
	}
	out := WriteOutput{TaskGID: r.Op.TaskGID, Sent: true, Note: tNoteLocalDropped.In(s.Lang)}
	if r.Returned() { // a send of a local-only task (Issue #480)
		out.Discarded = r.Discards
		out.Note = tNoteSendCancelled.F(s.Lang, strings.Join(format.CancelLines(s.Lang, r.Discards), "; "))
	}
	if r.RefreshGID != "" {
		if err := s.fetchDetails(ctx, r.RefreshGID); err != nil {
			out.Note += tNoteLoadNextSync.F(s.Lang, i18n.Message(s.Lang, err))
		}
	}
	return nil, out, nil
}
