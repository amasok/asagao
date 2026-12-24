// Package tui is the Bubble Tea terminal UI. It reads everything from the local store, so it
// starts instantly and works offline; syncing with Asana runs in the background.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/imageview"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Deps are the TUI's external dependencies (swapped out in tests).
type Deps struct {
	// App is the use cases over the local cache (internal/wire builds them): the TUI reads
	// and writes the cache through them, never the store itself.
	App *app.UseCases
	// Remote is how the TUI reaches Asana (syncing, fetching what is shown, writing at
	// once). It connects in the background, so the UI never waits for authentication
	// (e.g. a 1Password unlock), and gives the attachments downloaded before while offline.
	// nil, or one that never connects: offline only.
	Remote *app.Remote
	// SyncInterval is how often to sync in the background (0 = only on start and on "r").
	SyncInterval time.Duration
	OpenURL      func(url string) error
	// CopyText puts text on the system clipboard with the OS's command and says which
	// (clipboard.Copy, copy.go; Issue #287). nil: only the terminal's OSC 52.
	CopyText func(ctx context.Context, text string) (string, error)
	// RemoteSession: the TUI runs on the far side of SSH (SSH_CONNECTION or SSH_TTY set),
	// where the OS's command would fill that computer's clipboard: only OSC 52 is sent.
	RemoteSession bool
	Now           func() time.Time
	// ViewImages shows image files (e.g. by running the image viewer with tea.ExecProcess);
	// its command ends with ImagesClosed.
	ViewImages func(paths []string) tea.Cmd
	// InlineImages draws images inside the detail pane with kitty Unicode placeholders.
	InlineImages bool
	// Theme forces "dark" or "light" colors ("" / "auto": follow the terminal background).
	Theme string
	// Accent overrides the accent color (e.g. "#7aa2f7").
	Accent string
	// KeyBindings rebinds action shortcuts: action id -> keys (see ActionIDs).
	KeyBindings map[string][]string
	// Keymap is the set of keys: settings.KeymapVerbs, or KeymapClassic (also "", Issue #326).
	Keymap string
	// ConfigFile is the settings file, told by キーの設定 (help.go).
	ConfigFile string
	// CacheDir is where files to upload are copied (so they can be sent later).
	CacheDir string
	// BackupDir is where unsent changes are written before the local data is reset.
	BackupDir string
	// RunEditor opens path in the user's editor and reports back with done
	// (production: tea.ExecProcess with $EDITOR).
	RunEditor func(path string, done func(error) tea.Msg) tea.Cmd
	// AuthScopes is config auth.scopes (to explain how to enable the inbox).
	AuthScopes []string
	// Searches is searches.toml, the saved searches (searches.go; nil: none).
	Searches SearchFile
	// Views is views.toml, the projects' named views (views.go, Issue #242; nil: none).
	Views ViewFile
	// DeskPoll is how often the local-only data's revision is read, to notice what other
	// processes change on it (DeskPollInterval; 0: never, as in tests).
	DeskPoll time.Duration
	// Agent is [agent] of the settings, to ask about a task (ask.go, Issue #173).
	Agent AgentDeps
	// Lang is the display language (#184; the zero value is Japanese).
	Lang i18n.Lang
	// Audit is the record of the writes (Issue #190; nil: none): what it cannot write is
	// told in the status line (audit.go).
	Audit *audit.Log

	// The passkeys of asagao web (P in the outbox overlay, webkeys.go; Issue #247):
	// WebApproval is [web_approval] enabled as config.WebApprovalEnabled reads it, and
	// WebApprovalOthersCanWrite tells why it is off despite the file saying on.
	WebApproval               bool
	WebApprovalOthersCanWrite bool
	// WebCredentials is the passkeys' file; WebRegistrar starts a registration's server
	// (internal/webui, which the wiring gives). nil: P says the TUI cannot handle them.
	WebCredentials app.WebCredentials
	WebRegistrar   app.WebRegistrar
	// PrepareApprovalKey makes the approval key (which signs the passkeys' file) before a
	// registration (nil: nothing is made).
	PrepareApprovalKey func() error
	// OpenLoopback opens the registration's page (browser.OpenLoopback; nil: P says the
	// TUI cannot handle the passkeys).
	OpenLoopback func(url string) error
	// WebSettle is how long after the browser was opened y is not taken (0: webSettle).
	WebSettle time.Duration
	// Start is where the TUI starts (asagao --project, --view, --task; start.go, Issue
	// #281). The zero value: My Tasks.
	Start StartAt
	// LastInput is where the TUI writes when the user last pressed a key, clicked or
	// brought its tab to the front (Unix seconds; arrive.go, Issue #297): its socket answers
	// it to asagao open. nil: not written (and focus is not reported).
	LastInput *atomic.Int64
	// RemoteNotice is what the status line says once at the start about the socket another
	// process hands the TUI a place to open through ("" for nothing: it listens, or cannot
	// on this system).
	RemoteNotice string
	// Lane is the TUI's lane (asagao --lane, Issue #303; "" for none, checked by the CLI):
	// its approvals start filtered by it (approvallane.go).
	Lane string
}

type pane int

const (
	paneSidebar pane = iota
	paneList
	paneDetail
)

// filterMode is cycled with "f".
type filterMode int

const (
	filterOpen filterMode = iota
	filterDueWeek
	filterOverdue
	filterCompleted
	filterAll
	filterCount
)

// Label is the name of f in l.
func (f filterMode) Label(l i18n.Lang) string {
	return [...]i18n.Text{tFilterOpen, tFilterDueWeek, tFilterOverdue, tFilterCompleted, tFilterAll}[f].In(l)
}

// listWhere is whose tasks the list shows where Asana's and the local-only ones mix
// (whereApplies; Issue #270): both, the local-only ones, or Asana's. It is chosen in f's
// chooser and kept for the whole screen until asagao closes.
type listWhere int

const (
	whereAll listWhere = iota
	whereLocal
	whereAsana
	whereCount
)

// name is w as a view writes it (readmodel.ViewWheres).
func (w listWhere) name() string { return readmodel.ViewWheres[w] }

// label is w as f's chooser and the header write it.
func (w listWhere) label(l i18n.Lang) string {
	return [...]i18n.Text{tWhereAll, tWhereLocal, tWhereAsana}[w].In(l)
}

// places is the places w reads: in a search (Asana's, the local-only and GitHub's items
// for all) or in an Asana project (Asana's and the local-only ones).
func (w listWhere) places(search bool) app.Where {
	switch w {
	case whereLocal:
		return app.WhereLocal
	case whereAsana:
		return app.WhereAsana
	}
	if search {
		return app.SearchWhere
	}
	return app.WhereWritable
}

// whereOf is the listWhere of a view's where ("" and unknown values: all).
func whereOf(name string) listWhere {
	return listWhere(max(0, slices.Index(readmodel.ViewWheres, name)))
}

// mixedProject reports whether sc is an Asana project, whose list holds the local-only
// tasks placed in it too.
func mixedProject(sc scope) bool {
	return sc.kind == scopeProject && !sc.local && sc.gh == nil && !app.LocalOnly(sc.project) && !app.OnGitHub(sc.project)
}

// whereApplies reports whether m.list.where narrows what is shown (design.md 2 章): a
// search (not a saved search) or an Asana project. Elsewhere it is kept but not used.
func (m *Model) whereApplies() bool {
	if m.list.saved != nil || len(m.scopes) == 0 {
		return false
	}
	sc := m.currentScope()
	// (a local project's: its local tasks and the Asana ones listed by reference, Issue #313)
	return m.search.query != "" || mixedProject(sc) || (sc.kind == scopeProject && sc.local)
}

// shownWhere is the where that narrows the list now (whereAll where it does not apply).
func (m *Model) shownWhere() listWhere {
	if m.whereApplies() {
		return *m.whereOfList()
	}
	return whereAll
}

// whereOfList is the where the list open keeps: a local project's (list.localWhere), or the
// searches' and the Asana projects' (list.where).
func (m *Model) whereOfList() *listWhere {
	if sc := m.currentScope(); sc.kind == scopeProject && sc.local && m.search.query == "" {
		return &m.list.localWhere
	}
	return &m.list.where
}

type scopeKind int

const (
	scopeMyTasks scopeKind = iota
	scopeProject
	scopeRecent // tasks modified in the last 7 days (when the inbox cannot be fetched)
	scopeInbox  // Asana notifications (inbox.go)
	// scopeDeskActivity is 手元の動き: what was done to the local-only data (desk.go).
	scopeDeskActivity
	// scopeDeskProgress is ⌂ 進み具合: the Asana tasks something local-only hangs on;
	// scopeDeskMissing ⌂ 置き場所が見つからない: those no longer in the cache (anchor.go).
	scopeDeskProgress
	scopeDeskMissing
	// scopeDeskAwaiting is ⌂ 返事待ち: the local conversations awaiting the user's reply
	// (Issue #282, awaiting.go).
	scopeDeskAwaiting
	// scopeDeskWaitingAgents is ⌂ AI が待っている: the user's local-only tasks agents' tasks
	// wait on (Issue #296, deskassignee.go). A list of tasks: their operations work there.
	scopeDeskWaitingAgents
)

// deskList reports whether k is a list of the local-only data that is not of tasks
// (手元の動き, 進み具合, 置き場所が見つからない, 返事待ち): no task's operation there.
func (k scopeKind) deskList() bool {
	return k == scopeDeskActivity || k == scopeDeskProgress || k == scopeDeskMissing || k == scopeDeskAwaiting
}

// deskOnly reports whether k lists the local-only data only (a deskList, or ⌂ AI が待っている,
// a list of local-only tasks): marked ⌂ in the header.
func (k scopeKind) deskOnly() bool { return k.deskList() || k == scopeDeskWaitingAgents }

type scope struct {
	kind     scopeKind
	name     string
	project  string // gid
	sections []readmodel.SectionView
	status   string // latest status update type of the project
	group    string // the sidebar heading it is under (format.ProjectGroup)
	notice   string // scopeRecent: why the inbox is not shown (inbox.go)
	fetched  bool   // scopeProject: its tasks are cached (lazy.go)
	local    bool   // scopeProject: a local-only project (desk.go)
	// permalink: an Asana project's permalink_url, as cached (copy.go)
	permalink string
	// a local-only project: how many of its tasks are incomplete; an Asana project: how many
	// of the local-only tasks placed in it are (Issue #151 段 2, the sidebar's ⌂3)
	open int
	// tasks is the number the sidebar has on the right (board 1-1): my incomplete tasks, an
	// Asana project's, or the inbox's unread notifications.
	tasks int
	// gh is, for a Project of GitHub (ghprojects.go), what is kept of it: read only. One
	// not fetched (its Missing) has no project id.
	gh *readmodel.GitHubProjectInfo
}

// row is one line of the task list: a group header or a task.
type row struct {
	header    string
	key       string // stable id of a group header (section gid / bucket name)
	count     int    // tasks in the group
	collapsed bool
	depth     int // 0 = task in the list, 1+ = expanded subtask
	task      *readmodel.TaskSummary
	notif     *readmodel.Notification // inbox: the notification (task is what it is about, if a task)
	note      bool                    // header is an explanation, not a group (never collapsed)
	empty     bool                    // header of a section with no tasks (shown so it can be changed)
	color     string                  // header of an enum option: its Asana color (grouping.go)
	// Two axes of grouping (#241, data.go nestedRows): level is 0 for a header of the first
	// axis (or of one) and its tasks, 1 for a header of the second, 2 for a task under one
	// (indented by 2 per level); parent: the header of a group of the first of two axes,
	// where the cursor stops (to fold it).
	level  int
	parent bool
	// act is a row of 手元の動き (desk.go), in the local project actProject (its name).
	act        *readmodel.DeskActivity
	actProject string
	actLines   bool // act is drawn as an item of two lines (verbs: activityverbs.go)
	// anchor is a row of 進み具合 or 見つからない (anchor.go): an Asana task something
	// local-only hangs on; anchorText: the line under it (its newest comment), not selectable
	anchor     *readmodel.DeskAnchorSummary
	anchorText bool
	// awaiting is a row of 返事待ち (awaiting.go): a task whose local conversation awaits
	// the user's reply; awaitingText: the line under it (the agent's comment), not selectable
	awaiting     *awaitingItem
	awaitingText bool
	// under is a faint line under the task above it, not selectable (a note): the agents'
	// tasks waiting on it in ⌂ AI が待っている (deskassignee.go).
	under string
}

// selectable rows: tasks, notifications, activity, collapsed group headers (so they can be
// expanded again), empty sections (so they can be renamed, moved or deleted) and the
// headers of the first of two axes (design 3.1).
func (r row) selectable() bool {
	return r.task != nil || r.notif != nil || r.act != nil || (r.anchor != nil && !r.anchorText) || (r.awaiting != nil && !r.awaitingText) ||
		r.collapsed || r.empty || r.parent
}

// indent is the space before a row of two axes of grouping: 2 per level.
func (r row) indent() string { return strings.Repeat("  ", r.level) }

// isHeader reports whether r is a group header (or a note).
func (r row) isHeader() bool {
	return r.task == nil && r.notif == nil && r.act == nil && r.anchor == nil && r.awaiting == nil
}

// id identifies a row for keeping the selection across reloads: an inbox row by its
// notification (several can be about one task), others by their task.
func (r row) id() string {
	switch {
	case r.notif != nil:
		return "notification:" + r.notif.GID
	case r.act != nil:
		return fmt.Sprintf("activity:%d", r.act.ID)
	case r.anchor != nil && !r.anchorText:
		return "anchor:" + r.anchor.TaskGID
	case r.awaiting != nil && !r.awaitingText:
		return "awaiting:" + r.awaiting.task.GID
	case r.task != nil:
		return r.task.GID
	}
	return ""
}

// detailRefreshAge: details (comments) older than this are re-fetched when a task is selected.
const detailRefreshAge = 5 * time.Minute

// narrowWidth: below this terminal width only the focused pane is shown.
const narrowWidth = 100

type Model struct {
	deps Deps
	ctx  context.Context
	st   styles
	dark bool // terminal background
	// noColor: the terminal shows no colors (NO_COLOR, not a TTY; tea.ColorProfileMsg):
	// the cards' tags are #name, not colored chips (Issue #268 design 7 章).
	noColor bool
	lang    i18n.Lang // display language (Deps.Lang)

	width, height int
	focus         pane
	zoom          bool // detail pane fills the screen
	detailRatio   int  // detail pane width in % of the area right of the sidebar (layout.go)
	hideSidebar   bool
	hideDetail    bool // \ hides the detail pane next to the list (layout.go detailHidden)
	listZoom      bool // Z shows the list alone (layout.go listZoomed); not remembered

	// the sidebar
	scopes      []scope
	scopeCursor int
	opening     string // project whose tasks are being fetched (lazy.go)

	// the panes: the task list (shown as a list, a board, a timeline or a calendar) and
	// the detail
	list  listState  // list.go
	vw    viewsState // the project's named views (views.go)
	mode  viewMode   // viewmode.go
	board boardState // board.go
	// the fields the open project's board cards show (embedded: cardfields.go)
	cardFieldsState
	cal    calendarState // calendar.go
	tl     timelineState // timeline.go
	detail detailState   // detailnav.go
	// scopesSeq counts the reads of the sidebar (loadScopes): only the last one's answer is
	// taken, so that one started before the desk changed does not undo a newer one.
	scopesSeq int
	cache     renderCache // the detail's Markdown and images (markdown.go)

	// overlay is the screen shown over the panes, one at a time (overlay.go)
	overlay   overlayKind
	menuPage  int         // the page of the menu shown, when it is too high for the screen
	help      helpState   // the help (help.go)
	helpFrom  overlayKind // the screen the help was opened over, and goes back to (overlayNone: the panes)
	win       window      // the space window of verbs (spacewindow.go)
	windowSeq int         // counts the write windows opened (writewindow.go)
	confirmAt time.Time   // when the confirmation open was opened (window.go tooSoon)
	// keysWin: the window that tells the keys changed is open; keysTold: it is settled
	// (keysnotice.go)
	keysWin, keysTold bool
	// the windows of the verbs s, m and o (actwindow.go), and how many were opened; a
	// section being moved, and when the heading under the cursor went away (headings.go);
	// a local task being edited before it is sent (desksend.go)
	act           *actWindow
	actSeq        int
	secMove       *sectionMove
	taskMove      *taskMove // a task being moved up and down in its section (taskorder.go)
	headLostAt    time.Time
	sendAfterEdit *deskChoice
	outboxView    outboxScreen
	waiting       waitingScreen // (waiting.go)
	apv           approvalUI    // the approvals of the agents' writes (approval.go)
	wk            *webKeys      // the passkeys' screen over the outbox overlay (P, webkeys.go)
	statusView    statusScreen
	pullView      pullScreen      // a pull request's reviews (pulls.go)
	anchorView    anchorScreen    // what hangs on an Asana task (anchor.go)
	askView       askScreen       // a question to the agent and its answer (ask.go)
	agents        agentsState     // the agents that watch, and what was asked them (askwatch.go)
	asks          *askRuns        // the questions being asked (StopAgent waits for them)
	askWin        *askWindow      // the window that asks the agent (verbs: askverbs.go)
	chatList      chatListScreen  // the conversations with the agent kept (chatlist.go)
	proposals     proposalsScreen // the proposals of a turn (proposals.go)
	// rewritten are the proposals written again, by turn (proposals.go)
	rewritten map[proposalTurn]rewritten
	// githubLoginSaid: the GitHub login problem was said once already (pulls.go)
	githubLoginSaid bool
	// ghView is GitHub's state when the sidebar was read (the heading of its Projects)
	ghView       readmodel.GitHubView
	overviewView overviewScreen
	ov           overviewPane // verbs: the overview beside the sidebar (overviewpane.go)
	goals        goalScreen

	// layers over the panes and the overlay: a chooser, and the inputs in the footer
	picker   *picker
	choosing chooserState // pickers.go
	prompt   promptState  // write.go
	search   searchState
	bulkAsk  *bulkPlan // a change to the marked tasks waiting for y/n (bulk.go)
	// bulkDeskSkipped: the local-only tasks an Asana-only bulk change left out, until its
	// confirmation takes it (desksend.go)
	bulkDeskSkipped int
	// copySeq numbers the copies (copy.go): only the last one's result is told.
	copySeq int
	// githubHeld is why GitHub's changes wait, as the last send said (ghwrite.go).
	githubHeld struct{ held, until string }
	// githubPush is the TUI's send of GitHub's changes (ghwrite.go): one running at a time,
	// again the status of a change queued while it ran, tries the sends again in a row.
	githubPush struct {
		running bool
		again   string
		tries   int
	}
	status string // transient message for the footer
	// leftSaid: status said what the user wrote and could not be saved, or the file it was
	// left in, and no key was pressed since (sayLeft, holds.go)
	leftSaid bool
	// auditNotes is what the record of the writes could not write, to tell (audit.go).
	auditNotes *auditNotes

	// writes
	desk               deskState // the local-only data (desk.go)
	acts               activityState
	selectProjectAfter string    // a project created: select it when the projects load
	start              *startRun // where to start (Deps.Start, start.go): nil once decided
	// arrive is what another process asked the TUI to open (arrive.go, Issue #297), and
	// editorOpen whether an editor runs (the TUI's loop stops meanwhile: what arrives then
	// is held, and asked about once it closes).
	arrive     arriveState
	editorOpen bool
	work       *work // the commands under way (closing.go; nil: not counted)

	// what only Asana has: its sync, outbox, inbox, plan, templates and custom fields
	asanaState
}

// asanaState is the part of the Model that only Asana has (embedded: its fields read as
// the Model's own).
type asanaState struct {
	syncState   syncState
	outbox      outboxCounts
	inbox       readmodel.InboxState // whether the notifications can be shown (inbox.go)
	inboxUnread int
	// inboxMarks are the notifications marked, by gid: never the tasks they are about
	// (inboxverbs.go; list.marked has the tasks marked)
	inboxMarks  map[string]bool
	fieldSaving map[string]bool         // fieldKey: a multi_enum toggle of it is being saved (fields.go)
	fieldQueued map[string]*queuedField // fieldKey: its latest toggle made meanwhile
	tmpl        templateState           // templates.go

	planOff map[string]planWindow // features the workspace's plan lacks (402), and until when
	planSeq uint64                // latest loadPlan in flight
}

// syncState is how the background sync is doing.
type syncState struct {
	running     bool
	err         error
	busy        bool // the last sync found another process syncing; retrying soon
	busyRetries int  // busy syncs in a row (the retry waits longer each time)
	last        time.Time
	again       bool // a write happened during a sync; sync again when it finishes
}

func New(ctx context.Context, deps Deps) *Model {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Remote == nil {
		deps.Remote = app.NewRemote(app.RemoteConfig{})
	}
	// Every write of the TUI is the TUI's (its tool: the outbox kind); what the record of the
	// writes cannot write comes back to the status line (Issue #190, audit.go).
	notes := &auditNotes{now: deps.Now}
	ctx = audit.WithNotify(audit.WithWho(ctx, audit.Who{By: desk.ByTUI}), notes.add)
	notes.add(deps.Audit.Check())
	ti := newInput()
	ti.Prompt = "/ "
	ti.Placeholder = tSearchHint.In(deps.Lang)
	m := &Model{
		deps:        deps,
		ctx:         ctx,
		lang:        deps.Lang,
		focus:       paneList,
		scopes:      []scope{{kind: scopeMyTasks, name: tDeskMyTasks.In(deps.Lang)}},
		detail:      detailState{view: viewport.New()},
		search:      searchState{input: ti},
		prompt:      promptState{input: newInput()},
		dark:        true,
		detailRatio: defaultDetailRatio,
		auditNotes:  notes,
	}
	if deps.InlineImages {
		m.cache.cellW, m.cache.cellH = imageview.CellSize()
	}
	if deps.Theme == "light" {
		m.dark = false
	}
	m.st = m.stylesNow()
	if c := append(KeyConflicts(m.lang, m.keymap(), deps.KeyBindings), LostKeys(m.lang, m.keymap(), deps.KeyBindings)...); len(c) > 0 { // told once the screen is up
		m.status = tKeyConflictPrefix.F(m.lang, strings.Join(c, tKeyConflictJoin.In(m.lang)))
	}
	if n := ClassicNotice(m.lang, deps.Keymap); n != "" { // (keysnotice.go)
		if m.status != "" {
			n = m.status + tStartAfterStatus.In(m.lang) + n
		}
		m.status = n
	}
	if n := termsafe.String(deps.RemoteNotice); n != "" { // (the socket could not be made: arrive.go)
		if m.status != "" {
			n = m.status + tStartAfterStatus.In(m.lang) + n
		}
		m.status = n
	}
	m.start = newStart(deps.Start, m.status)
	if approval.ValidLane(deps.Lane) { // (the approvals start filtered by the TUI's lane)
		m.apv.filter = laneFilter{on: true, lane: deps.Lane}
	} else {
		m.deps.Lane = ""
	}
	m.ctx = desk.WithLane(m.ctx, m.deps.Lane) // its local activity rows' lane (Issue #315)
	return m
}

// newInput returns a text input with a steady (non-blinking) cursor. Blinking adds a
// timer to every keystroke and makes the UI harder to test deterministically.
func newInput() textinput.Model {
	ti := textinput.New()
	st := ti.Styles()
	st.Cursor.Blink = false
	ti.SetStyles(st)
	return ti
}

// --- messages ---

type (
	scopesLoadedMsg struct {
		seq      int // as m.scopesSeq when the read started: an older read is dropped
		projects []readmodel.ProjectView
		inbox    readmodel.InboxState
		unread   int
		// the incomplete tasks: mine, and in each project
		mine      int
		inProject map[string]int
		err       error
		// the local-only data (desk.go): whether there is any here, its projects, its
		// activity and the revision they were read at
		deskOn        bool
		deskProjects  []readmodel.ProjectView
		acts          []readmodel.DeskActivity
		rev           int64
		anchors       []readmodel.DeskAnchorSummary // what hangs on Asana tasks (anchor.go)
		awaiting      []readmodel.AwaitingReply     // the conversations awaiting the user's reply (awaiting.go)
		waitingAgents int                           // the user's tasks agents wait on (deskassignee.go)
		placed        map[string]int                // incomplete local-only tasks in each Asana project
		deskDefault   string                        // the local default project's name ("": not read)
		// GitHub's Projects of the settings (ghprojects.go) and GitHub's state for the
		// heading of their section
		ghProjects []readmodel.ProjectView
		ghView     readmodel.GitHubView
	}
	tasksLoadedMsg struct {
		seq       int
		rows      []row
		err       error
		scope     string
		collapsed map[string]bool
		grouping  groupings                              // what a project's rows are grouped by
		dest      map[string]string                      // where the local-only tasks being sent go (desk.go)
		pulls     map[string]pullreq.Badge               // the marks of the tasks' pull requests (pulls.go)
		anchors   map[string]readmodel.DeskAnchorSummary // what hangs on Asana tasks (anchor.go)
		// cardFieldsFor: the project whose choice of what its cards show cardFields is
		// (cardfields.go), read when m.cardFieldsGen was cardFieldsGen; cardKnown: the
		// fields it has (nil: not read)
		cardFieldsFor string
		cardFields    cardChoice
		cardFieldsGen int
		cardKnown     *cardFieldsKnown
	}
	detailLoadedMsg struct {
		seq int // as m.detail.seq when the read started: an older read is dropped
		gid string
		// movedTo: gid is a local-only task sent to Asana as this task (desk.go)
		movedTo string
		d       *readmodel.TaskDetail
		me      string // the logged-in user ("" before the first sync)
		// startOffered: the start date can be set (no recent 402 for it in the workspace)
		startOffered bool
		err          error
		pulls        app.TaskPullsView      // the task's pull requests (pulls.go)
		gh           *githubDetail          // an item of a GitHub Project: what is shown with it (ghprojects.go)
		anchored     readmodel.DeskAnchored // what hangs on an Asana task on this computer (anchor.go)
	}
	detailDebounceMsg struct{ gid string }
	detailFetchedMsg  struct {
		gid string
		err error
	}
	syncDoneMsg struct {
		res readmodel.SyncResult
		err error
		at  time.Time
	}
	syncTickMsg struct{}
	statusMsg   string
)

func (m *Model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.loadLayout(), m.loadScopes(), m.loadTasks(), m.loadOutbox(), m.startSync(),
		m.settleOffline(), m.readAgents(), m.deskTick(), m.startInit())
}

// --- commands ---

func (m *Model) loadScopes() tea.Cmd {
	m.scopesSeq++
	st, seq, l := m.deps.App, m.scopesSeq, m.lang
	return func() tea.Msg {
		q := st.Query()
		msg := scopesLoadedMsg{seq: seq}
		// The revision first: a change made while the rest is read is read again.
		if msg.deskOn = q.HasDesk(); msg.deskOn {
			if msg.rev, msg.err = q.DeskRev(m.ctx); msg.err != nil {
				return msg
			}
			if msg.deskProjects, msg.err = q.DeskProjects(m.ctx); msg.err != nil {
				return msg
			}
			if msg.acts, msg.err = q.DeskActivity(m.ctx, 0, 0); msg.err != nil {
				return msg
			}
			if msg.anchors, msg.err = q.AnchorSummaries(m.ctx); msg.err != nil {
				return msg
			}
			// (read with the anchors: after a sync too, when a thread's Asana task was
			// completed without changing the desk's revision)
			if msg.awaiting, msg.err = q.AwaitingReplies(m.ctx); msg.err != nil {
				return msg
			}
			// (with the anchors too: a sent dependency done in the cache ends a wait)
			var waiting []readmodel.TaskSummary
			if waiting, _, msg.err = q.WaitingAgentsList(m.ctx, 0); msg.err != nil {
				return msg
			}
			msg.waitingAgents = len(waiting)
			if msg.placed, msg.err = q.DeskPlacedOpen(m.ctx); msg.err != nil {
				return msg
			}
			// (not read: the default name; the scopes are not lost for it, Issue #269)
			msg.deskDefault, _ = q.DeskDefaultProjectName(m.ctx, l)
		}
		ps, err := q.ListProjects(m.ctx, true)
		msg.projects, msg.err = ps, err
		if err == nil {
			msg.inbox, msg.err = st.Query().InboxState(m.ctx)
		}
		if msg.err == nil {
			msg.unread, msg.err = st.Query().UnreadNotifications(m.ctx)
		}
		if msg.err == nil {
			msg.mine, msg.inProject, msg.err = q.OpenCounts(m.ctx)
		}
		if msg.err == nil {
			msg.ghProjects, msg.ghView, msg.err = githubScopes(m.ctx, st)
		}
		return msg
	}
}

func (m *Model) loadTasks() tea.Cmd {
	return tea.Batch(m.loadList(), m.loadCalendar(), m.loadViewsIfMoved())
}

func (m *Model) loadList() tea.Cmd {
	m.list.seq++
	seq, sc, query, filter, narrow, saved := m.list.seq, m.currentScope(), m.search.query, m.list.filter, m.narrowing(), m.list.saved
	where := m.shownWhere()
	found := m.search.remote.foundFor(query)
	st, now, scopeKey := m.deps.App, m.deps.Now(), m.scopeKey()
	cardFieldsGen := m.cardFieldsGen
	needCollapsed := scopeKey != m.list.collapsedScope
	expanded := make(map[string]bool, len(m.list.expanded))
	for k, v := range m.list.expanded {
		expanded[k] = v
	}
	var subCompleted *bool
	switch filter {
	case filterAll:
	case filterCompleted:
		subCompleted = boolPtr(true)
	default:
		subCompleted = boolPtr(false)
	}
	return func() tea.Msg {
		var rows []row
		var err error
		var g groupings
		if saved != nil {
			rows, err = savedRows(m.ctx, m.lang, st, *saved, query, filter, narrow, now)
		} else {
			if sc.kind == scopeProject && query == "" {
				g = resolveGrouping(m.ctx, st, sc.project)
			}
			rows, err = queryRows(m.ctx, m.lang, st, sc, g, query, filter, where, narrow, now, found)
		}
		if err == nil {
			rows, err = withSubtasks(m.ctx, st, rows, expanded, subCompleted)
		}
		msg := tasksLoadedMsg{seq: seq, rows: rows, err: err, scope: scopeKey, grouping: g, cardFieldsGen: cardFieldsGen}
		if sc.kind == scopeProject { // (a saved search's too: the board shows the project's cards)
			if c, ok := loadCardFields(m.ctx, st, sc.project); ok { // (not read: what is shown stays)
				msg.cardFieldsFor, msg.cardFields = sc.project, c
			}
			msg.cardKnown = loadCardFieldsKnown(m.ctx, st, sc.project)
		}
		if err == nil {
			msg.dest = sendingDestinations(m.ctx, m.lang, st, rows)
			msg.pulls = pullBadges(m.ctx, m.lang, st, rows, now)
			msg.anchors = anchorMarks(m.ctx, st, rows)
		}
		if needCollapsed {
			msg.collapsed = loadCollapsed(m.ctx, st, scopeKey)
		}
		return msg
	}
}

func (m *Model) loadDetail(gid string) tea.Cmd {
	m.detail.seq++
	st, seq := m.deps.App, m.detail.seq
	if app.IsGitHubItemID(gid) { // an item of a GitHub Project (ghprojects.go)
		return m.loadGitHubItem(gid, seq)
	}
	me := m.detail.meGID
	return func() tea.Msg {
		// ReadTask reads a local-only (desk:) task from the desk, the others from the cache.
		r, err := st.Query().ReadTask(m.ctx, gid)
		d := r.Task
		if err == nil && r.MovedTo != "" && app.LocalOnly(gid) {
			return detailLoadedMsg{seq: seq, gid: gid, d: d, movedTo: r.MovedTo}
		}
		if err == nil && d == nil {
			err = readmodel.ErrNotFound
		}
		if me == "" {
			me, _ = st.Query().MeGID(m.ctx) // whose comments can be changed
		}
		offered := err == nil && (d.Place.IsDesk() || st.Query().StartDateOffered(m.ctx, gid, m.deps.Now()))
		msg := detailLoadedMsg{seq: seq, gid: gid, d: d, me: me, startOffered: offered, err: err}
		if err == nil {
			// a local-only task's too (Issue #263); none on an error: the rest is shown
			msg.pulls, _ = st.Query().PullsOfTask(m.ctx, d.GID)
		}
		if err == nil && !d.Place.IsDesk() {
			a, _ := st.Query().Anchored(m.ctx, d.GID, detailThreadShown)
			msg.anchored = oneLineAnchored(a)
		}
		return msg
	}
}

// detailLoadDelay is how long the cursor stays on a task before its detail is read from
// the cache (#223): holding j reads only the task it stops on.
var detailLoadDelay = 60 * time.Millisecond

// detailLoadSoonMsg reads the detail of gid, unless another read started meanwhile.
type detailLoadSoonMsg struct {
	seq int
	gid string
}

// loadDetailSoon reads gid's detail after detailLoadDelay, if the cursor is still on it
// (no other read of the detail started meanwhile). A read already on its way is dropped.
func (m *Model) loadDetailSoon(gid string) tea.Cmd {
	m.detail.seq++
	seq := m.detail.seq
	return m.background(tea.Tick(detailLoadDelay, func(time.Time) tea.Msg { return detailLoadSoonMsg{seq: seq, gid: gid} }))
}

func (m *Model) startSync() tea.Cmd { return m.startSyncAsked(false) }

// startSyncAsked starts a sync; asked is one the user asked for (r): GitHub is synced
// even less than a minute after the last (#104).
func (m *Model) startSyncAsked(asked bool) tea.Cmd {
	if m.syncState.running || m.deps.Remote.NeverConnects() {
		return nil
	}
	m.syncState.running = true
	remote, now := m.deps.Remote, m.deps.Now
	desk := m.deps.App.Desk(now)
	// (only what it sends counts as work: closing.go)
	o := readmodel.SyncOptions{DeferCompleted: true, Interactive: asked, BeginSend: m.beginSend()}
	return m.background(func() tea.Msg {
		// the incomplete tasks are shown first (fetchCompleted)
		res, err := remote.Sync(m.ctx, o)
		// After the push, the desk is put right (what was sent, what came back); the tasks
		// that may be in Asana are looked for there when the sync reached it (offline: only
		// what the store can tell).
		var check app.DeskChecker
		if err == nil {
			if c, cerr := remote.Checker(m.ctx); cerr == nil {
				check = c
			}
		}
		if end, eerr := o.Sending(); eerr == nil {
			defer end()
			settleDesk(m.ctx, desk, check)
		}
		return syncDoneMsg{res: res, err: err, at: now()}
	})
}

// After another process was found syncing, a sync is tried again after busyRetryMin,
// doubling each time up to busyRetryMax (each try asks Asana who is logged in).
const (
	busyRetryMin = 5 * time.Second
	busyRetryMax = time.Minute
)

// busyRetryDelay is the wait before the next try after n busy syncs in a row.
func busyRetryDelay(n int) time.Duration {
	d := busyRetryMin
	for i := 0; i < n && d < busyRetryMax; i++ {
		d *= 2
	}
	return min(d, busyRetryMax)
}

func (m *Model) retrySyncAfter(d time.Duration) tea.Cmd {
	return m.background(tea.Tick(d, func(time.Time) tea.Msg { return syncTickMsg{} }))
}

func (m *Model) scheduleSync() tea.Cmd {
	if m.deps.SyncInterval <= 0 {
		return nil
	}
	return m.background(tea.Tick(m.deps.SyncInterval, func(time.Time) tea.Msg { return syncTickMsg{} }))
}

func (m *Model) fetchDetails(gid string) tea.Cmd {
	syncer := m.asana()
	if syncer == nil || m.detail.fetchingFor == gid {
		return nil
	}
	m.detail.fetchingFor = gid
	return m.background(func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		return detailFetchedMsg{gid: gid, err: syncer.FetchDetails(ctx, gid)}
	})
}

func (m *Model) openURL(url string) tea.Cmd {
	open := m.deps.OpenURL
	if open == nil || url == "" {
		return nil
	}
	return func() tea.Msg {
		if err := open(url); err != nil {
			return statusMsg(tBrowserFailed.F(m.lang, err.Error()))
		}
		return statusMsg(tBrowserOpened.In(m.lang))
	}
}

// --- update ---

// Update handles a message, then keeps the detail pane's width in step with the layout and
// sends any inline images that need (re)sending.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch e := msg.(type) { // (arrive.go: the editor closed, or the images)
	case editorDoneMsg:
		m.editorOpen, m.arrive.backAt = false, m.deps.Now()
		msg = e.msg
	case imagesClosedMsg:
		m.arrive.imagesOpen, m.arrive.backAt = false, m.deps.Now()
		return m, nil
	}
	// what another process asks to open, and the keys right after moving to it (before
	// startStop: a key dropped there does not drop the start it made; arrive.go)
	if cmd, done := m.arriveBefore(msg); done {
		m.arriveAfter()
		m.fixListZoomFocus()
		return m, cmd
	}
	before, asked := m.picker, m.confirming()
	m.startStop(msg)                         // a key or a click before the start is decided drops it
	model, cmd := m.update(namesOnLine(msg)) // (names.go)
	m.noteConfirm(asked)
	m.arriveAfter()      // (a held place is asked about once what was being written closes)
	m.fixListZoomFocus() // (nothing but the list is drawn while it is alone; layout.go)
	if p := m.picker; p != nil && p != before && len(p.body) > 0 {
		// A confirmation (a picker with a body) is painted from a clear screen: the
		// renderer's diff from the screen before could leave a row of wide characters a
		// cell off in some terminals (seen in vhs with "→ モバイルアプリ v2").
		cmd = tea.Batch(cmd, tea.ClearScreen)
	}
	if m.inDetail() != m.detail.renderedActive {
		m.refreshDetailView() // items appear / disappear with the detail focus
	}
	m.syncDetailWidth()
	if s := m.auditNotes.take(m.lang); s != "" {
		m.status = s // what the record of the writes could not write (audit.go)
	}
	return model, tea.Batch(cmd, m.flushInline(), m.followOverview(msg), m.followActivity())
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, ok := m.updateCardFieldsMouse(msg); ok { // (the mouse is on only for it: view.go)
		return m, cmd
	}
	if cmd, ok := m.updateEdit(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateOverview(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateOverviewPane(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateBrief(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateGoals(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateProjects(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateTemplates(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateSearches(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateViews(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateDesk(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateAnchor(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateCopy(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateAsk(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateProposals(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateApprovals(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateWebKeys(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateScreen(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateLoaded(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.updateSync(msg); ok {
		return m, cmd
	}
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		model, cmd := m.handleKey(msg)
		if follow := m.letGoDetail(); follow != nil {
			cmd = tea.Batch(cmd, follow)
		}
		return model, cmd
	}
	if model, cmd, ok := m.updateLazy(msg); ok {
		return model, cmd
	}
	if model, cmd, ok := m.updatePulls(msg); ok {
		return model, cmd
	}
	if cmd, ok := m.updateGitHub(msg); ok {
		return m, cmd
	}
	if model, cmd, ok := m.updateWrite(msg); ok {
		return model, cmd
	}
	if cmd, ok := m.updateWriteWindow(msg); ok {
		return m, cmd
	}

	if m.search.active {
		var cmd tea.Cmd
		m.search.input, cmd = m.search.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

// updateScreen handles what changes how the screen is drawn: its size and colours, the
// layout, inline images, the calendar's tasks and a status line.
func (m *Model) updateScreen(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case inlineLoadedMsg:
		m.onInlineLoaded(msg)
		return nil, true
	case calendarLoadedMsg:
		m.onCalendarLoaded(msg)
		return nil, true
	case layoutLoadedMsg:
		m.applyLayout(msg)
		return m.checkKeysNotice(), true
	case keysUsedMsg: // (keysnotice.go)
		return m.onKeysUsed(msg), true
	case tea.BackgroundColorMsg:
		if m.deps.Theme == "dark" || m.deps.Theme == "light" {
			return nil, true // fixed by config
		}
		m.dark = msg.IsDark()
		m.st = m.stylesNow()
		m.refreshDetailView()
		return nil, true
	case tea.ColorProfileMsg:
		m.noColor = msg.Profile == colorprofile.NoTTY || msg.Profile == colorprofile.Ascii
		return nil, true
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.listZoom && m.narrow() { // narrowed while the list was alone: end it (#308)
			m.listZoom = false
		}
		m.fixDetailFocus() // moved to the detail on a narrow terminal, then widened
		m.layoutDetail()
		m.ensureListVisible()             // (lower or higher: one line or two, fewer or more items)
		m.tooLow()                        // (a question that can no longer be read is not answered)
		return m.wantPreview(false), true // (high enough now to split the approvals)
	case statusMsg:
		m.status = string(msg)
		return nil, true
	}
	return nil, false
}

// updateLoaded handles what was read from the cache (the sidebar, the list, the detail)
// and what was fetched from Asana for the detail.
func (m *Model) updateLoaded(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case scopesLoadedMsg:
		cmd := m.onScopesLoaded(msg)
		if msg.seq == m.scopesSeq && msg.err == nil {
			m.arrive.scopesRead = true                     // (a place to open that arrives now is looked for at once: arrive.go)
			cmd = tea.Batch(cmd, m.startOnScopes(msg.seq)) // where to start (start.go)
		}
		return cmd, true
	case tasksLoadedMsg:
		cmd := m.onTasksLoaded(msg)
		if msg.seq == m.list.seq {
			cmd = tea.Batch(cmd, m.startOnTasks(msg.seq))
		}
		return cmd, true
	case startTaskReadMsg:
		return m.onStartTaskRead(msg), true
	case taskOrderMsg:
		return m.onTaskOrder(msg), true
	case detailLoadedMsg:
		return m.onDetailLoaded(msg), true
	case detailLoadSoonMsg:
		if msg.seq != m.detail.seq || msg.gid != m.detailGID() {
			return nil, true // the cursor moved on
		}
		return m.loadDetail(msg.gid), true
	case detailDebounceMsg:
		if msg.gid != m.detailGID() || !m.needsDetailFetch() {
			return nil, true
		}
		return m.fetchDetails(msg.gid), true
	case remoteSearchMsg:
		return m.remoteSearchDone(msg), true
	case detailFetchedMsg:
		return m.onDetailFetched(msg), true
	}
	return nil, false
}

// updateSync handles a sync's end and its timer.
func (m *Model) updateSync(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case syncDoneMsg:
		return m.onSyncDone(msg), true
	case syncTickMsg:
		return m.startSync(), true
	}
	return nil, false
}

func (m *Model) onScopesLoaded(msg scopesLoadedMsg) tea.Cmd {
	if msg.seq != m.scopesSeq { // a newer read was started meanwhile
		return nil
	}
	if msg.err != nil {
		m.status = tProjectLoadError.F(m.lang, msg.err.Error())
		return nil
	}
	before, made := m.currentScope(), m.selectProjectAfter != ""
	m.inbox, m.inboxUnread = msg.inbox, msg.unread
	m.ghView = msg.ghView
	m.desk.anchors = msg.anchors // (the sidebar's 進み具合 and 見つからない: setProjects)
	m.desk.awaiting = msg.awaiting
	m.desk.waitingAgents = msg.waitingAgents
	m.setProjects(msg.projects, msg.deskProjects, msg.deskOn, msg.ghProjects)
	m.chooseTab(0) // (the counts of its tabs are known now)
	for i, s := range m.scopes {
		if s.kind == scopeProject && !s.local && s.gh == nil {
			m.scopes[i].open = msg.placed[s.project]
			if s.fetched { // (else only some of its tasks are here)
				m.scopes[i].tasks = msg.inProject[s.project]
			}
		}
		if s.kind == scopeMyTasks {
			m.scopes[i].tasks = msg.mine
		}
	}
	m.keepSectionMove()
	seen := m.applyDesk(msg)
	after := m.currentScope()
	// The inbox became (un)available, or the local project open is gone.
	if before.kind != after.kind || before.project != after.project {
		if w := m.act; w != nil && w.ofTask() && len(w.tasks) == 0 { // (it was about the project: never of another)
			m.act, m.picker = nil, nil
			m.status = tWinProjectGone.In(m.lang)
		}
		if !made && m.inDetail() { // (another list comes; the task being read stays: holdDetail)
			m.pinDetail()
		}
		return tea.Batch(seen, m.loadTasks())
	}
	// Group headers use section names from the scope, so reload when they changed
	// (e.g. after a rename or a sync).
	if !slices.Equal(before.sections, after.sections) || githubScopeChanged(before, after) {
		return tea.Batch(seen, m.loadTasks())
	}
	return seen
}

func (m *Model) onTasksLoaded(msg tasksLoadedMsg) tea.Cmd {
	if msg.seq != m.list.seq {
		return nil
	}
	if msg.err != nil {
		m.list.rows, m.list.all = nil, nil
		m.taskMove = nil
		m.pruneMarks()
		m.status = msg.err.Error()
		return nil
	}
	if msg.collapsed != nil && msg.scope == m.scopeKey() {
		m.list.collapsed, m.list.collapsedScope = msg.collapsed, msg.scope
	}
	m.list.grouping = msg.grouping
	m.onCardFieldsLoaded(msg)
	m.list.dest = msg.dest
	m.list.pulls = msg.pulls
	m.list.anchors = msg.anchors
	return m.setRows(m.activityRows(msg.rows))
}

func (m *Model) onDetailLoaded(msg detailLoadedMsg) tea.Cmd {
	if msg.gid != m.detailGID() || msg.seq != m.detail.seq {
		return nil
	}
	if msg.movedTo != "" {
		if cmd, ok := m.deskMovedOn(msg); ok {
			return cmd
		}
	}
	if msg.err != nil && m.localShown() && m.detail.task.GID == msg.gid {
		// The ⌂ tab stays: what hangs on a task that is not in the cache is still there.
		if errors.Is(msg.err, readmodel.ErrNotFound) {
			m.detail.bare = true
			m.refreshDetailView()
		} else {
			m.status = errText(m.lang, msg.err)
		}
		return nil
	}
	m.detail.gone = errors.Is(msg.err, readmodel.ErrNotFound) && m.inDetail() && m.detail.task.GID == msg.gid
	if msg.err != nil {
		if !m.detail.gone {
			m.detail.task, m.detail.bare = nil, false
		}
		m.status = errText(m.lang, msg.err)
		switch {
		case !errors.Is(msg.err, readmodel.ErrNotFound):
		case app.Can(msg.gid, capability.OpRestore):
			m.status = tDeskTaskGone.F(m.lang, deskActivity(m.lang))
		case msg.gid == m.detail.sentTo: // a local task sent to Asana, not cached yet
			m.status = tSentNotFetched.F(m.lang, m.detail.sentNote)
		default:
			m.status = tTaskNotFetched.In(m.lang)
		}
		if errors.Is(msg.err, readmodel.ErrNotFound) && m.selectedNotification() != nil {
			m.status = tNotifNotFetched.In(m.lang)
		}
	} else {
		keepScroll := m.detail.task != nil && m.detail.task.GID == msg.gid
		opened := m.detail.bare && keepScroll // (openAnchor's: only its name was known)
		m.detail.bare = false
		if !keepScroll { // another task: 項目 first
			m.detail.tab, m.detail.follow = tabFields, 0
			if m.detail.backGID == msg.gid { // (but the tab ; was pressed on)
				m.detail.tab = m.detail.backTab
			}
			m.detail.backGID = ""
		}
		m.detail.task, m.detail.me, m.detail.startOffered = msg.d, msg.me, msg.startOffered
		m.detail.meGID = msg.me
		m.detail.pulls = msg.pulls
		m.detail.gh = msg.gh
		m.detail.anchored = msg.anchored
		m.placeCursorAfterLoad(keepScroll)
		m.refreshDetailView()
		m.detail.cursor = clamp(m.detail.cursor, 0, len(m.detail.items)-1)
		if !keepScroll {
			m.detail.view.GotoTop()
		}
		m.scrollToCursor()
		if n := m.commentCount(); m.detail.follow > 0 && n >= m.detail.follow { // (the comment just written)
			m.detail.follow = 0
			if m.shownTab() == tabTalk {
				m.selectNewestComment()
			}
		}
		if msg.gh != nil { // fetched when opened, not while the cursor passes (ghprojects.go)
			if m.inDetail() {
				return m.refreshGitHubItem(msg.d)
			}
			return nil
		}
		var fetch tea.Cmd
		if opened {
			fetch = m.debounceDetail(msg.gid)
		}
		return tea.Batch(m.prepareInline(), m.refreshPulls(msg.gid), fetch)
	}
	return nil
}

func (m *Model) onDetailFetched(msg detailFetchedMsg) tea.Cmd {
	if m.detail.fetchingFor == msg.gid {
		m.detail.fetchingFor = ""
	}
	ask := m.askAfterFetch(msg.gid, msg.err) // a question waiting for these details (ask.go)
	var attErr *readmodel.AttachmentsError
	if errors.As(msg.err, &attErr) {
		m.status = attErr.Error() + attachmentsHint(m.lang, attErr)
	} else if msg.err != nil {
		m.status = tDetailOffline.F(m.lang, msg.err.Error())
		return ask
	}
	cmds := []tea.Cmd{ask}
	if m.list.expanded[msg.gid] {
		cmds = append(cmds, m.loadTasks()) // its subtasks may have just arrived
	}
	if msg.gid == m.detailGID() {
		cmds = append(cmds, m.loadDetail(msg.gid))
	}
	return tea.Batch(cmds...)
}

func (m *Model) onSyncDone(msg syncDoneMsg) tea.Cmd {
	m.syncState.running = false
	m.detail.meGID = ""                   // a sync may have logged in, or as another account: read it again
	for _, p := range msg.res.Providers { // why GitHub's changes wait, if they do (ghwrite.go)
		if p.Place == "github" {
			m.noteGitHubPush(p.Push)
		}
	}
	// After a login problem or another account, the Remote connects again next time,
	// so a login made meanwhile (asagao auth login in another terminal) is picked up.
	loginHelp := m.deps.Remote.Help(msg.err)
	if errors.Is(msg.err, readmodel.ErrLoginReplaced) {
		m.syncState.again = true // check the new login's account now, not in 5 minutes
	}
	// Another asagao (CLI, MCP server, another TUI) is syncing or sending: not an
	// error and not offline. Keep the last state and quietly try again soon.
	m.syncState.busy = readmodel.IsErrorIn(msg.err, readmodel.ErrPushBusy)
	if m.syncState.busy {
		m.syncState.again = false // the retry covers a sync requested meanwhile
		delay := busyRetryDelay(m.syncState.busyRetries)
		m.syncState.busyRetries++
		return tea.Batch(m.retrySyncAfter(delay), m.loadOutbox(), m.startOnSync(msg.err, true))
	}
	m.syncState.busyRetries = 0
	m.syncState.err = msg.err
	if readmodel.IsErrorIn(msg.err, readmodel.ErrAccountChanged) {
		m.status = m.accountChangedStatus()
	} else if loginHelp != "" {
		m.status = loginHelp
	} else if s := m.githubLoginStatus(msg.res); s != "" {
		m.status = s
	} else if s := format.SkippedProjects(m.lang, msg.res.Skipped); s != "" && msg.err == nil {
		m.status = s // the other projects were synced (#222)
	}
	cmds := []tea.Cmd{m.scheduleSync(), m.loadOutbox()}
	if msg.err == nil && msg.res.CompletedPending {
		cmds = append(cmds, m.fetchCompleted()) // syncs again (syncAgain) after it
	} else if m.syncState.again {
		m.syncState.again = false
		cmds = append(cmds, m.startSync())
	}
	if msg.err == nil {
		m.syncState.last = msg.at
		cmds = append(cmds, m.loadScopes(), m.loadTasks(), m.prefetchTemplates())
		if gid := m.detailGID(); gid != "" {
			cmds = append(cmds, m.loadDetail(gid), m.debounceDetail(gid))
		}
	} else {
		// A failed sync may have written part of the cache before it stopped, and GitHub
		// may have been synced when Asana could not be reached (Issue #283): read it again.
		cmds = append(cmds, m.loadScopes(), m.loadTasks())
		if gid := m.detailGID(); gid != "" {
			cmds = append(cmds, m.loadDetail(gid))
		}
	}
	// where to start, when it waited for this sync (start.go; after loadScopes above)
	cmds = append(cmds, m.startOnSync(msg.err, false))
	return tea.Batch(cmds...)
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if m.keysWin { // (over everything, keysnotice.go)
		return m, m.handleKeysNotice(key)
	}
	if m.tooSoon(key) { // an answer to a question only just opened (window.go)
		return m, nil
	}
	m.status, m.leftSaid = "", false

	// modal layers first: text input, overlays, the space menu
	switch {
	case m.bulkAsk != nil:
		return m.handleBulkKey(key)
	case m.prompt.mode != promptNone:
		if key == "tab" && m.verbs() && m.textFieldPrompt() { // (setwindow.go)
			m.switchTextField()
			return m, nil
		}
		model, cmd := m.handlePromptKey(msg)
		m.afterPrompt(key)
		return model, cmd
	case m.askToOpen(): // (over that window: askwatch.go)
		return m.handlePickerKey(msg)
	case m.askWin != nil: // (over whatever is shown: askverbs.go)
		return m, m.handleAskWindowKey(key)
	case m.waiting.ask != nil && m.chatScreen():
		return m, m.handleWaitAsk(key)
	case m.lanePickerOpen(): // (over the outbox overlay: approvallane.go)
		return m.handlePickerKey(msg)
	case m.waitingTakes():
		return m.handleWaitingKey(key)
	case m.showing(overlayStatuses):
		return m.handleStatusKey(key)
	case m.showing(overlayPullReviews):
		return m.handlePullReviewsKey(key)
	case m.showing(overlayAsk):
		return m.handleAskKey(key)
	case m.showing(overlayChatList) && m.verbs():
		return m, m.handleChatListVerbs(msg)
	case m.showing(overlayChatList):
		return m.handleChatListKey(key)
	case m.showing(overlayProposals):
		return m.handleProposalsKey(key)
	case m.showing(overlayOverview) && m.act == nil: // (e's window is over it)
		return m.handleOverviewKey(msg)
	case m.showing(overlayGoals):
		return m.handleGoalKey(key)
	case m.frameFocused(): // (the views' frame of v: viewwindow.go)
		return m, m.handleFrameKey(msg)
	case m.picker != nil:
		p := m.picker
		if m.cardFieldsWindow() && !p.search.typing && p.drag == nil && (key == "s" || key == "tab") {
			return m, m.openViewFrame()
		}
		model, cmd := m.handlePickerKey(msg)
		return model, tea.Batch(cmd, m.afterPicker(p, key))
	case m.act != nil: // (the windows of s, m and o: actwindow.go)
		return m.handleActKey(msg)
	case m.secMove != nil:
		return m, m.handleSectionMove(key)
	case m.taskMove != nil: // (taskorder.go)
		return m, m.handleTaskMove(key)
	case m.localTakes(key): // (after the chooser: its confirmations are over it)
		return m, m.handleAnchorKey(key)
	case m.search.active:
		return m.handleSearchKey(msg)
	case m.showing(overlayMenu) && m.verbs():
		return m.handleMoreKey(msg)
	case m.showing(overlayMenu):
		switch {
		case slices.Contains(menuNext, key):
			m.turnMenuPage(+1)
			return m, nil
		case slices.Contains(menuPrev, key):
			m.turnMenuPage(-1)
			return m, nil
		}
		m.closeOverlay(overlayMenu)
		return m, m.runMenuKey(key)
	case m.showing(overlayHelp):
		return m.handleHelpKey(msg)
	}
	if cmd, ok := m.handleTabKey(key); ok { // (detailtabs.go)
		return m, cmd
	}

	// keys that mean the same everywhere
	switch key {
	case "space":
		if m.verbs() {
			return m, m.openMore()
		}
		m.openOverlay(overlayMenu)
		m.menuPage = 0
		return m, tea.Batch(m.loadPlan(), m.prefetchTemplates()) // recheck 402 marks (#68) and templates when opening the menu
	case "?":
		m.openHelp()
		return m, nil
	case "/":
		m.search.active = true
		m.search.input.SetValue(m.search.query)
		m.search.input.CursorEnd()
		return m, m.search.input.Focus()
	case "esc", "backspace", "q":
		return m, m.back(key)
	case "tab", "shift+tab":
		switch {
		case m.zoom, m.listZoomed(): // (the list alone: no other pane to move to)
		case m.timelineActive() || m.detailHidden(): // no detail pane next to the list
			if m.focus == paneSidebar || (m.detailHidden() && m.hideSidebar) {
				m.focus = paneList
			} else {
				m.focus = paneSidebar
			}
		case key == "tab":
			m.focus = (m.focus + 1) % 3
		default:
			m.focus = (m.focus + 2) % 3
		}
		return m, nil
	}
	if cmd, ok := m.runShortcut(key); ok {
		return m, cmd
	}

	// 1〜9: the project's named views (views.go), where a list of tasks is shown; a digit
	// [keys] binds to an action is that action's (runShortcut, above)
	if len(key) == 1 && '1' <= key[0] && key[0] <= '9' {
		switch m.keyContext() {
		case ctxList, ctxBoard, ctxCalendar:
			return m, m.viewDigit(int(key[0] - '0'))
		}
	}

	// movement, by context
	switch m.keyContext() {
	case ctxDetail:
		return m, m.handleDetailKey(key)
	case ctxSidebar:
		switch key {
		case "j", "down":
			return m, m.moveScope(1)
		case "k", "up":
			return m, m.moveScope(-1)
		case "g", "home":
			return m, m.moveScope(-len(m.scopes))
		case "G", "end":
			return m, m.moveScope(len(m.scopes))
		case "enter", "l", "right":
			switch m.currentScope().kind { // (tabs of what waits: waiting.go)
			case scopeDeskAwaiting:
				return m, m.openWaitingAt(sectionReplies)
			case scopeDeskWaitingAgents:
				return m, m.openWaitingAt(sectionAgents)
			}
			m.focus = paneList
		default:
			page := m.sidebarRows()
			if d, ok := pageDelta(key, page/2, page); ok {
				return m, m.moveScope(d)
			}
		}
	case ctxBoard:
		return m.handleBoardKey(key)
	case ctxCalendar:
		return m.handleCalendarKey(key)
	case ctxList:
		if m.timelineActive() {
			if cmd, ok := m.handleTimelineKey(key); ok {
				return m, cmd
			}
		}
		fit := m.listRowsFit() // (a page is the tasks shown, not the lines)
		if d, ok := pageDelta(key, max(1, fit/2), fit); ok {
			return m, m.moveList(d)
		}
		switch key {
		case "j", "down":
			return m, m.moveList(1)
		case "k", "up":
			return m, m.moveList(-1)
		case "g", "home":
			return m, m.moveList(-len(m.list.rows))
		case "G", "end":
			return m, m.moveList(len(m.list.rows))
		case ")":
			return m, m.jumpGroup(1)
		case "(":
			return m, m.jumpGroup(-1)
		case "enter":
			if m.selectedNotification() != nil {
				return m, m.openNotification()
			}
			if m.selectedDeskActivity() != nil {
				return m, m.openDeskActivity()
			}
			if a := m.selectedAnchorRow(); a != nil { // 進み具合, 見つからない (anchor.go)
				return m, m.openAnchor(a.TaskGID, a.Name)
			}
			if a := m.selectedAwaitingRow(); a != nil { // 返事待ち (awaiting.go)
				return m, m.openAwaiting(a)
			}
			if t := m.selectedTask(); t != nil && t.SendingTo != "" {
				return m, m.openTaskDetail(t.SendingTo) // the Asana task it is being sent as
			}
			if m.selectedTask() != nil {
				return m, m.openDetail()
			} else if m.headingRow() != nil {
				return m, m.toggleGroup()
			} else if m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && m.list.rows[m.list.cursor].collapsed {
				return m, m.toggleGroup() // expand
			}
		case "l", "right":
			return m, m.expandOrOpen()
		case "h", "left":
			return m, m.collapseOrUp()
		}
	}
	return m, nil
}

// back handles esc / backspace / q: leave the innermost thing (a subtask opened in the
// detail, the full-screen detail, the search, the detail focus); q quits at the top.
func (m *Model) back(key string) tea.Cmd {
	// esc (keyClearSearch) takes the marks off before anything else, the search after the
	// detail and the full screen (below)
	if key == keyClearSearch && m.clearMarks() {
		return nil
	}
	if m.inDetail() {
		if cmd, ok := m.popDetail(); ok {
			return cmd
		}
	}
	switch {
	case m.zoom:
		m.zoom, m.detail.pinned = false, false
		m.focus = paneList
		if t := m.selectedTask(); t == nil || len(m.detail.stack) > 0 {
			m.detail.stack = nil // opened from the calendar or a subtask: back to the list's task
			if t == nil {
				m.detail.task, m.detail.bare = nil, false // (nothing of the list: what was opened over it)
			}
			if t != nil {
				return m.loadDetail(t.GID)
			}
		}
		return nil
	case key != "q" && m.search.query != "":
		m.search.query = ""
		m.search.input.Reset()
		return m.loadTasks()
	case m.listZoomed(): // after the search, before the detail pane; q does not quit
		m.listZoom = false
		return nil
	case m.focus == paneDetail:
		m.focus = paneList
		return nil
	case key == "q" && m.narrow() && m.focus != paneSidebar:
		m.focus--
		return nil
	case key == "q":
		return tea.Quit
	case m.verbs() && key == "esc" && !m.hideSidebar: // nothing left to close: the pane on the left
		m.focus = paneSidebar
	}
	return nil
}

// searchState is the search in the footer (/): the text typed and what Asana found for it.
type searchState struct {
	input  textinput.Model
	active bool // input has focus
	query  string
	remote remoteFound // what Asana found for a search (remotesearch.go)
}

func (m *Model) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "esc":
		m.search.active = false
		m.search.input.Blur()
		m.search.input.Reset()
		if m.search.query != "" {
			m.search.query = ""
			return m, m.loadTasks()
		}
		return m, nil
	case "enter":
		m.search.active = false
		m.search.input.Blur()
		m.focus = paneList
		return m, nil
	case "tab": // Asana's too (verbs; found by its action's own rules: remotesearch.go)
		if m.verbs() {
			return m, m.searchAsana()
		}
	case "up", "ctrl+p":
		return m, m.moveList(-1) // move through results while typing
	case "down", "ctrl+n":
		return m, m.moveList(1)
	}
	var cmd tea.Cmd
	m.search.input, cmd = m.search.input.Update(msg)
	if q := m.search.input.Value(); q != m.search.query {
		m.search.query = q
		return m, tea.Batch(cmd, m.loadTasks())
	}
	return m, cmd
}

// --- state helpers ---

func (m *Model) currentScope() scope {
	if m.scopeCursor < len(m.scopes) {
		return m.scopes[m.scopeCursor]
	}
	return m.scopes[0]
}

// setProjects lays out the sidebar: My Tasks and the inbox, the local-only data (when
// deskOn: 手元の動き and the local projects), then Asana's projects, then GitHub's Projects
// of the settings (ghprojects.go).
func (m *Model) setProjects(ps, deskPs []readmodel.ProjectView, deskOn bool, ghPs []readmodel.ProjectView) {
	current := m.currentScope()
	scopes := []scope{{kind: scopeMyTasks, name: tDeskMyTasks.In(m.lang)}, m.inboxScope()}
	if deskOn {
		scopes = append(scopes, scope{kind: scopeDeskActivity, name: tDeskActivityName.In(m.lang)})
		if !m.verbs() { // (in verbs they are tabs of what waits: waiting.go)
			// (always, under 手元の動き: a line that came and went would move the cursor)
			scopes = append(scopes, scope{kind: scopeDeskAwaiting, name: tAwaitingScope.In(m.lang), open: len(m.desk.awaiting)})
			// (always, under 返事待ち: Issue #296, design-tui.md 7.2)
			scopes = append(scopes, scope{kind: scopeDeskWaitingAgents, name: tWaitingAgentsScope.In(m.lang), open: m.desk.waitingAgents})
		}
		for _, s := range m.anchorScopes() {
			if m.verbs() && s.kind == scopeDeskProgress && current.kind != s.kind { // (only while it is open: goProgress)
				continue
			}
			scopes = append(scopes, s)
		}
		for _, p := range deskPs {
			if p.Archived { // (as Asana's archived projects are not listed)
				continue
			}
			// (on one line: a local project's name may hold line breaks, which would break
			// the sidebar's and the header's lines, Issue #275)
			scopes = append(scopes, scope{kind: scopeProject, name: desk.OneLine(p.Name), project: p.GID, sections: p.Sections,
				group: deskSectionTitle(m.lang), fetched: true, local: true, open: p.OpenTasks})
		}
	}
	for _, p := range ps {
		scopes = append(scopes, scope{kind: scopeProject, name: p.Name, project: p.GID, sections: p.Sections, status: p.Status,
			group: format.ProjectGroup(m.lang, p), fetched: !p.Unfetched, permalink: p.PermalinkURL})
	}
	for _, p := range ghPs {
		scopes = append(scopes, githubScope(p))
	}
	m.scopes = scopes
	m.scopeCursor = 0
	inboxSlot := func(k scopeKind) bool { return k == scopeInbox || k == scopeRecent }
	for i, s := range scopes {
		if (s.kind == current.kind || inboxSlot(s.kind) && inboxSlot(current.kind)) && s.project == current.project &&
			githubSpec(s) == githubSpec(current) {
			m.scopeCursor = i
		}
	}
	if m.selectProjectAfter != "" { // a project just created
		for i, s := range scopes {
			if s.project == m.selectProjectAfter {
				m.scopeCursor = i
				m.selectProjectAfter = ""
			}
		}
	}
}

func (m *Model) moveScope(delta int) tea.Cmd {
	next := clamp(m.scopeCursor+delta, 0, len(m.scopes)-1)
	if next == m.scopeCursor {
		return nil
	}
	m.scopeCursor = next
	m.list.saved = nil // the sidebar leaves a saved search
	m.list.cursor, m.list.offset = 0, 0
	m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
	return tea.Batch(m.loadTasks(), m.openProjectLater(), m.markDeskSeen())
}

// setRows replaces the list, keeping the selected task if it is still there.
func (m *Model) setRows(rows []row) tea.Cmd {
	cmd := m.placeRows(rows)
	return tea.Batch(cmd, m.refreshBulkPicker()) // after pruneMarks (showRows) narrowed it
}

// placeRows is setRows without the chooser for the marked tasks.
func (m *Model) placeRows(rows []row) tea.Cmd {
	var prev string
	if t := m.selectedTask(); t != nil {
		prev = t.GID
	}
	prevRow := prev
	if !m.boardActive() && m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) &&
		(m.list.rows[m.list.cursor].notif != nil || m.list.rows[m.list.cursor].awaiting != nil || m.list.rows[m.list.cursor].actLines) {
		prevRow = m.list.rows[m.list.cursor].id()
	}
	// When a reload of the same scope drops the selected task (completed, moved away), keep
	// the cursor where it was instead of going back to the top.
	near, heading := 0, ""
	key := m.scopeKey()
	sameScope := m.list.scope == key
	if sameScope {
		near = m.list.cursor
		if r := m.headingRow(); r != nil && !(m.list.top && near == 0) {
			heading = r.key
		}
	} else {
		m.list.scope = key
	}
	m.list.top = false
	if m.secMove != nil { // (the order being chosen, not the cache's)
		rows = sectionBlocks(rows, m.currentScope().sections)
	}
	rows = m.keepTaskMove(rows) // (as above: taskorder.go)
	m.list.all = rows
	m.showRows()
	target := prevRow
	chosen := m.list.selectAfter != "" && m.listed(m.list.selectAfter)
	if chosen {
		target = m.list.selectAfter
	}
	m.list.selectAfter = ""
	if heading != "" && target == "" {
		m.keepHeading(heading, near)
	} else {
		m.selectInListNear(target, near)
	}
	if m.boardActive() {
		m.selectInBoard(target)
	}
	if m.taskMove != nil {
		m.cursorToMoved(m.taskMove.gid)
	}
	if sameScope && !chosen { // (a task made or opened from elsewhere is moved to)
		m.holdDetail()
	}
	if m.detail.pinned && (m.zoom || m.focus == paneDetail) && len(m.detail.stack) > 0 { // (whatever is selected in the list: openAnchor, holdDetail)
		return m.loadDetail(m.detailGID())
	}
	if t := m.selectedTask(); t == nil || t.GID != prev {
		m.resetDetailNav()
	}
	t := m.selectedTask()
	if t == nil {
		m.detail.task = nil
		m.refreshDetailView()
		return nil
	}
	if gid := m.detailGID(); gid != t.GID || (t.GID == prev && m.detail.task != nil) {
		return m.loadDetail(gid) // refresh in place (or the subtask opened in the detail)
	}
	return tea.Batch(m.loadDetail(t.GID), m.debounceDetail(t.GID))
}

// listed reports whether gid is in the task list (or on the board).
func (m *Model) listed(gid string) bool {
	for _, r := range m.list.all {
		if r.task != nil && r.task.GID == gid {
			return true
		}
	}
	return false
}

// selectInList puts the list cursor on gid, or on the first task if gid is not listed.
func (m *Model) selectInList(gid string) { m.selectInListNear(gid, 0) }

// selectInListNear puts the list cursor on gid, or, if gid is not listed, on the first task
// at or after row near (the last task before it when there is none after).
func (m *Model) selectInListNear(gid string, near int) {
	m.list.cursor = -1
	for i, r := range m.list.rows {
		if gid != "" && r.id() == gid {
			m.list.cursor = i
			break
		}
	}
	for i, r := range m.list.rows {
		if m.list.cursor < 0 && r.task != nil && r.task.GID == gid {
			m.list.cursor = i
		}
	}
	if m.list.cursor < 0 && len(m.list.rows) > 0 {
		near = clamp(near, 0, len(m.list.rows)-1)
		// with two axes, a task before the headers the cursor stops on (design 3.1)
		if m.twoAxes() {
			if m.list.cursor = m.nextItemRow(near, 1); m.list.cursor < 0 {
				m.list.cursor = m.nextItemRow(near, -1)
			}
		}
		if m.list.cursor < 0 {
			m.list.cursor = m.nextTaskRow(near, 1)
		}
		if m.list.cursor < 0 {
			m.list.cursor = m.nextTaskRow(near, -1)
		}
	}
	m.ensureListVisible()
}

// nextItemRow is nextTaskRow skipping the headers: the first row at or after i in direction
// dir that is a task (or another item), or -1.
func (m *Model) nextItemRow(i, dir int) int {
	for ; i >= 0 && i < len(m.list.rows); i += dir {
		if r := m.list.rows[i]; r.selectable() && !r.isHeader() {
			return i
		}
	}
	return -1
}

func (m *Model) moveList(delta int) tea.Cmd {
	if len(m.list.rows) == 0 {
		return nil
	}
	dir := 1
	if delta < 0 {
		dir = -1
	}
	target := clamp(m.list.cursor+delta, 0, len(m.list.rows)-1)
	next := m.nextTaskRow(target, dir)
	if next < 0 {
		next = m.nextTaskRow(target, -dir)
	}
	if next < 0 || next == m.list.cursor {
		return nil
	}
	m.list.cursor = next
	m.ensureListVisible()
	m.resetDetailNav()
	t := m.selectedTask()
	if t == nil { // a collapsed group header
		return nil
	}
	return tea.Batch(m.loadDetailSoon(t.GID), m.debounceDetail(t.GID))
}

// nextTaskRow returns the first task row at or after i in direction dir, or -1.
func (m *Model) nextTaskRow(i, dir int) int {
	for ; i >= 0 && i < len(m.list.rows); i += dir {
		if m.list.rows[i].selectable() {
			return i
		}
	}
	return -1
}

func (m *Model) selectedTask() *readmodel.TaskSummary {
	if m.boardActive() {
		return m.boardSelected()
	}
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return nil
	}
	return m.list.rows[m.list.cursor].task
}

func (m *Model) debounceDetail(gid string) tea.Cmd {
	if m.asana() == nil || !app.Can(gid, capability.OpFetch) { // (the desk's tasks are never asked of Asana)
		return nil
	}
	return m.background(tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return detailDebounceMsg{gid: gid} }))
}

func (m *Model) needsDetailFetch() bool {
	if m.detail.task == nil || m.detail.task.DetailsFetchedAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, m.detail.task.DetailsFetchedAt)
	return err != nil || m.deps.Now().Sub(t) > detailRefreshAge
}

func (m *Model) narrow() bool { return m.width > 0 && m.width < narrowWidth }

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return min(max(v, lo), hi)
}

// syncStatus is shown in the header.
func (m *Model) syncStatus() (string, bool) {
	l := m.lang
	switch {
	case m.syncState.running:
		return tSyncing.F(l, markSyncing), true
	case m.syncState.busy:
		return tSyncBusy.F(l, markSyncing), true
	case readmodel.IsErrorIn(m.syncState.err, readmodel.ErrAccountChanged):
		return tSyncAccount.F(l, markOffline), false
	case m.deps.Remote.NeverConnects():
		return tSyncOffline.F(l, markOffline), false
	case errors.Is(m.syncState.err, readmodel.ErrNotLoggedIn):
		return tSyncNotLoggedIn.F(l, markOffline), false
	case m.deps.Remote.Help(m.syncState.err) != "":
		return tSyncLogInAgain.F(l, markOffline), false
	case m.syncState.err != nil:
		if errors.Is(m.syncState.err, context.Canceled) {
			return "", true
		}

		return tSyncOfflineErr.F(l, shortErr(l, m.syncState.err)), false
	case !m.syncState.last.IsZero():
		return tSyncDone.F(l, m.syncState.last.Format("15:04")), true
	}
	return "", true
}

// attachmentsHint explains the most likely fix for an attachments error.
func attachmentsHint(l i18n.Lang, e *readmodel.AttachmentsError) string {
	if strings.Contains(e.Error(), "403") || strings.Contains(e.Error(), "scope") {
		return tAttachmentsHint.In(l)
	}
	return ""
}

// shortErr is the start of err in l, without terminal control characters (a sync error
// can carry what Asana or the network said; Issue #201).
func shortErr(l i18n.Lang, err error) string {
	s := strings.Join(strings.Fields(termsafe.String(i18n.Message(l, err))), " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40]) + "…"
	}
	return s
}
