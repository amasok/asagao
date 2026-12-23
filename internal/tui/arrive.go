package tui

import (
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// A place to open that another process hands the running TUI (asagao open, MCP's
// open_in_tui; Issue #297, openspec/changes/archive/2026-12-19-tui-open design.md 2 章). The socket is the
// CLI's (internal/tuictl): it sends what it received here as Arrived, and answers the asker
// with what Update decided. The TUI moves to it, or only holds it (the mark ↪ on the
// bottom line; ctrl+o moves) when moving would take something from the user: what is
// being written, a key being typed, an approval being looked at. What an agent asks is
// always only held.

// OpenRequest is a place another process asks the TUI to open: who asks (From: "cli", or
// "mcp:<name>" for an agent through MCP), where (a task, a project and a view, or an
// approval) and when its socket received it (At).
type OpenRequest struct {
	From string
	StartAt
	Approval string
	// Approvals opens the list of the approvals, filtered by ApprovalsLane when it is set
	// (Issue #303 design.md 6.1); else by the TUI's own lane, or as it is.
	Approvals     bool
	ApprovalsLane string
	At            time.Time
}

// The answers Update gives an open request (the socket's states and error, which
// internal/tuictl names the same: the CLI checks they agree).
const (
	OpenOpened    = "opened"
	OpenHeld      = "held"
	OpenBadTarget = "bad target"
)

// The times of design.md 2 章 (vars: the tests shorten none of them, they move Now).
var (
	// arriveLate: an open that reaches Update later than this after its socket received it
	// came while the loop was stopped (an editor, the images): only held.
	arriveLate = 1500 * time.Millisecond
	// arriveTyping: an open within this of the user's last key or click is only held.
	arriveTyping = 2 * time.Second
	// arriveSettle: the keys and clicks right after moving are dropped; so are the keys
	// right after the question whether to move was asked.
	arriveSettle = 400 * time.Millisecond
	// arriveAgain: an open within this of the last move is only held (no flicker).
	arriveAgain = time.Second
	// arriveKeep: a place held longer is dropped (no jump to an old place).
	arriveKeep = 10 * time.Minute
	// approvalSettle: the keys that decide on the approvals are not taken this long after
	// another process opened them.
	approvalSettle = time.Second
)

// The widths of what another process gave, as the bottom line shows it (design.md 3.2).
const (
	arriveWidth     = 24 // a gid, desk:…, a project's name
	arriveFromWidth = 16 // the name of the agent who asked
	maxFromName     = 128
)

var (
	tArriveLead         = i18n.New("外から開きました: ", "Opened from outside: ")
	tArriveLeadBy       = i18n.New("%s から: ", "From %s: ")
	tArriveApproval     = i18n.New("外から承認待ち %s を開きました。中身を確かめ、enter か j/k で選んでから a で承認します", "Opened approval %s from outside: read it, choose it with enter or j/k, then a approves")
	tArriveApprovalBy   = i18n.New("%s から: 承認待ち %s を開きました。中身を確かめ、enter か j/k で選んでから a で承認します", "From %s: opened approval %s: read it, choose it with enter or j/k, then a approves")
	tArriveApprovalLook = i18n.New("中身を見てから (enter か j/k) a で承認します", "Look at it first (enter or j/k), then a approves")
	tArriveNoApproval   = i18n.New("承認 %s は承認待ちにありません", "Approval %s is not awaiting approval")
	tArriveAsk          = i18n.New("開く先が届いています: %s へ移りますか (y/N)", "A place to open arrived: move to %s? (y/N)")
	tArriveMark         = i18n.New("↪ 開く先が届きました (%s)", "↪ a place to open arrived (%s)")
	tArriveMarkShort    = i18n.New("↪ (%s)", "↪ (%s)")
	tArriveNone         = i18n.New("届いている開く先はありません", "No place to open has arrived")
	tArriveTask         = i18n.New("タスク %s", "task %s")
	tArriveProject      = i18n.New("プロジェクト %s", "project %s")
	tArriveApprovalName = i18n.New("承認 %s", "approval %s")
	tArriveApprovals    = i18n.New("外から承認待ちを開きました", "Opened the approvals from outside")
	tArriveApprovalsBy  = i18n.New("%s から: 承認待ちを開きました", "From %s: opened the approvals")
	tArriveApprovalsAll = i18n.New("承認待ち", "the approvals")
	tArriveApprovalsOf  = i18n.New("承認待ち (%s)", "the approvals (%s)")
	tArriveRemade       = i18n.New("外から開く口 (%s) が置き換えられていたので作り直しました", "The socket to open from outside (%s) had been replaced: it was made again")
	tArriveGaveUp       = i18n.New("外から開く口 (%s) を作れないので、名前を手放しました。開き直してください", "The socket to open from outside (%s) cannot be made: the name was let go. Start asagao again")
)

// openArrivedMsg is an open request, with where to answer (room for one: never blocks).
type openArrivedMsg struct {
	req   OpenRequest
	reply chan<- string
}

// Arrived is the message the CLI sends the TUI's program with an open request its socket
// received; Update answers on reply (OpenOpened, OpenHeld or OpenBadTarget).
func Arrived(req OpenRequest, reply chan<- string) tea.Msg {
	return openArrivedMsg{req: req, reply: reply}
}

// RemoteEvent is what the TUI's named socket tells it.
type RemoteEvent int

const (
	// RemoteRemade: the socket had been removed or replaced, and was made again.
	RemoteRemade RemoteEvent = iota + 1
	// RemoteGaveUp: it could not be made again: the name was let go.
	RemoteGaveUp
)

type remoteEventMsg struct {
	ev   RemoteEvent
	name string
}

// RemoteEventMsg is the message the CLI sends the TUI's program when its named socket was
// made again or given up.
func RemoteEventMsg(ev RemoteEvent, name string) tea.Msg { return remoteEventMsg{ev: ev, name: name} }

// arrival is a place another process asked to open.
type arrival struct {
	want      StartAt
	approval  string
	approvals bool   // the list of the approvals
	apvLane   string // filtered by this lane ("" for the TUI's default)
	agent     string // the agent who asked ("" for the CLI; "mcp" when it gave no name)
	isAgent   bool
	at        time.Time // when it was held
	ask       bool      // held while something was being written: asked about once it closes
}

// arriveState is Model.arrive.
type arriveState struct {
	held        *arrival  // the place held (one: a later one takes its place)
	askFor      *arrival  // the place the bottom line asks whether to move to (y/N)
	askAt       time.Time // when it was asked
	settleUntil time.Time // the keys and clicks before it are dropped (just moved)
	movedAt     time.Time
	lastInput   time.Time
	scopesRead  bool   // the sidebar was read once
	readSeq     int    // the reads of the starts' tasks (start.go startReadTask), across them
	notice      string // the named socket given up: said while the status line is empty
}

// editorDoneMsg wraps what an editor reports when it closes (runEditor).
type editorDoneMsg struct{ msg tea.Msg }

// runEditor opens path in the user's editor (Deps.RunEditor), marking the editor open
// until it reports back with done: what arrives meanwhile is asked about once it closes.
func (m *Model) runEditor(path string, done func(error) tea.Msg) tea.Cmd {
	cmd := m.deps.RunEditor(path, func(err error) tea.Msg {
		_ = os.Chmod(path, 0o600) // (an editor may write a new file in its place; it may be left)
		return editorDoneMsg{msg: done(err)}
	})
	if cmd != nil {
		m.editorOpen = true
	}
	return cmd
}

// fromAgent reads who asked: "cli" (a person, or whatever runs asagao open), or an agent
// through MCP ("mcp", "mcp:<name>"). ok is false for anything else. It is what the asker
// says of itself (anyone of the user may say anything): it decides only what is shown
// and that an agent's place is held, never anything else.
func fromAgent(from string) (agent string, isAgent, ok bool) {
	switch from {
	case desk.ByCLI:
		return "", false, true
	case desk.ByMCP:
		return desk.ByMCP, true, true
	}
	name, found := strings.CutPrefix(from, desk.ByMCP+":")
	if !found || name == "" || len(name) > maxFromName || desk.OneLine(name) != name || !termsafe.Safe(name) {
		return "", false, false
	}
	return name, true, true
}

// checkOpen reports whether r's place is one to open (design-socket.md 2.4): an approval's
// ID alone (not one of its entries), the list of the approvals alone with a lane well
// formed or none (Issue #303), or where to start as CheckStart takes it.
func checkOpen(r OpenRequest) bool {
	if r.Approvals {
		return r.StartAt.empty() && r.Approval == "" && (r.ApprovalsLane == "" || approval.ValidLane(r.ApprovalsLane))
	}
	if r.ApprovalsLane != "" {
		return false
	}
	if r.Approval != "" {
		return r.StartAt.empty() && approval.ValidID(r.Approval) && !strings.Contains(r.Approval, "#")
	}
	return !r.StartAt.empty() && CheckStart(r.StartAt) == nil
}

func answer(reply chan<- string, s string) {
	if reply == nil {
		return
	}
	select {
	case reply <- s:
	default:
	}
}

// arriveBefore handles, before anything else, an open request, the named socket's news,
// the keys and clicks right after moving (dropped), the answer to whether to move (y/N)
// and the key that moves to the place held (ctrl+o, open_arrived). done: msg was taken.
func (m *Model) arriveBefore(msg tea.Msg) (tea.Cmd, bool) {
	now := m.deps.Now()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		m.noteInput(now, true)
	case tea.FocusMsg:
		m.noteInput(now, false) // (bringing the tab to the front is not typing: a launcher does it just before open)
	}
	switch msg := msg.(type) {
	case openArrivedMsg:
		return m.onArrived(msg), true
	case remoteEventMsg:
		name := ansi.Truncate(termsafe.String(desk.OneLine(msg.name)), arriveFromWidth, "…")
		switch msg.ev {
		case RemoteRemade:
			m.status = tArriveRemade.F(m.lang, name)
		case RemoteGaveUp:
			m.arrive.notice = tArriveGaveUp.F(m.lang, name)
			m.status = m.arrive.notice
		}
		return nil, true
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
		if now.Before(m.arrive.settleUntil) {
			return nil, true
		}
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || k.String() == "ctrl+c" {
		return nil, false
	}
	if a := m.arrive.askFor; a != nil {
		if now.Sub(m.arrive.askAt) < arriveSettle {
			return nil, true // (a key typed on after the comment was sent is not the answer)
		}
		m.arrive.askFor = nil
		m.status = ""
		if k.String() != "y" {
			return nil, true // (the mark stays: ctrl+o moves later)
		}
		if m.arrive.held == a {
			m.arrive.held = nil
		}
		return m.moveTo(a, true), true
	}
	if slices.Contains(m.actionShortcuts("open_arrived"), k.String()) && !m.composing() {
		return m.openHeld(), true
	}
	return nil, false
}

// arriveAfter forgets a place held too long, and asks whether to move to one held while
// something was being written once it closed.
func (m *Model) arriveAfter() {
	a := m.arrive.held
	if a == nil {
		return
	}
	now := m.deps.Now()
	if now.Sub(a.at) > arriveKeep && m.arrive.askFor != a {
		m.arrive.held = nil
		return
	}
	if a.ask && m.arrive.askFor == nil && !m.composing() {
		a.ask = false
		m.arrive.askFor, m.arrive.askAt = a, now
	}
}

// noteInput keeps when the user last pressed a key, clicked or brought the TUI to the
// front, and writes it for the socket (Deps.LastInput, whole seconds: once a second).
// Only typed (a key, a click) counts for the 2 seconds an open is held for (design.md 2.1).
func (m *Model) noteInput(now time.Time, typed bool) {
	if typed {
		m.arrive.lastInput = now
	}
	if p := m.deps.LastInput; p != nil {
		if s := now.Unix(); p.Load() != s {
			p.Store(s)
		}
	}
}

// onArrived decides whether to move to what another process asks to open, or only hold it
// (design.md 2.1), and answers.
func (m *Model) onArrived(msg openArrivedMsg) tea.Cmd {
	r := msg.req
	agent, isAgent, ok := fromAgent(r.From)
	if !ok || !checkOpen(r) {
		answer(msg.reply, OpenBadTarget) // (nothing is shown: a bad sender does not fill the bottom line)
		return nil
	}
	a := &arrival{want: TrimStart(r.StartAt), approval: r.Approval, approvals: r.Approvals, apvLane: r.ApprovalsLane,
		agent: agent, isAgent: isAgent}
	now := m.deps.Now()
	composing := m.composing()
	hold := func(ask bool) tea.Cmd {
		a.at, a.ask = now, ask
		m.arrive.held = a
		answer(msg.reply, OpenHeld)
		return nil
	}
	switch {
	case !r.At.IsZero() && now.Sub(r.At) > arriveLate: // (the loop was stopped: an editor, the images)
		return hold(composing)
	case isAgent:
		return hold(false)
	case composing:
		return hold(true)
	case !m.arrive.lastInput.IsZero() && now.Sub(m.arrive.lastInput) < arriveTyping:
		return hold(false)
	case (a.approval != "" || a.approvals) && m.showing(overlayWaiting) && m.apv.section == sectionApprovals:
		return hold(false)
	case !m.arrive.movedAt.IsZero() && now.Sub(m.arrive.movedAt) < arriveAgain:
		return hold(false)
	}
	answer(msg.reply, OpenOpened)
	return m.moveTo(a, false)
}

// openHeld moves to the place held (ctrl+o). Not while something is being written: the
// key can reach here through the shortcuts too (tasks marked, with no input open).
func (m *Model) openHeld() tea.Cmd {
	if m.composing() {
		return nil
	}
	a := m.arrive.held
	if a == nil || m.deps.Now().Sub(a.at) > arriveKeep {
		m.arrive.held = nil
		m.status = tArriveNone.In(m.lang)
		return nil
	}
	m.arrive.held = nil
	if m.arrive.askFor == a {
		m.arrive.askFor = nil
	}
	return m.moveTo(a, true)
}

// moveTo moves to a (design.md 2.3): the screens over the panes are closed, and the task
// or the project is looked for as the start's (start.go), or the approvals are opened with
// the cursor on it. byKey: the user asked (ctrl+o, y): an agent's place names the agent.
func (m *Model) moveTo(a *arrival, byKey bool) tea.Cmd {
	now := m.deps.Now()
	m.arrive.movedAt, m.arrive.settleUntil = now, now.Add(arriveSettle)
	if m.showing(overlayWaiting) {
		m.forgetPreviews()
		m.apv.screen, m.apv.queue = nil, nil
	}
	m.overlay, m.askWin = overlayNone, nil
	by := ""
	if a.isAgent && byKey {
		by = ansi.Truncate(termsafe.String(a.agent), arriveFromWidth, "…")
	}
	if a.approval != "" {
		return m.openArrivedApproval(a.approval, by)
	}
	if a.approvals {
		return m.openArrivedApprovals(a.apvLane, by)
	}
	lead := tArriveLead.In(m.lang)
	if by != "" {
		lead = tArriveLeadBy.F(m.lang, by)
	}
	return tea.Batch(m.dropLocal(), m.newStartArrived(a.want, lead))
}

// openArrivedApproval opens the approvals as ! does, the cursor to go on id once they are
// read, nothing chosen (design.md 2.3).
func (m *Model) openArrivedApproval(id, by string) tea.Cmd {
	m.resetWaiting(sectionApprovals)
	m.apv.openPending = false
	m.apv.chosen, m.apv.armed = "", ""
	m.apv.want, m.apv.wantPending = id, true
	m.apv.settleUntil = m.deps.Now().Add(approvalSettle)
	if by != "" {
		m.status = tArriveApprovalBy.F(m.lang, by, shortApproval(id))
	} else {
		m.status = tArriveApproval.F(m.lang, shortApproval(id))
	}
	return tea.Batch(m.loadOutbox(), m.loadWaiting())
}

// openArrivedApprovals opens the approvals as ! does (Issue #303 design.md 6.1), filtered
// by lane, else by the TUI's own lane, else as they were; nothing chosen, the cursor on
// the first, and the keys that decide not taken for a moment (as for one approval).
func (m *Model) openArrivedApprovals(lane, by string) tea.Cmd {
	m.resetWaiting(sectionApprovals)
	m.apv.openPending = false
	m.apv.want, m.apv.wantPending = "", false
	switch {
	case approval.ValidLane(lane):
		m.setLaneFilter(laneFilter{on: true, lane: lane})
	case m.deps.Lane != "":
		m.setLaneFilter(laneFilter{on: true, lane: m.deps.Lane})
	}
	m.apv.cursor, m.apv.picked = 0, nil
	m.apv.chosen, m.apv.armed = "", ""
	m.apv.settleUntil = m.deps.Now().Add(approvalSettle)
	if by != "" {
		m.status = tArriveApprovalsBy.F(m.lang, by)
	} else {
		m.status = tArriveApprovals.In(m.lang)
	}
	return tea.Batch(m.loadOutbox(), m.loadWaiting())
}

// shortApproval is an approval's ID as the bottom line names it: apv_k3m9….
func shortApproval(id string) string {
	return ansi.Truncate(termsafe.String(id), len(approval.IDPrefix)+5, "…")
}

// arrivalName names a place held, as the bottom line asks about it.
func (m *Model) arrivalName(a *arrival) string {
	cut := func(s string) string { return ansi.Truncate(termsafe.String(desk.OneLine(s)), arriveWidth, "…") }
	switch {
	case a.approval != "":
		return tArriveApprovalName.F(m.lang, shortApproval(a.approval))
	case a.approvals && a.apvLane != "":
		return tArriveApprovalsOf.F(m.lang, cut(a.apvLane))
	case a.approvals:
		return tArriveApprovalsAll.In(m.lang)
	case a.want.Task != "":
		return tArriveTask.F(m.lang, cut(a.want.Task))
	}
	return tArriveProject.F(m.lang, cut(a.want.Project))
}

// actionShortcuts are the keys of action id, as [keys] binds them.
func (m *Model) actionShortcuts(id string) []string {
	for _, a := range m.withBindings(m.actions()) {
		if a.id == id {
			return a.shortcut
		}
	}
	return nil
}

// composing reports whether something is being written or decided that moving to another
// place would throw away or stop (design.md 2.2): a place that arrives then is only held,
// and asked about once it closes. An input opened empty counts (moving closes it).
func (m *Model) composing() bool {
	switch {
	case m.keysWin: // (nothing written, but it is read first: keysnotice.go)
		return true
	case m.prompt.mode != promptNone, m.search.active, m.picker != nil, m.bulkAsk != nil:
		return true
	case m.act != nil, m.secMove != nil, m.taskMove != nil, m.sendAfterEdit != nil, m.askWin != nil:
		return true
	case m.arrive.askFor != nil, m.editorOpen, m.wk != nil:
		return true
	case m.showing(overlayMenu) && m.win.search.typing:
		return true // (a name being typed in the space window)
	case m.apv.ask != nil, m.apv.asking, m.showing(overlayWaiting) && (m.waiting.ask != nil || m.waiting.edit != nil || len(m.waiting.picked) > 0), len(m.apv.picked) > 0, m.markCount() > 0:
		return true
	case m.showing(overlayAsk):
		return true // (closing it stops the question and drops its answer)
	case m.showing(overlayHelp) && (m.helpFrom == overlayAsk || m.helpFrom == overlayProposals):
		return true // (the help goes back to it)
	case m.showing(overlayProposals) && (m.proposals.confirm || m.verbs()), // (what was written again and marked)
		m.showing(overlayChatList) && (m.chatList.confirm || m.waiting.ask != nil || m.chatList.finding):
		return true
	case m.localShown() && m.anchorView.space:
		return true
	}
	if v := m.apv.screen; v != nil && m.showing(overlayWaiting) {
		// sending it, and the changes of Issue #294 (an entry's number asked, its draft, what
		// x takes out asked y/n, one being written)
		return v.approving || v.ask != "" || v.edit != nil || v.exclude != nil || v.excludeAll || v.busy
	}
	return false
}

// arriveFooter puts the mark of a place held on the right of line (the bottom line, cut to
// fit), or asks whether to move to it: the whole mark when it fits, else ↪ (key), else ↪.
func (m *Model) arriveFooter(line string) string {
	if m.arrive.askFor != nil {
		line = " " + m.st.today.Render(tArriveAsk.F(m.lang, m.arrivalName(m.arrive.askFor)))
	}
	if m.arrive.held == nil {
		return line
	}
	key := termsafe.String(m.actionKey("open_arrived"))
	short := tArriveMarkShort.F(m.lang, key)
	marks := []string{tArriveMark.F(m.lang, key), short, "↪"}
	if m.arrive.askFor != nil {
		marks = marks[1:]
	}
	mark := ""
	for _, c := range marks { // the first that fits beside the whole line
		if ansi.StringWidth(line)+1+ansi.StringWidth(c) <= m.width {
			mark = c
			break
		}
	}
	if mark == "" { // the line is cut to make room (a short line of text is kept with ↪ (key))
		mark = "↪"
		if m.width >= ansi.StringWidth(short)+1+arriveWidth {
			mark = short
		}
		line = ansi.Truncate(line, max(0, m.width-ansi.StringWidth(mark)-1), "…")
	}
	pad := max(1, m.width-ansi.StringWidth(line)-ansi.StringWidth(mark))
	return line + strings.Repeat(" ", pad) + m.st.footerKey.Render(mark)
}
