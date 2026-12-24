package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The local-only data (the desk, Issue #99, design.md 4 章) on the screen: the 手元
// section of the sidebar, its activity (手元の動き), and noticing what other processes (an
// agent through MCP or the CLI) change on it while the TUI is open.

// DeskPollInterval is how often the TUI reads the desk's revision (one row) to notice
// changes made by other processes (Deps.DeskPoll).
const DeskPollInterval = 2 * time.Second

const (
	// deskNoticeFor is how long the footer tells what another process changed.
	deskNoticeFor = 5 * time.Second
	// deskRecentAI: a change by an agent this recent is in the local color (the list, the
	// header); deskHeaderAI: the header shows the last one at most this long after it.
	deskRecentAI = 10 * time.Minute
	deskHeaderAI = 24 * time.Hour
	// deskWhoMinWidth: a list narrower than this (inside) leaves out who changed a task
	// (the detail pane shows it).
	deskWhoMinWidth = 40
	// deskActivityProjectMinWidth: a 手元の動き narrower than this leaves out the projects.
	deskActivityProjectMinWidth = 56
)

// The words the screens use for the desk (the others are in text_desk.go).
const deskAsanaHeading = "Asana"

// deskSectionTitle is the heading of the sidebar's 手元 section, in l.
func deskSectionTitle(l i18n.Lang) string { return markLocal + " " + tDeskSectionTitle.In(l) }

// deskActivity is the name of 手元の動き with its mark (where a delete can be put back).
func deskActivity(l i18n.Lang) string { return markLocal + " " + tDeskActivityName.In(l) }

// deskWhoSync is the key of what the sync changed among deskNotice's front ends (AI, CLI).
const deskWhoSync = "sync"

// deskState is what the TUI knows of the desk besides its projects (the scopes).
type deskState struct {
	on       bool  // the desk can be read here: its section is shown
	rev      int64 // its revision when last read (DeskRev)
	revKnown bool
	// asanaRev is Asana's cache's revision when last read (Query.Revs, Issue #283): when
	// another process raised it since, the cache is read again (reloadAsana).
	asanaRev      int64
	asanaRevKnown bool
	acts          []readmodel.DeskActivity // its activity, newest first (as kept)
	// defaultName is the local default project's name (作業メモ) as last read: the task
	// prompt's guide line says it ("": not read, the default name)
	defaultName string
	// anchors: what hangs on each Asana task, newest change first (anchor.go)
	anchors []readmodel.DeskAnchorSummary
	// awaiting: the tasks whose local conversation awaits the user's reply, the newest
	// question first (awaiting.go)
	awaiting []readmodel.AwaitingReply
	// waitingAgents: how many of the user's tasks agents' tasks wait on (deskassignee.go)
	waitingAgents int
	// seen is the newest activity seen in 手元の動き (kept with the layout): what is newer
	// and by an agent is counted as unread in the sidebar.
	seen int64
	// notified is the newest activity the footer took into account: what is newer and not
	// by the TUI is told once.
	notified      int64
	notifiedKnown bool
	notice        string // the footer's message about it, while shown
	noticeUntil   time.Time
}

type (
	deskTickMsg struct{}
	revsMsg     struct {
		revs readmodel.Revs
		err  error
	}
	// deskTargetMsg: where an activity row of 手元の動き leads (enter).
	deskTargetMsg struct {
		act  readmodel.DeskActivity
		kind string // app.DeskKindTask / app.DeskKindProject, "" when it is gone
		read app.TaskRead
		err  error
	}
)

// deskTick waits for the next read of the desk's revision (none when Deps.DeskPoll is 0,
// as in tests, which send deskTickMsg themselves).
func (m *Model) deskTick() tea.Cmd {
	if m.deps.DeskPoll <= 0 {
		return nil
	}
	return m.background(tea.Tick(m.deps.DeskPoll, func(time.Time) tea.Msg { return deskTickMsg{} }))
}

// readRevs reads the desk's revision and Asana's cache's, in one statement.
func (m *Model) readRevs() tea.Cmd {
	st := m.deps.App
	return m.background(func() tea.Msg {
		revs, err := st.Query().Revs(m.ctx)
		return revsMsg{revs: revs, err: err}
	})
}

// settleDesk puts the desk right after a sync (app.Desk.Settle): check is the syncer when
// it reached Asana (the tasks that may be in Asana are looked for there), nil offline.
func settleDesk(ctx context.Context, d *app.Desk, check app.DeskChecker) {
	_, _ = d.Settle(ctx, check) // best effort: the next sync settles what is left
}

// settleOffline settles the desk without Asana (no syncer at all: asagao --offline).
func (m *Model) settleOffline() tea.Cmd {
	if !m.deps.Remote.NeverConnects() || m.deps.App == nil {
		return nil
	}
	d := m.deps.App.Desk(m.deps.Now)
	return func() tea.Msg {
		settleDesk(m.ctx, d, nil)
		return nil
	}
}

func (m *Model) updateDesk(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case deskTickMsg:
		m.expireDeskNotice()
		// (the approvals an agent queued meanwhile are counted too: approval.go; and the
		// agents that watch and what was asked them: askwatch.go)
		return tea.Batch(m.readRevs(), m.background(m.loadApprovals()), m.background(m.readAgents()), m.findChatsGone(), m.deskTick()), true
	case revsMsg:
		return m.onRevs(msg), true
	case deskTargetMsg:
		return m.goToDeskTarget(msg), true
	case activitySideMsg: // (activityverbs.go)
		m.onActivitySide(msg)
		return nil, true
	}
	return nil, false
}

// onRevs takes the revisions just read: what another process changed is read again, the
// desk's (reloadDesk) or Asana's cache's (reloadAsana), each once when both changed.
func (m *Model) onRevs(msg revsMsg) tea.Cmd {
	if msg.err != nil {
		return nil // tried again at the next tick
	}
	desk := !m.desk.revKnown || msg.revs.Desk != m.desk.rev
	m.desk.rev, m.desk.revKnown = msg.revs.Desk, true
	asana := app.AsanaChangedElsewhere(m.desk.asanaRev, m.desk.asanaRevKnown, msg.revs)
	m.desk.asanaRev, m.desk.asanaRevKnown = msg.revs.Asana, true
	switch {
	case asana && desk:
		cmd := m.reloadAsana()
		if m.localShown() { // the rest of reloadDesk
			cmd = tea.Batch(cmd, m.loadAnchor(m.anchorView.gid))
		}
		return cmd
	case asana:
		return m.reloadAsana()
	case desk:
		return m.reloadDesk()
	}
	return nil
}

// reloadAsana reads Asana's cache again after another process changed it (Issue #283), as
// a sync's end does: the sidebar, the list, the open detail and the unsent count. Nothing
// is asked of Asana, and nothing is said in the footer.
func (m *Model) reloadAsana() tea.Cmd {
	cmds := []tea.Cmd{m.loadScopes(), m.loadTasks(), m.loadOutbox()}
	if g := m.detailGID(); g != "" {
		cmds = append(cmds, m.loadDetail(g))
	}
	return tea.Batch(cmds...)
}

// reloadDesk reads again what shows the desk: the sidebar (with the activity), the list
// when it shows local-only tasks or the activity, and the detail of a local-only task.
func (m *Model) reloadDesk() tea.Cmd {
	cmds := []tea.Cmd{m.loadScopes()}
	if m.deskListShown() {
		cmds = append(cmds, m.loadTasks())
	}
	// The detail of a local-only task, or of an Asana task (what hangs on it: anchor.go).
	if d := m.detail.task; d != nil && d.GitHub == nil {
		if g := m.detailGID(); g != "" {
			cmds = append(cmds, m.loadDetail(g))
		}
	}
	if m.localShown() {
		cmds = append(cmds, m.loadAnchor(m.anchorView.gid))
	}
	return tea.Batch(cmds...)
}

// deskListShown reports whether the list may show something of the desk.
func (m *Model) deskListShown() bool {
	sc := m.currentScope()
	if sc.local || sc.kind.deskOnly() || m.search.query != "" {
		return true
	}
	if sc.kind == scopeProject && sc.gh == nil { // an Asana project: local-only tasks may be placed in it
		return true
	}
	for _, r := range m.list.all {
		// (an Asana task: what hangs on it is marked on its row, anchor.go)
		if r.task != nil && r.task.GitHub == nil {
			return true
		}
	}
	return false
}

// applyDesk takes what loadScopes read of the desk: its activity, and the revision it
// was read at. It tells in the footer what other processes changed since it last looked
// and marks the activity seen while 手元の動き is open.
func (m *Model) applyDesk(msg scopesLoadedMsg) tea.Cmd {
	m.desk.on = msg.deskOn
	m.desk.acts = msg.acts
	m.desk.defaultName = msg.deskDefault
	if !m.desk.revKnown || msg.rev > m.desk.rev {
		m.desk.rev, m.desk.revKnown = msg.rev, true
	}
	m.noteDeskActivity()
	return m.markDeskSeen()
}

// newestDeskActivity is the id of the newest activity row (0 for none).
func (m *Model) newestDeskActivity() int64 {
	if len(m.desk.acts) == 0 {
		return 0
	}
	return m.desk.acts[0].ID
}

// noteDeskActivity tells in the footer, for a few seconds, what was changed on the desk
// since the last look by each front end other than the TUI ("AI が手元のタスクを 3 件変え
// ました"), unless the footer already says something. The first look tells nothing.
func (m *Model) noteDeskActivity() {
	newest := m.newestDeskActivity()
	if !m.desk.notifiedKnown || newest < m.desk.notified {
		m.desk.notified, m.desk.notifiedKnown = newest, true
		return
	}
	text := deskNotice(m.lang, m.desk.acts, m.desk.notified)
	m.desk.notified = newest
	if text == "" || m.status != "" {
		return
	}
	m.status, m.desk.notice, m.desk.noticeUntil = text, text, m.deps.Now().Add(deskNoticeFor)
}

// deskNotice says what the activity after id `after` changed, by front end other than
// the TUI: how many local-only tasks each changed ("AI が手元のタスクを 2 件、CLI が 1 件変え
// ました"), or how many things of the desk when some are projects or sections ("手元を"),
// and what the sync changed ("同期で手元のタスクが 1 件変わりました").
func deskNotice(l i18n.Lang, acts []readmodel.DeskActivity, after int64) string {
	targets := map[string]map[string]bool{}
	onlyTasks := map[bool]bool{false: true, true: true} // by the sync, by the others
	var sends []string                                  // what agents sent to Asana by themselves (Issue #151 段 4), said first
	for _, a := range acts {
		if a.ID <= after {
			break
		}
		if desk.Action(a.Action) == desk.ActionSendCommentAuto {
			sends = append(sends, tDeskNoticeComment.F(l, format.DeskActor(l, a.By), truncateRunes(desk.OneLine(a.Name), 30)))
			continue
		}
		who := ""
		switch {
		case a.By == desk.ByTUI:
			continue
		case desk.IsAI(a.By):
			who = "AI"
		case a.By == desk.ByCLI:
			who = "CLI"
		default:
			who = deskWhoSync
		}
		if targets[who] == nil {
			targets[who] = map[string]bool{}
		}
		targets[who][a.TargetGID] = true
		if deskProjectActions[desk.Action(a.Action)] {
			onlyTasks[who == deskWhoSync] = false
		}
	}
	var parts, sentences []string
	for _, who := range []string{"AI", "CLI"} {
		if n := len(targets[who]); n > 0 {
			switch {
			case len(parts) > 0:
				parts = append(parts, tDeskNoticeMore.F(l, who, n))
			case onlyTasks[false]:
				parts = append(parts, tDeskNoticeFirstTasks.N(l, n, n, who))
			default:
				parts = append(parts, tDeskNoticeFirstDesk.N(l, n, n, who))
			}
		}
	}
	if len(parts) > 0 {
		sentences = append(sentences, tDeskNoticeChanged.F(l, strings.Join(parts, tBulkListSep.In(l))))
	}
	if n := len(targets[deskWhoSync]); n > 0 {
		said := tDeskNoticeSyncDesk
		if onlyTasks[true] {
			said = tDeskNoticeSyncTasks
		}
		sentences = append(sentences, said.N(l, n, n))
	}
	if len(sends) > 1 {
		sends = []string{tDeskNoticeOthers.F(l, sends[len(sends)-1], len(sends)-1)}
	}
	return strings.Join(append(sends, sentences...), tDeskNoticeSep.In(l))
}

// deskProjectActions are the activity of projects and sections (not of tasks).
var deskProjectActions = map[desk.Action]bool{
	desk.ActionCreateProject: true, desk.ActionUpdateProject: true, desk.ActionDeleteProject: true,
	desk.ActionSendProject: true, desk.ActionCreateSection: true, desk.ActionRenameSection: true,
	desk.ActionMoveSection: true, desk.ActionDeleteSection: true,
}

// expireDeskNotice takes the footer's message about the desk away once it was shown for
// deskNoticeFor (and nothing else was said meanwhile).
func (m *Model) expireDeskNotice() {
	if m.desk.notice == "" || m.deps.Now().Before(m.desk.noticeUntil) {
		return
	}
	if m.status == m.desk.notice {
		m.status = ""
	}
	m.desk.notice = ""
}

// markDeskSeen marks the activity seen while 手元の動き is open (kept with the layout). In
// verbs only x does (markActivitySeen).
func (m *Model) markDeskSeen() tea.Cmd {
	if m.verbs() || m.currentScope().kind != scopeDeskActivity {
		return nil
	}
	if newest := m.newestDeskActivity(); newest > m.desk.seen {
		m.desk.seen = newest
		return m.saveLayout()
	}
	return nil
}

// deskUnread is how many changes by agents are newer than what was seen in 手元の動き.
func (m *Model) deskUnread() int {
	n := 0
	for _, a := range m.desk.acts {
		if a.ID <= m.desk.seen {
			break
		}
		if desk.IsAI(a.By) {
			n++
		}
	}
	return n
}

// lastDeskAI is when an agent last changed the desk (zero for never, as kept).
func (m *Model) lastDeskAI() time.Time {
	for _, a := range m.desk.acts {
		if desk.IsAI(a.By) {
			at, _ := time.Parse(time.RFC3339Nano, a.At)
			return at
		}
	}
	return time.Time{}
}

// deskHeaderAI is the header's "⌂ AI 2分" (the last change by an agent): in the local
// color within deskRecentAI, dim within deskHeaderAI, "" before that.
func (m *Model) deskHeaderAI() string {
	at := m.lastDeskAI()
	if at.IsZero() {
		return ""
	}
	now := m.deps.Now()
	age := now.Sub(at)
	text := markLocal + " AI " + shortAgo(m.lang, at, now)
	switch {
	case age < deskRecentAI:
		return m.st.localText.Render(text)
	case age < deskHeaderAI:
		return m.st.dim.Render(text)
	}
	return ""
}

// shortAgo says how long ago at was, in a few columns of l: 今, 2分, 3時間, 昨日, 4日, 11/2.
func shortAgo(l i18n.Lang, at, now time.Time) string {
	at = at.In(now.Location())
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return tAgoNow.In(l)
	case d < time.Hour:
		return tAgoMinutes.F(l, int(d.Minutes()))
	case d < 24*time.Hour && at.Format(time.DateOnly) == now.Format(time.DateOnly):
		return tAgoHours.F(l, int(d.Hours()))
	case at.Format(time.DateOnly) == now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tAgoYesterday.In(l)
	case d < 7*24*time.Hour:
		return tAgoDays.F(l, int(d.Hours()/24)+1)
	case at.Year() != now.Year():
		return at.Format("06/1/2")
	}
	return at.Format("1/2")
}

// deskWho is what a local-only task's row shows on its right of who last changed it:
// "AI·2分" or "CLI·昨日" ("" when the TUI (the user) or asagao itself did), and whether it
// is an agent's recent change (shown in the local color).
func deskWho(l i18n.Lang, t *readmodel.TaskSummary, now time.Time) (string, bool) {
	who := ""
	switch {
	case desk.IsAI(t.ChangedBy):
		who = "AI"
	case t.ChangedBy == desk.ByCLI:
		who = "CLI"
	default:
		return "", false
	}
	at, err := time.Parse(time.RFC3339Nano, t.ChangedAt)
	if err != nil {
		return who, false
	}
	return who + "·" + shortAgo(l, at, now), who == "AI" && now.Sub(at) < deskRecentAI
}

// deskPaneTitle is the title of a pane that shows a local project ("⌂ 作業メモ — Asana
// には送りません"), "" for any other.
func (m *Model) deskPaneTitle() string {
	if sc := m.currentScope(); sc.local && m.search.query == "" && m.list.saved == nil {
		return markLocal + " " + sc.name + " — " + tDeskNotSent.In(m.lang)
	}
	return ""
}

// deskMovedOn shows, in the detail opened on a local task (its stack), the Asana task it
// was sent to (msg.movedTo) and says so; ok is false when the detail follows the list (the
// list is read again without the task) and the Asana task is shown as it was read, if
// it was.
func (m *Model) deskMovedOn(msg detailLoadedMsg) (tea.Cmd, bool) {
	name, l := "", m.lang
	if d := m.detail.task; d != nil && d.GID == msg.gid {
		name = tDeskMovedName.F(l, d.Name)
	}
	m.status = tDeskSentAsanaShown.F(l, name)
	m.detail.sentTo, m.detail.sentNote = msg.movedTo, tDeskSentAsana.F(l, name)
	if localgid.IsGitHub(msg.movedTo) { // sent to GitHub (Issue #106)
		m.status = tDeskSentGitHubShown.F(l, name)
		m.detail.sentNote = tDeskSentGitHub.F(l, name)
	}
	if n := len(m.detail.stack); n > 0 {
		m.detail.stack[n-1] = msg.movedTo
		m.detail.cursor = 0
		return tea.Batch(m.loadDetail(msg.movedTo), m.debounceDetail(msg.movedTo)), true
	}
	return nil, msg.d == nil
}

// --- the desk's errors ---

// deskDeleteError is the error of a delete (errText says ErrDeskSending as
// tDeskDeleteSending only then, tDeskSendingNow otherwise).
type deskDeleteError struct{ err error }

func (e *deskDeleteError) Error() string { return e.err.Error() }
func (e *deskDeleteError) Unwrap() error { return e.err }

// Localize is the error in l, as the error it marks says it (i18n.Message).
func (e *deskDeleteError) Localize(l i18n.Lang) string { return i18n.Message(l, e.err) }

// deskDeleteErr marks err (nil stays nil) as the error of a delete.
func deskDeleteErr(err error) error {
	if err == nil {
		return nil
	}
	return &deskDeleteError{err: err}
}

// errText is err as the status line says it: the errors of the desk (a local task deleted
// by another process, sent to Asana, put back twice, ...) in l, the others as
// i18n.Message writes them (in l when they are made of pairs). It has no terminal control
// characters: an error can carry text from outside (Issue #201).
func errText(l i18n.Lang, err error) string { return termsafe.String(errWords(l, err)) }

func errWords(l i18n.Lang, err error) string {
	var ns *app.DeskNotSavedError
	var sent *readmodel.DeskSentError
	var copying *readmodel.DeskCopySendingError
	var unsupported *app.DeskUnsupportedError
	switch {
	case errors.As(err, &ns):
		if ns.Path != "" {
			return tDeskNotSavedKept.F(l, errText(l, ns.Err), ns.Path)
		}
		return tDeskNotSaved.F(l, errText(l, ns.Err))
	case errors.As(err, &sent):
		if sent.SentTo == "" || localgid.IsLocal(sent.SentTo) {
			return tDeskSendingRefused.In(l)
		}
		return tDeskSentAlready.In(l)
	case errors.As(err, &copying):
		return tDeskCopySending.F(l, copying.Desk)
	case errors.Is(err, readmodel.ErrNoBefore):
		return tActsNotKept.In(l)
	case errors.Is(err, readmodel.ErrDeskExists):
		return tDeskRestoredAlready.In(l)
	case errors.Is(err, readmodel.ErrDeskSending):
		var del *deskDeleteError
		if errors.As(err, &del) {
			return tDeskDeleteSending.In(l)
		}
		return tDeskSendingNow.In(l)
	case errors.As(err, &unsupported) && unsupported.TUI != nil:
		return unsupported.TUIText(l)
	case errors.Is(err, app.ErrDeskUnsupported):
		return tDeskUnsupported.In(l)
	case errors.Is(err, readmodel.ErrNotFound) && strings.Contains(err.Error(), localgid.DeskPrefix):
		return tDeskGone.In(l)
	}
	return i18n.Message(l, err)
}

// --- 手元の動き ---

// deskActivityRows are the rows of 手元の動き: the activity, newest first, with the names
// of the local projects it was in.
func deskActivityRows(ctx context.Context, l i18n.Lang, st *app.UseCases) ([]row, error) {
	acts, err := st.Query().DeskActivity(ctx, 0, 0)
	if err != nil {
		return nil, err
	}
	ps, err := st.Query().DeskProjects(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range ps {
		names[p.GID] = p.Name
	}
	if len(acts) == 0 {
		return []row{{header: tDeskActsNone.In(l), note: true}}, nil
	}
	placed, _ := st.Query().PlacedAnchors(ctx) // (none on an error: no "Asana: …")
	rows := make([]row, 0, len(acts))
	for i := range acts {
		a := &acts[i]
		project := names[a.ProjectGID]
		if a.ProjectGID == "" {
			// On an Asana task (anchor.go): a thread's row names the task itself.
			switch name, ok := placed[a.TargetGID]; {
			case desk.IsAnchor(a.TargetGID):
				project = deskAsanaHeading
			case ok:
				project = deskAsanaHeading + ": " + name
			}
		}
		rows = append(rows, row{act: a, actProject: project})
	}
	return rows, nil
}

// deskActivityTime is when an activity row was: 15:02 today, 昨日 15:02, 11/2 15:02.
func deskActivityTime(l i18n.Lang, s string, now time.Time) string {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "?"
	}
	at = at.In(now.Location())
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return at.Format("15:04")
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tYesterdayAt.F(l, at.Format("15:04"))
	}
	if at.Year() != now.Year() {
		return at.Format("06/1/2 15:04")
	}
	return at.Format("1/2 15:04")
}

// deskActivityCols are the widths of the columns of the activity rows among rows: when,
// who and what.
func (m *Model) deskActivityCols(rows []row) (timeW, whoW, verbW int) {
	now := m.deps.Now()
	for _, r := range rows {
		if r.act == nil {
			continue
		}
		verb, _ := deskActivityVerb(m.lang, *r.act)
		timeW = max(timeW, ansi.StringWidth(deskActivityTime(m.lang, r.act.At, now)))
		whoW = max(whoW, ansi.StringWidth(format.DeskActor(m.lang, r.act.By)))
		verbW = max(verbW, ansi.StringWidth(verb))
	}
	return
}

// deskActivityLine draws an activity row in w columns: when, who (AI with its client),
// what, which (and a note), and the project (when wide enough). The list puts it in an
// item of one line (openspec tui-charm design-3.md 2 章), which shows it chosen.
func (m *Model) deskActivityLine(r row, w, timeW, whoW, verbW int) string {
	a := r.act
	verb, note := deskActivityVerb(m.lang, *a)
	when := padRight(deskActivityTime(m.lang, a.At, m.deps.Now()), timeW)
	who := padRight(format.DeskActor(m.lang, a.By), whoW)
	verb = padRight(verb, verbW)
	name := a.Name
	if note != "" {
		name += " " + note
	}
	if deskRestorable(a.Action) {
		name += " " + tDeskRestoreHnt.In(m.lang)
	}
	project := ""
	if w >= deskActivityProjectMinWidth && a.TargetGID != a.ProjectGID { // (not a project's own row)
		project = r.actProject
	}
	head := when + " " + who + " " + verb + " "
	nameW := max(4, w-ansi.StringWidth(head)-ansi.StringWidth(project)-1)
	name = ansi.Truncate(name, nameW, "…")
	whoStyle := m.st.dim
	if desk.IsAI(a.By) {
		whoStyle = m.st.localText
	}
	return m.st.dim.Render(when) + " " + whoStyle.Render(who) + " " + verb + " " + padRight(name, nameW) + " " + m.st.dim.Render(project)
}

// deskActivityVerb is what an activity row says was done (format.DeskActivityVerb): the
// comments of a thread on an Asana task are 発言 (design 8 章).
func deskActivityVerb(l i18n.Lang, a readmodel.DeskActivity) (verb, note string) {
	if desk.IsAnchor(a.TargetGID) {
		switch desk.Action(a.Action) {
		case desk.ActionAddComment:
			return tDeskSaid.In(l), ""
		case desk.ActionEditComment:
			return tDeskSaidEdit.In(l), ""
		case desk.ActionDeleteComment:
			return tDeskSaidDelete.In(l), ""
		}
	}
	return format.DeskActivityVerb(l, a.Action)
}

// deskRestorable reports whether an activity row's action is a delete that enter puts
// back (a task, a project or a comment).
func deskRestorable(action string) bool {
	switch desk.Action(action) {
	case desk.ActionDeleteTask, desk.ActionDeleteProject, desk.ActionDeleteComment, desk.ActionDeleteAnchored:
		return true
	}
	return false
}

// selectedDeskActivity is the activity row under the list cursor (nil for none).
func (m *Model) selectedDeskActivity() *readmodel.DeskActivity {
	if m.boardActive() || m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return nil
	}
	return m.list.rows[m.list.cursor].act
}

// openDeskActivity follows the activity row selected (enter): to its task (in its local
// project, or in the detail for a subtask or one sent to Asana), or to its project. A
// deleted one is put back by restoreDeskDeleted.
func (m *Model) openDeskActivity() tea.Cmd {
	a := m.selectedDeskActivity()
	if a == nil {
		return nil
	}
	act := *a
	if m.activityListed() {
		return m.openActivity(act)
	}
	if deskRestorable(act.Action) {
		return m.restoreDeskDeleted(act)
	}
	st := m.deps.App
	return func() tea.Msg {
		kind, err := st.Query().DeskKind(m.ctx, act.TargetGID)
		msg := deskTargetMsg{act: act, kind: kind}
		switch {
		case errors.Is(err, readmodel.ErrNotFound):
			msg.kind = ""
		case err != nil:
			msg.err = err
		case kind == app.DeskKindTask:
			msg.read, msg.err = st.Query().ReadTask(m.ctx, act.TargetGID)
		}
		return msg
	}
}

func (m *Model) goToDeskTarget(msg deskTargetMsg) tea.Cmd {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return nil
	}
	switch msg.kind {
	case app.DeskKindProject:
		return m.selectProjectScope(msg.act.TargetGID, "")
	case app.DeskKindTask:
		if r := msg.read; r.MovedTo != "" { // sent to Asana: the Asana task it became
			return m.openTaskDetail(r.MovedTo)
		}
		// (where the TUI starts at a task opens it the same way: start.go)
		if cmd, ok := m.openTaskAt(msg.read); ok {
			return cmd
		}
	}
	if msg.act.ProjectGID != "" {
		if cmd, ok := m.selectProjectScopeOK(msg.act.ProjectGID, ""); ok {
			return cmd
		}
	}
	m.status = tDeskGoneNamed.F(m.lang, msg.act.Name)
	return nil
}

// openTaskAt opens the task read where taskPlace says: selected in its project, else full
// screen (false: nothing known to open).
func (m *Model) openTaskAt(r app.TaskRead) (tea.Cmd, bool) {
	target, project, detailOnly := taskPlace(r)
	switch {
	case target == "":
		return nil, false
	case detailOnly || project == "":
		return m.openTaskDetail(target), true
	}
	if cmd, ok := m.selectProjectScopeOK(project, target); ok {
		return cmd, true
	}
	return m.openTaskDetail(target), true
}

// selectProjectScope opens project (a scope of the sidebar) in the list, selecting task
// there once it is loaded ("" for the first).
func (m *Model) selectProjectScope(project, task string) tea.Cmd {
	cmd, _ := m.selectProjectScopeOK(project, task)
	return cmd
}

func (m *Model) selectProjectScopeOK(project, task string) (tea.Cmd, bool) {
	for i, s := range m.scopes {
		if s.kind != scopeProject || s.project != project {
			continue
		}
		m.list.selectAfter = task
		m.focus = paneList
		if i == m.scopeCursor {
			return m.loadTasks(), true
		}
		m.scopeCursor = i
		m.list.saved = nil
		m.list.cursor, m.list.offset = 0, 0
		m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
		return m.loadTasks(), true
	}
	return nil, false
}

// --- the list's local-only tasks ---

// sendingDestinations names where the local-only tasks being sent of rows go (by their
// desk gid): the Asana project (or parent task, or マイタスク) of the task they are queued
// as.
func sendingDestinations(ctx context.Context, l i18n.Lang, st *app.UseCases, rows []row) map[string]string {
	var out map[string]string
	for _, r := range rows {
		if r.task == nil || r.task.SendingTo == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		if localgid.IsGitHubNew(r.task.SendingTo) { // being sent to GitHub (Issue #106)
			dest := markGitHub + " GitHub"
			if d, err := st.Query().GetTask(ctx, r.task.SendingTo); err == nil && d != nil && d.GitHub != nil && d.GitHub.Project.Owner != "" {
				dest = fmt.Sprintf("%s %s/%d", markGitHub, d.GitHub.Project.Owner, d.GitHub.Project.Number)
			}
			out[r.task.GID] = dest
			continue
		}
		dest := "Asana"
		if d, err := st.Query().GetTask(ctx, r.task.SendingTo); err == nil && d != nil {
			switch {
			case d.Parent != nil && d.Parent.Name != "":
				dest = d.Parent.Name
			case len(d.Memberships) > 0 && d.Memberships[0].ProjectName != "":
				dest = d.Memberships[0].ProjectName
			case d.Assignee != nil:
				dest = tDeskMyTasks.In(l)
			}
		}
		out[r.task.GID] = dest
	}
	return out
}

// deskTaskRight is what a local-only task's row shows on its right, before the due date:
// what agents wait on it the user is to do (⧗AI N, in the local color), its assignee, and
// that it is being looked for in Asana or who last changed it (deskWho), styled, and its
// width ("" and 0 for nothing): the list's one-line form (a task awaiting the user's reply
// has the chip 返事待ち, taskChips). A narrow list leaves out who first (deskWhoMinWidth),
// then the assignee (deskAssigneeMinWidth; design-tui.md 7.1).
func (m *Model) deskTaskRight(t *readmodel.TaskSummary, w int, cols *listCols) (text string, width int) {
	if !t.Place.IsDesk() || t.SendingTo != "" {
		return "", 0
	}
	inCol := colsShowAssignee(cols) // (the column shows them both: cardWho)
	var parts []string
	add := func(s string, st lipgloss.Style) {
		if s == "" {
			return
		}
		if width > 0 {
			width++
		}
		width += ansi.StringWidth(s)
		parts = append(parts, st.Render(s))
	}
	if !inCol {
		if w >= deskAssigneeMinWidth {
			add(deskAssigneeMark(m.lang, t), m.st.dim)
		}
		add(deskAgentsWaitMark(m.lang, t), m.st.localText)
	}
	if w < deskWhoMinWidth {
		return strings.Join(parts, " "), width
	}
	who, recent := "", false
	switch {
	case t.MaybeInAsana:
		who = tDeskMaybeRow.In(m.lang)
	case t.MaybeOnGitHub:
		who = tDeskMaybeGitHubRow.In(m.lang)
	default:
		who, recent = deskWho(m.lang, t, m.deps.Now())
	}
	if who != "" && width > 0 {
		width++ // (two spaces before who)
		parts = append(parts, "")
	}
	if recent {
		add(who, m.st.localText)
	} else {
		add(who, m.st.dim)
	}
	return strings.Join(parts, " "), width
}

// deskDetailHead is the top of the detail of a local-only task: that it stays on this
// computer, who made and last changed it, and that it is being sent or looked for in
// Asana (wrapped to w).
func (m *Model) deskDetailHead(d *readmodel.TaskDetail, w int) string {
	var b strings.Builder
	l := m.lang
	b.WriteString(m.st.localHead.Width(w).Render(markLocal+" "+tDeskOnlyHere.In(l)+" — "+tDeskNotSent.In(l)) + "\n")
	now := m.deps.Now()
	created, changed := tDeskCreatedBy.In(l), tDeskChangedBy.In(l)
	labelW := max(ansi.StringWidth(created), ansi.StringWidth(changed))
	line := func(label, by, at string) {
		if by == "" {
			return
		}
		text := format.DeskActor(l, by)
		if at != "" {
			text += " · " + commentTime(l, at, now)
		}
		b.WriteString(m.st.label.Render(padRight(label, labelW)) + " " + text + "\n")
	}
	line(created, d.CreatedBy, d.CreatedAt)
	line(changed, d.ChangedBy, d.ChangedAt)
	for _, s := range m.deskSendNotes(d) {
		b.WriteString(m.st.dim.Width(w).Render(s) + "\n")
	}
	return b.String()
}

// deskSendNotes say that a local-only task is being sent, or may be there already.
func (m *Model) deskSendNotes(d *readmodel.TaskDetail) []string {
	l := m.lang
	var out []string
	if !d.Place.IsDesk() {
		return nil
	}
	switch {
	case localgid.IsGitHubNew(d.SendingTo):
		out = append(out, markSending+" "+tDeskSendingGitHubDetail.In(l))
	case d.SendingTo != "":
		out = append(out, markSending+" "+tDeskSendingDetail.In(l))
	}
	if d.MaybeInAsana {
		out = append(out, tDeskMaybeDetail.F(l, desk.MemoName(l, d.Name)))
	}
	if d.MaybeOnGitHub {
		out = append(out, tDeskMaybeGitHubDetail.In(l))
	}
	return out
}
