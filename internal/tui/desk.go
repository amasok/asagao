package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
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

// The words the screens use for the desk.
const (
	deskSectionTitle  = markLocal + " 手元"
	deskActivityName  = "手元の動き"
	deskAsanaHeading  = "Asana"
	deskNotSent       = "Asana には送りません"
	deskDetailHead    = markLocal + " 手元だけ — " + deskNotSent
	deskSendingDetail = markSending + " Asana に上げています。次の同期で Asana に作ります（それまでは変えられません）"
	deskMaybeDetail   = "前に上げたときの結果が分からないので、次の同期で Asana にできているかを確かめています。確かめるまでは上げられません。見つかったら、この画面で書き足した内容は%sに移ります"
	deskMaybeRow      = "Asana にあるか確かめ中"
	deskMaybeCard     = "確かめ中" // (a board's card is narrow)
)

// deskState is what the TUI knows of the desk besides its projects (the scopes).
type deskState struct {
	on       bool  // the desk can be read here: its section is shown
	rev      int64 // its revision when last read (DeskRev)
	revKnown bool
	acts     []readmodel.DeskActivity // its activity, newest first (as kept)
	// anchors: what hangs on each Asana task, newest change first (anchor.go)
	anchors []readmodel.DeskAnchorSummary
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
	deskRevMsg  struct {
		rev int64
		err error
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
	return tea.Tick(m.deps.DeskPoll, func(time.Time) tea.Msg { return deskTickMsg{} })
}

func (m *Model) readDeskRev() tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		rev, err := st.Query().DeskRev(m.ctx)
		return deskRevMsg{rev: rev, err: err}
	}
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
		return tea.Batch(m.readDeskRev(), m.deskTick()), true
	case deskRevMsg:
		if msg.err != nil || (m.desk.revKnown && msg.rev == m.desk.rev) {
			return nil, true // (an error: tried again at the next tick)
		}
		m.desk.rev, m.desk.revKnown = msg.rev, true
		return m.reloadDesk(), true
	case deskTargetMsg:
		return m.goToDeskTarget(msg), true
	}
	return nil, false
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
	if m.showing(overlayAnchor) {
		cmds = append(cmds, m.loadAnchor(m.anchorView.gid))
	}
	return tea.Batch(cmds...)
}

// deskListShown reports whether the list may show something of the desk.
func (m *Model) deskListShown() bool {
	sc := m.currentScope()
	if sc.local || sc.kind.deskList() || m.search.query != "" {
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
			sends = append(sends, fmt.Sprintf("%s が「%s」に Asana のコメントを送りました",
				format.DeskActor(l, a.By), truncateRunes(desk.OneLine(a.Name), 30)))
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
			who = "同期"
		}
		if targets[who] == nil {
			targets[who] = map[string]bool{}
		}
		targets[who][a.TargetGID] = true
		if deskProjectActions[desk.Action(a.Action)] {
			onlyTasks[who == "同期"] = false
		}
	}
	noun := func(sync bool) string {
		if onlyTasks[sync] {
			return "手元のタスク"
		}
		return "手元"
	}
	var parts, sentences []string
	for _, who := range []string{"AI", "CLI"} {
		if n := len(targets[who]); n > 0 {
			if len(parts) == 0 {
				parts = append(parts, fmt.Sprintf("%s が%sを %d 件", who, noun(false), n))
			} else {
				parts = append(parts, fmt.Sprintf("%s が %d 件", who, n))
			}
		}
	}
	if len(parts) > 0 {
		sentences = append(sentences, strings.Join(parts, "、")+"変えました")
	}
	if n := len(targets["同期"]); n > 0 {
		sentences = append(sentences, fmt.Sprintf("同期で%sが %d 件変わりました", noun(true), n))
	}
	if len(sends) > 1 {
		sends = []string{fmt.Sprintf("%s ほか %d 件", sends[len(sends)-1], len(sends)-1)}
	}
	return strings.Join(append(sends, sentences...), "。")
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

// markDeskSeen marks the activity seen while 手元の動き is open (kept with the layout).
func (m *Model) markDeskSeen() tea.Cmd {
	if m.currentScope().kind != scopeDeskActivity {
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
		return markLocal + " " + sc.name + " — " + deskNotSent
	}
	return ""
}

// deskMovedOn shows, in the detail opened on a local task (its stack), the Asana task it
// was sent to (msg.movedTo) and says so; ok is false when the detail follows the list (the
// list is read again without the task) and the Asana task is shown as it was read, if
// it was.
func (m *Model) deskMovedOn(msg detailLoadedMsg) (tea.Cmd, bool) {
	name := ""
	if d := m.detail.task; d != nil && d.GID == msg.gid {
		name = "「" + d.Name + "」は"
	}
	m.status = name + "Asana に上げ終えました（Asana のタスクを表示しています）"
	m.detail.sentTo, m.detail.sentNote = msg.movedTo, name+"Asana に上げ終えました"
	if localgid.IsGitHub(msg.movedTo) { // sent to GitHub (Issue #106)
		m.status = name + "GitHub に送り終えました（GitHub の Item を表示しています）"
		m.detail.sentNote = name + "GitHub に送り終えました"
	}
	if n := len(m.detail.stack); n > 0 {
		m.detail.stack[n-1] = msg.movedTo
		m.detail.cursor = 0
		return tea.Batch(m.loadDetail(msg.movedTo), m.debounceDetail(msg.movedTo)), true
	}
	return nil, msg.d == nil
}

// --- the desk's errors ---

// deskGone is said of a local task another process deleted.
const deskGone = "もう手元にありません。ほかの画面か AI が消しました"

// Something being sent to Asana (readmodel.ErrDeskSending), as a delete says it and as
// anything else does.
const (
	deskDeleteSending = "Asana に上げている途中のものを含むので、消せません。送り終わってから消してください"
	deskSendingNow    = "Asana に上げている途中です。同期で送り終わってから試してください"
)

// deskDeleteError is the error of a delete (errText says ErrDeskSending as
// deskDeleteSending only then).
type deskDeleteError struct{ err error }

func (e *deskDeleteError) Error() string { return e.err.Error() }
func (e *deskDeleteError) Unwrap() error { return e.err }

// deskDeleteErr marks err (nil stays nil) as the error of a delete.
func deskDeleteErr(err error) error {
	if err == nil {
		return nil
	}
	return &deskDeleteError{err: err}
}

// errText is err as the status line says it: the errors of the desk (a local task deleted
// by another process, sent to Asana, put back twice, ...) in Japanese, the others as they
// are.
func errText(err error) string {
	var ns *app.DeskNotSavedError
	var sent *readmodel.DeskSentError
	var copying *readmodel.DeskCopySendingError
	var unsupported *app.DeskUnsupportedError
	switch {
	case errors.As(err, &ns):
		s := "保存できませんでした (" + errText(ns.Err) + ")"
		if ns.Path != "" {
			s += "。内容は " + ns.Path + " に残しました"
		}
		return s
	case errors.As(err, &sent):
		if sent.SentTo == "" || localgid.IsLocal(sent.SentTo) {
			return deskSendingRefused
		}
		return "Asana に上げ終えています（これからは Asana のタスクとして変えてください）"
	case errors.As(err, &copying):
		return "手元から Asana に上げている途中のタスクです。元の手元のタスク (" + copying.Desk + ") がそのまま残っています（写すなら同期で送り終わってから）"
	case errors.Is(err, readmodel.ErrDeskExists):
		return "もう戻してあります（手元にあります）"
	case errors.Is(err, readmodel.ErrDeskSending):
		var del *deskDeleteError
		if errors.As(err, &del) {
			return deskDeleteSending
		}
		return deskSendingNow
	case errors.As(err, &unsupported) && unsupported.TUI != nil:
		return unsupported.TUIText(i18n.Default()) // TODO(#184 段 10): m.lang, once errText takes it
	case errors.Is(err, app.ErrDeskUnsupported):
		return "手元のデータには使えません"
	case errors.Is(err, readmodel.ErrNotFound) && strings.Contains(err.Error(), localgid.DeskPrefix):
		return deskGone
	}
	return err.Error()
}

// --- 手元の動き ---

// deskActivityRows are the rows of 手元の動き: the activity, newest first, with the names
// of the local projects it was in.
func deskActivityRows(ctx context.Context, st *app.UseCases) ([]row, error) {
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
		return []row{{header: "まだ何もありません（AI や CLI が手元のタスクを変えると、ここに出ます）", note: true}}, nil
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
func deskActivityTime(s string, now time.Time) string {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "?"
	}
	at = at.In(now.Location())
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return at.Format("15:04")
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "昨日 " + at.Format("15:04")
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
		timeW = max(timeW, ansi.StringWidth(deskActivityTime(r.act.At, now)))
		whoW = max(whoW, ansi.StringWidth(format.DeskActor(m.lang, r.act.By)))
		verbW = max(verbW, ansi.StringWidth(verb))
	}
	return
}

// deskActivityLine draws an activity row in w columns: when, who (AI with its client),
// what, which (and a note), and the project (when wide enough).
func (m *Model) deskActivityLine(r row, w, timeW, whoW, verbW int, selected bool) string {
	a := r.act
	verb, note := deskActivityVerb(m.lang, *a)
	when := padRight(deskActivityTime(a.At, m.deps.Now()), timeW)
	who := padRight(format.DeskActor(m.lang, a.By), whoW)
	verb = padRight(verb, verbW)
	name := a.Name
	if note != "" {
		name += " " + note
	}
	if deskRestorable(a.Action) {
		name += " " + deskRestoreHint
	}
	project := ""
	if w >= deskActivityProjectMinWidth && a.TargetGID != a.ProjectGID { // (not a project's own row)
		project = r.actProject
	}
	head := when + " " + who + " " + verb + " "
	nameW := max(4, w-ansi.StringWidth(head)-ansi.StringWidth(project)-1)
	name = ansi.Truncate(name, nameW, "…")
	if selected {
		return m.highlight(head+padRight(name, nameW)+" "+project, w, true, m.focus == paneList)
	}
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
			return "発言", ""
		case desk.ActionEditComment:
			return "発言を直す", ""
		case desk.ActionDeleteComment:
			return "発言を消す", ""
		}
	}
	return format.DeskActivityVerb(l, a.Action)
}

// deskRestoreHint is put after the name of a delete row of 手元の動き.
const deskRestoreHint = "(enter で戻す)"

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
		m.status = errText(msg.err)
		return nil
	}
	switch msg.kind {
	case app.DeskKindProject:
		return m.selectProjectScope(msg.act.TargetGID, "")
	case app.DeskKindTask:
		r := msg.read
		switch {
		case r.MovedTo != "": // sent to Asana: the Asana task it became
			return m.openTaskDetail(r.MovedTo)
		case r.Task == nil:
		case r.Task.ParentGID == "" && len(r.Task.Memberships) > 0:
			if cmd, ok := m.selectProjectScopeOK(r.Task.Memberships[0].ProjectGID, r.Task.GID); ok {
				return cmd
			}
			return m.openTaskDetail(r.Task.GID)
		default: // a subtask
			return m.openTaskDetail(r.Task.GID)
		}
	}
	if msg.act.ProjectGID != "" {
		if cmd, ok := m.selectProjectScopeOK(msg.act.ProjectGID, ""); ok {
			return cmd
		}
	}
	m.status = "「" + msg.act.Name + "」はもう手元にありません"
	return nil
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
func sendingDestinations(ctx context.Context, st *app.UseCases, rows []row) map[string]string {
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
				dest = "マイタスク"
			}
		}
		out[r.task.GID] = dest
	}
	return out
}

// deskTaskRight is what a local-only task's row shows on its right, before the due date:
// that it is being looked for in Asana, or who last changed it (deskWho), styled, and its
// width ("" and 0 for nothing, and in a list narrower than deskWhoMinWidth).
func (m *Model) deskTaskRight(t *readmodel.TaskSummary, w int, selected bool) (string, int) {
	if !t.Place.IsDesk() || w < deskWhoMinWidth || t.SendingTo != "" {
		return "", 0
	}
	text, recent := "", false
	if t.MaybeInAsana {
		text = deskMaybeRow
	} else if t.MaybeOnGitHub {
		text = deskMaybeGitHubRow
	} else {
		text, recent = deskWho(m.lang, t, m.deps.Now())
	}
	if text == "" {
		return "", 0
	}
	width := ansi.StringWidth(text)
	switch {
	case selected:
	case recent:
		text = m.st.localText.Render(text)
	default:
		text = m.st.dim.Render(text)
	}
	return text, width
}

// deskDetailHead is the top of the detail of a local-only task: that it stays on this
// computer, who made and last changed it, and that it is being sent or looked for in
// Asana (wrapped to w).
func (m *Model) deskDetailHead(d *readmodel.TaskDetail, w int) string {
	var b strings.Builder
	b.WriteString(m.st.localHead.Width(w).Render(deskDetailHead) + "\n")
	now := m.deps.Now()
	line := func(label, by, at string) {
		if by == "" {
			return
		}
		text := format.DeskActor(m.lang, by)
		if at != "" {
			text += " · " + commentTime(m.lang, at, now)
		}
		b.WriteString(m.st.label.Render(padRight(label, 14)) + " " + text + "\n")
	}
	line("作った人", d.CreatedBy, d.CreatedAt)
	line("最後に変えた人", d.ChangedBy, d.ChangedAt)
	wrap := func(s string) {
		b.WriteString(m.st.dim.Width(w).Render(s) + "\n")
	}
	switch {
	case localgid.IsGitHubNew(d.SendingTo):
		wrap(deskSendingGitHubDetail)
	case d.SendingTo != "":
		wrap(deskSendingDetail)
	}
	if d.MaybeInAsana {
		wrap(fmt.Sprintf(deskMaybeDetail, desk.MemoName(i18n.Default(), d.Name)))
	}
	if d.MaybeOnGitHub {
		wrap(deskMaybeGitHubDetail)
	}
	return b.String()
}
