package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Ports are the stores the use cases write and read through, one for each use case.
// *store.Store fills them all; internal/wire sets them, and the entry points see only the
// use cases (UseCases), never the store as a whole.
type Ports struct {
	Tasks         TaskStore
	Comments      CommentStore
	Status        StatusStore
	Briefs        BriefStore
	Projects      ProjectStore
	Relations     RelationStore
	Sections      SectionStore
	TaskOps       TaskOpsStore
	Tags          TagStore
	Copies        CopyStore
	FieldOptions  FieldOptionStore
	ProjectFields ProjectFieldStore
	Notifications NotificationStore
	Outbox        OutboxStore
	Goals         GoalStore
	TimeTracking  TimeTrackingStore
	Push          PushStore
	GitLink       GitLinkStore
	CustomIDs     CustomIDStore
	QuickAdd      QuickAddStore
	Query         QueryStore
	ProjectOpen   ProjectOpenStore
	ViewState     ViewStateStore
	Reset         ResetStore
	// Desk and DeskQuery are the local-only (desk:) data's writes and reads (Issue #99).
	Desk      DeskStore
	DeskQuery DeskQueryStore
	// AgentSend reads [local] agent_send from the settings again (Desk.AgentSend).
	AgentSend func() (bool, error)
	// RequireConfirm reads [write] require_confirm from the settings again (Issue #189):
	// what the CLI and MCP give to Relations.Guarded and Comments.Guarded (nil: never).
	RequireConfirm func() (bool, error)
	// AgentFooter reads [write] agent_comment_footer from the settings again (Issue #248):
	// the line added to an agent's Asana comments, "{by}" not filled in ("" or nil: none).
	AgentFooter func() (string, error)
	// SendWarnWords reads [local] send_warn_words from the settings again (Issue #328; nil:
	// none), and Fold makes two texts that differ only in width or case the same.
	SendWarnWords func() ([]string, error)
	Fold          func(string) string
	// ApprovalRequired reads [write] approval from the settings again (Issue #246): true
	// when the agents' writes wait for the user's approval (also when it cannot be read,
	// with the error). The CLI and MCP read it at each call (nil: never required).
	ApprovalRequired func() (bool, error)
	// Approvals is the approvals of the agents' writes (nil: none).
	Approvals ApprovalStore
	// ApprovalDecisions approves and discards the approvals (the TUI's, Approvals; nil:
	// none), signed with ApprovalKey.
	ApprovalDecisions ApprovalDecisionStore
	ApprovalKey       ApprovalSigner
	// WebCredentials are the passkeys asagao web approves with (Issue #247; nil: none).
	WebCredentials WebCredentials
	// PullLinks is the pull requests linked to tasks by hand (Issue #104).
	PullLinks PullLinkWriter
	// PullQuery reads them, as they are shown (nil: none).
	PullQuery PullQueryStore
	// GitHubProjects reads the items of GitHub's Projects (Issue #105; nil: none).
	GitHubProjects GitHubProjectStore
	GitHubWrites   GitHubWriteStore
	// AgentChats keeps the conversations with the agent of [agent] (Issue #262).
	AgentChats AgentChatStore
	// AgentWatch keeps the agents that wait for the user, and what it asked them (Issue #361).
	AgentWatch AgentWatchStore
	// Batches is what the batches of the agents' writes read and finish (Issue #294).
	Batches BatchStore
}

// ProjectOpenStore records that a project was opened: from then on, a sync fetches its
// tasks (#54).
type ProjectOpenStore interface {
	// WantProject records it and returns the state of the project's tasks in the cache.
	WantProject(ctx context.Context, projectGID string) (string, error)
}

// ViewStateStore keeps how the TUI was left: the groups folded in each list, what each
// project's tasks are grouped by, and the layout of its panes.
type ViewStateStore interface {
	CollapsedGroups(ctx context.Context, scope string) (string, error)
	SetCollapsedGroups(ctx context.Context, scope, raw string) error
	GroupBy(ctx context.Context, projectGID string) (string, error)
	SetGroupBy(ctx context.Context, projectGID, raw string) error
	// CardFields is the fields a project's board cards show ("" = not chosen; #259).
	CardFields(ctx context.Context, projectGID string) (string, error)
	SetCardFields(ctx context.Context, projectGID, raw string) error
	ClearCardFields(ctx context.Context, projectGID string) error
	LayoutState(ctx context.Context) (string, error)
	SetLayoutState(ctx context.Context, raw string) error
}

// ResetStore deletes the local data, after writing the unsent changes up to entry upTo
// to a backup in backupDir.
type ResetStore interface {
	ResetWithBackup(ctx context.Context, backupDir string, upTo int64, now time.Time) (readmodel.ResetResult, error)
}

// Text is the rich text conversion the use cases write with (richtext.Converter).
type Text interface {
	RichText
	BriefText
}

// UseCases make the use cases over one store and one rich text conversion. internal/wire
// puts them together and hands them to the entry points, which neither ask for the store
// as a whole nor convert rich text themselves. Each use case gets the clock it is to read:
// the TUI stops it at the time a key was pressed, the CLI and MCP read time.Now.
type UseCases struct {
	ports Ports
	text  Text
	// Who writes the desk, and where its backups go (WithDesk).
	deskBy, backupDir string
	// githubViaGH: GitHub's token is gh's (WithGitHubViaGH).
	githubViaGH bool
	// prField: the PR field's name or gid ([github] pr_field, WithPRField; "": the default).
	prField string
	// githubScope: the GitHub Projects the reads show (WithGitHubScope; nil: none).
	githubScope *GitHubScope
}

// WithDesk is u for an entry point that writes local-only (desk:) data as by (desk.ByTUI,
// desk.CLIActor(os.Getenv), desk.ByMCPClient(name)), keeping what it deletes or
// overwrites in backupDir (<data>/asagao/backups, where the reset's backups go). u is not
// changed: the MCP server makes one for each client.
func (u *UseCases) WithDesk(by, backupDir string) *UseCases {
	c := *u
	c.deskBy, c.backupDir = by, backupDir
	return &c
}

// Desk is the use cases on the local-only projects, sections, tasks and comments, written
// as WithDesk said.
func (u *UseCases) Desk(clock Clock) *Desk {
	return &Desk{Store: u.ports.Desk, Clock: clock, By: u.deskBy, BackupDir: u.backupDir, Text: u.text,
		GitHub: u.GitHubFields(clock, u.deskBy), AgentSend: u.ports.AgentSend, AgentFooter: u.ports.AgentFooter,
		SendWarnWords: u.ports.SendWarnWords, Fold: u.ports.Fold}
}

// NewUseCases makes the use cases over ports, writing rich text with text.
func NewUseCases(ports Ports, text Text) *UseCases {
	return &UseCases{ports: ports, text: text}
}

// RequireConfirm is what reads [write] require_confirm (Ports.RequireConfirm; nil: none).
// The use cases do not use it by themselves (the TUI shares them): the CLI and MCP give it
// to Relations.Guarded and Comments.Guarded (Issue #189, design.md 7 章).
func (u *UseCases) RequireConfirm() func() (bool, error) { return u.ports.RequireConfirm }

// ApprovalRequired reads whether the agents' writes wait for approval (Ports.
// ApprovalRequired; false without one). An error comes with true: the settings that cannot
// be read never turn the approvals off.
func (u *UseCases) ApprovalRequired() (bool, error) {
	if u.ports.ApprovalRequired == nil {
		return false, nil
	}
	return u.ports.ApprovalRequired()
}

// WantProject records that a project was opened (ProjectOpenStore).
func (u *UseCases) WantProject(ctx context.Context, projectGID string) (string, error) {
	return u.ports.ProjectOpen.WantProject(ctx, projectGID)
}

// ViewState is where the TUI keeps how it was left.
func (u *UseCases) ViewState() ViewStateStore { return u.ports.ViewState }

// Reset deletes the local data (ResetStore).
func (u *UseCases) Reset(ctx context.Context, backupDir string, upTo int64, now time.Time) (readmodel.ResetResult, error) {
	return u.ports.Reset.ResetWithBackup(ctx, backupDir, upTo, now)
}

// Query reads the local cache.
func (u *UseCases) Query() Query {
	return Query{QueryStore: u.ports.Query, Desk: u.ports.DeskQuery, Pulls: u.ports.PullQuery, GitHubViaGH: u.githubViaGH,
		PRField: u.prField, GitHub: u.ports.GitHubProjects, Scope: u.githubScope}
}

// WithGitHubScope is u reading GitHub's Projects of s (the settings as the process last
// read them, Issue #105). u is not changed; its copies share s.
func (u *UseCases) WithGitHubScope(s *GitHubScope) *UseCases {
	c := *u
	c.githubScope = s
	return &c
}

// GitHubViaGH says whether GitHub's token is gh's (WithGitHubViaGH).
func (u *UseCases) GitHubViaGH() bool { return u.githubViaGH }

// WithGitHubViaGH is u for an entry point whose settings choose gh's token for GitHub
// ([github] token = "gh"): GitHub is in use without a login recorded, as when connecting
// to it (wire.GitHub). u is not changed.
func (u *UseCases) WithGitHubViaGH(on bool) *UseCases {
	c := *u
	c.githubViaGH = on
	return &c
}

// WithPRField is u for an entry point whose settings name the tasks' PR field ([github]
// pr_field, Issue #167): its reads compare it with the linked pull requests. u is not
// changed.
func (u *UseCases) WithPRField(name string) *UseCases {
	c := *u
	c.prField = name
	return &c
}

// Tasks is the task use cases (names: see Tasks.Names; nil looks nothing up in Asana).
func (u *UseCases) Tasks(clock Clock, names NameFinder) *Tasks {
	return &Tasks{Store: u.ports.Tasks, Text: u.text, Clock: clock, Names: names, Desk: u.Desk(clock)}
}

// Comments is the comment use cases.
func (u *UseCases) Comments(clock Clock) *Comments {
	return &Comments{Store: u.ports.Comments, Text: u.text, Clock: clock, Desk: u.Desk(clock), footer: u.ports.AgentFooter}
}

// Status is the status update use cases.
func (u *UseCases) Status(clock Clock) *Status {
	return &Status{Store: u.ports.Status, Text: u.text, Clock: clock}
}

// Briefs is the project brief use cases.
func (u *UseCases) Briefs(clock Clock) *Briefs {
	return &Briefs{Store: u.ports.Briefs, Text: u.text, Clock: clock}
}

// Projects is the project use cases.
func (u *UseCases) Projects(clock Clock) *Projects {
	return &Projects{Store: u.ports.Projects, Text: u.text, Clock: clock, Desk: u.Desk(clock)}
}

// Relations is the use cases on a task's relations.
func (u *UseCases) Relations(clock Clock) *Relations {
	return &Relations{Store: u.ports.Relations, Clock: clock, Desk: u.Desk(clock)}
}

// Sections is the use cases on sections.
func (u *UseCases) Sections(clock Clock) *Sections {
	return &Sections{Store: u.ports.Sections, Clock: clock, Desk: u.Desk(clock)}
}

// TaskOps is the use cases that move, complete or delete tasks.
func (u *UseCases) TaskOps(clock Clock) *TaskOps {
	return &TaskOps{Store: u.ports.TaskOps, Clock: clock, Desk: u.Desk(clock)}
}

// Tags is the tag use cases.
func (u *UseCases) Tags(clock Clock) *Tags { return &Tags{Store: u.ports.Tags, Clock: clock} }

// Copies is the duplicate and attach use cases; files to upload are copied to cacheDir.
func (u *UseCases) Copies(cacheDir string, clock Clock) *Copies {
	return &Copies{Store: u.ports.Copies, CacheDir: cacheDir, Clock: clock}
}

// FieldOptions is the use cases on a custom field's options.
func (u *UseCases) FieldOptions(clock Clock) *FieldOptions {
	return &FieldOptions{Store: u.ports.FieldOptions, Clock: clock, Desk: u.Desk(clock)}
}

// ProjectFields is the use cases on a project's custom fields.
func (u *UseCases) ProjectFields(clock Clock) *ProjectFields {
	return &ProjectFields{Store: u.ports.ProjectFields, Clock: clock}
}

// Notifications is the inbox use cases.
func (u *UseCases) Notifications(clock Clock) *Notifications {
	return &Notifications{Store: u.ports.Notifications, Clock: clock}
}

// Outbox is the use cases on queued changes.
func (u *UseCases) Outbox() *Outbox {
	return &Outbox{Store: u.ports.Outbox, Text: u.text, GitHubViaGH: u.githubViaGH}
}

// Goals is the goal and portfolio use cases.
func (u *UseCases) Goals(clock Clock) *Goals { return &Goals{Store: u.ports.Goals, Clock: clock} }

// TimeTracking is the time entry use cases.
func (u *UseCases) TimeTracking(clock Clock) *TimeTracking {
	return &TimeTracking{Store: u.ports.TimeTracking, Clock: clock}
}

// PushNow sends the outbox at once (loginHelp: see PushNow.LoginHelp).
func (u *UseCases) PushNow(loginHelp func(err error) string) PushNow {
	p := PushNow{Store: u.ports.Push, LoginHelp: loginHelp}
	if u.ports.Desk != nil { // after the push, the desk is settled (design.md 5 章), by asagao itself
		clock := func() time.Time { return planNow(nil) }
		p.Desk = &Desk{Store: u.ports.Desk, Clock: clock, By: desk.BySystem,
			BackupDir: u.backupDir, Text: u.text, GitHub: u.GitHubFields(clock, desk.BySystem), AgentSend: u.ports.AgentSend,
			AgentFooter: u.ports.AgentFooter, SendWarnWords: u.ports.SendWarnWords, Fold: u.ports.Fold}
	}
	return p
}

// GitLink links commits to the tasks they reference (customIDs: see GitLink.CustomIDs).
func (u *UseCases) GitLink(clock Clock, customIDs map[string]string) GitLink {
	return GitLink{Store: u.ports.GitLink, Text: u.text, Clock: clock, CustomIDs: customIDs}
}

// ResolveCustomIDs: see the function ResolveCustomIDs.
func (u *UseCases) ResolveCustomIDs(find CustomIDFinder) func(ctx context.Context, ids []string) (map[string]string, error) {
	return func(ctx context.Context, ids []string) (map[string]string, error) {
		return ResolveCustomIDs(ctx, u.ports.CustomIDs, find, ids)
	}
}

// QuickAdd reads quick-add lines against the cache.
func (u *UseCases) QuickAdd() QuickAdd { return QuickAdd{Store: u.ports.QuickAdd} }

// QuickAdd reads quick-add lines (ReadQuickAdd and the functions next to it) against Store.
type QuickAdd struct {
	Store QuickAddStore
	// Project is the gid of the Asana project the task goes to ("": none, as for My Tasks
	// and subtasks): type: then also reads its custom types (Issue #280).
	Project string
}

// In is q reading the custom types of project too.
func (q QuickAdd) In(project string) QuickAdd {
	q.Project = project
	return q
}

// Candidates: see LoadQuickAddCandidates.
func (q QuickAdd) Candidates(ctx context.Context) (QuickAddCandidates, error) {
	return loadQuickAddCandidates(ctx, q.Store, q.Project)
}

// Read: see ReadQuickAdd.
func (q QuickAdd) Read(ctx context.Context, line string, now time.Time) (QuickAddResult, error) {
	return readQuickAdd(ctx, q.Store, q.Project, line, now)
}

// ReadFinding: see ReadQuickAddFinding.
func (q QuickAdd) ReadFinding(ctx context.Context, find NameFinder, line string, now time.Time) (QuickAddResult, error) {
	return readQuickAddFinding(ctx, q.Store, find, q.Project, line, now)
}
