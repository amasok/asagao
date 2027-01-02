package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// What waits for the user (!, Issue #326, openspec tui-verbs design-4.md 3 章, boards 1-2
// and 6-1 to 6-3), in four tabs: the agents' writes to approve (approval.go), the
// conversations that await a reply, the tasks agents wait for, and the changes that have
// not reached Asana (write.go). The tabs are the same in both sets of keys.

// The tabs, in the order tab turns them.
const (
	sectionApprovals = iota
	sectionReplies
	sectionAgents
	sectionUnsent
	sectionEnd // (how many)
)

// waitingScreen is the state of the two tabs of conversations and tasks, and what the four
// share.
type waitingScreen struct {
	seq         int // the last read started (an older one is dropped)
	replies     []waitingReply
	agents      []waitingAgent
	replyCursor int
	agentCursor int
	top         int // the first line shown of those two tabs
	loaded      bool

	// choose is what still has to be read before the tab ! opens on is settled (a bit each):
	// 0 once a key was pressed.
	choose int
	ask    *waitAsk
	asking bool           // what cancelling changes not sent would do is being read (askCancel)
	edit   *unsentEdit    // another value being written for a change not sent (unsent.go)
	picked map[int64]bool // the changes not sent that are marked (V, *)
	// lastSend is the last key that sends pressed here, taken or not (sendHeld): kept as what
	// waits is closed and opened again (resetWaiting).
	lastSend sendPress
	// settleAt is when the cursor went on to the next one by itself: the keys that send and
	// discard are not taken for confirmSettle after it.
	settleAt time.Time
	// settleDraw is the approval it went on to, until its preview is drawn (settleAt is then
	// counted again: what cannot be read yet is not decided on).
	settleDraw string
}

// waitingReply is a row of 返事待ち: one the user said needs no reply stays, faint, until the
// tab is left (waived).
type waitingReply struct {
	awaitingItem
	waived bool
}

// waitingAgent is a row of AI が待っている: the user's task and the names of the first agents'
// tasks that wait on it.
type waitingAgent struct {
	task  readmodel.TaskSummary
	names []string
}

// What waiting.choose waits for.
const (
	chooseOutbox = 1 << iota
	chooseApprovals
	chooseWaiting
	chooseAll = chooseOutbox | chooseApprovals | chooseWaiting
)

type (
	waitingLoadedMsg struct {
		seq     int
		replies []awaitingItem
		agents  []waitingAgent
		err     error
	}
	// replyWaivedMsg is what x on a conversation did (now), waive or not.
	replyWaivedMsg struct {
		gid     string
		now     readmodel.AwaitingReply
		waive   bool
		changed bool
		err     error
	}
)

// inSidebar reports whether the keys act on the sidebar: not under what waits.
func (m *Model) inSidebar() bool { return m.focus == paneSidebar && !m.showing(overlayWaiting) }

// --- opening, reading ---

// resetWaiting puts the screen in its first state on tab section, nothing chosen.
func (m *Model) resetWaiting(section int) {
	m.openOverlay(overlayWaiting)
	m.outboxView.top = 0
	m.apv.section, m.apv.screen, m.apv.queue = section, nil, nil
	m.forgetPreviews()
	m.apv.listTop = 0
	m.waiting = waitingScreen{seq: m.waiting.seq, lastSend: m.waiting.lastSend}
}

// openWaiting is !: on the first tab that has something, as far as is known now; settled
// again once everything was read, unless a key was pressed.
func (m *Model) openWaiting() tea.Cmd {
	m.resetWaiting(m.firstWaiting())
	m.waiting.choose = chooseAll
	m.apv.openPending = true
	return tea.Batch(m.loadOutbox(), m.loadWaiting(), m.chooseApproval()) // (opening chooses the cursor's)
}

// openWaitingAt opens tab section.
func (m *Model) openWaitingAt(section int) tea.Cmd {
	cmd := m.openWaiting()
	m.waiting.choose, m.apv.section = 0, section
	return cmd
}

// repliesWaiting and agentsWaiting are how many rows 返事待ち and AI が待っている have: as
// listed while they are shown, else as the sidebar's read counted them.
func (m *Model) repliesWaiting() int {
	if !m.showing(overlayWaiting) || !m.waiting.loaded {
		return len(m.desk.awaiting)
	}
	n := 0
	for _, r := range m.waiting.replies {
		if !r.waived {
			n++
		}
	}
	return n
}

func (m *Model) agentsWaiting() int {
	if !m.showing(overlayWaiting) || !m.waiting.loaded {
		return m.desk.waitingAgents
	}
	return len(m.waiting.agents)
}

// firstWaiting is the first tab that has something (the approvals when none has).
func (m *Model) firstWaiting() int {
	switch {
	case m.anyApprovals():
	case m.repliesWaiting() > 0:
		return sectionReplies
	case m.agentsWaiting() > 0:
		return sectionAgents
	case len(m.outboxView.ops) > 0, len(m.outboxView.discards) > 0: // (what was dropped is listed there: discardStatus says so)
		return sectionUnsent
	}
	return sectionApprovals
}

// chooseTab settles the tab ! opened on again: read (a chooseX) has come.
func (m *Model) chooseTab(read int) {
	if m.waiting.choose == 0 || !m.showing(overlayWaiting) {
		return
	}
	m.waiting.choose &^= read
	m.apv.section = m.firstWaiting()
}

// loadWaiting reads the two tabs of conversations and tasks.
func (m *Model) loadWaiting() tea.Cmd {
	if m.deps.App == nil {
		return nil
	}
	m.waiting.seq++
	st, seq := m.deps.App, m.waiting.seq
	return func() tea.Msg {
		msg := waitingLoadedMsg{seq: seq}
		if msg.replies, msg.err = awaitingItems(m.ctx, st); msg.err != nil {
			return msg
		}
		tasks, names, err := st.Query().WaitingAgentsList(m.ctx, waitingAgentsShown)
		if err != nil {
			msg.err = err
			return msg
		}
		for _, t := range tasks {
			a := waitingAgent{task: t}
			for _, n := range names[t.GID] {
				a.names = append(a.names, desk.DepName(termsafe.String(n)))
			}
			msg.agents = append(msg.agents, a)
		}
		return msg
	}
}

// awaitingItems are the conversations that await the user's reply, the newest first.
func awaitingItems(ctx context.Context, st *app.UseCases) ([]awaitingItem, error) {
	q := st.Query()
	aw, err := q.AwaitingReplies(ctx)
	if err != nil || len(aw) == 0 {
		return nil, err
	}
	res, err := q.ListTasksNoted(ctx, app.TaskList{Filter: readmodel.TaskFilter{AwaitingReply: true}})
	if err != nil {
		return nil, err
	}
	by := make(map[string]readmodel.AwaitingReply, len(aw))
	for _, a := range aw {
		by[a.TaskGID] = a
	}
	var out []awaitingItem
	for _, t := range res.Tasks {
		if a, ok := by[t.GID]; ok { // (else answered between the two reads)
			out = append(out, awaitingItem{task: t, reply: a})
		}
	}
	return out, nil
}

func (m *Model) onWaitingLoaded(msg waitingLoadedMsg) {
	w := &m.waiting
	if msg.seq != w.seq {
		return
	}
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return
	}
	at := m.waitingGID()
	replies := make([]waitingReply, 0, len(msg.replies))
	for _, it := range msg.replies {
		replies = append(replies, waitingReply{awaitingItem: it})
	}
	for _, r := range w.replies { // (said to need no reply in this visit: they stay until it ends)
		if r.waived && !slices.ContainsFunc(msg.replies, func(it awaitingItem) bool { return it.task.GID == r.task.GID }) {
			replies = append(replies, r)
		}
	}
	slices.SortStableFunc(replies, func(a, b waitingReply) int { // the oldest first
		if c := strings.Compare(a.reply.At, b.reply.At); c != 0 {
			return c
		}
		return strings.Compare(a.task.GID, b.task.GID)
	})
	w.replies, w.agents, w.loaded = replies, msg.agents, true
	w.replyCursor = clamp(w.replyCursor, 0, max(0, len(w.replies)-1))
	w.agentCursor = clamp(w.agentCursor, 0, max(0, len(w.agents)-1))
	switch m.apv.section { // the cursor stays on its row
	case sectionReplies:
		if i := slices.IndexFunc(w.replies, func(r waitingReply) bool { return r.task.GID == at }); i >= 0 {
			w.replyCursor = i
		}
	case sectionAgents:
		if i := slices.IndexFunc(w.agents, func(a waitingAgent) bool { return a.task.GID == at }); i >= 0 {
			w.agentCursor = i
		}
	}
	m.pruneAct()
	m.chooseTab(chooseWaiting)
}

// --- what is under the cursor ---

// waitingReplyRow is the row of 返事待ち under the cursor (nil: none, or another tab).
func (m *Model) waitingReplyRow() *waitingReply {
	w := &m.waiting
	if m.apv.section != sectionReplies || w.replyCursor >= len(w.replies) {
		return nil
	}
	return &w.replies[w.replyCursor]
}

// waitingTask is the task the cursor is on in what waits (nil: none, or a tab of others): the
// one the actions act on there, never the one in the list behind.
func (m *Model) waitingTask() *readmodel.TaskSummary {
	if m.apv.section == sectionReplies {
		if r := m.waitingReplyRow(); r != nil {
			return &r.task
		}
	}
	if w := &m.waiting; m.apv.section == sectionAgents && w.agentCursor < len(w.agents) {
		return &w.agents[w.agentCursor].task
	}
	return nil
}

func (m *Model) waitingGID() string {
	if t := m.waitingTask(); t != nil {
		return t.GID
	}
	return ""
}

// waitingTaskOf is task g of the two tabs as it was read last (nil: not there any more).
func (m *Model) waitingTaskOf(g string) *readmodel.TaskSummary {
	for i := range m.waiting.replies {
		if m.waiting.replies[i].task.GID == g {
			return &m.waiting.replies[i].task
		}
	}
	for i := range m.waiting.agents {
		if m.waiting.agents[i].task.GID == g {
			return &m.waiting.agents[i].task
		}
	}
	return nil
}

// --- the keys ---

func (m *Model) handleWaitingKey(key string) (tea.Model, tea.Cmd) {
	if m.wk != nil { // the passkeys' screen (webkeys.go)
		return m.handleWebKeysKey(key)
	}
	if m.waiting.edit != nil {
		return m, m.handleUnsentEditKey(key)
	}
	if m.waiting.asking {
		return m, nil // (the question is about to open)
	}
	m.waiting.choose = 0
	if key == "?" && m.apv.screen != nil && !m.typingApproval() && !m.apv.asking {
		m.openHelpOver(overlayWaiting)
		return m, nil
	}
	if m.apv.screen == nil && !m.apv.asking {
		switch m.commandFor(screenOutbox, key) { // (the same on the four tabs)
		case cmdOtherTab:
			return m, m.turnWaiting(1)
		case cmdPrevTab:
			return m, m.turnWaiting(-1)
		case cmdChats: // (whatever [keys] says of agent_chats)
			m.leaveWaiting()
			return m, m.openChatList("", false)
		}
		switch key {
		case "?":
			m.openHelpOver(overlayWaiting)
			return m, nil
		case "space":
			m.leaveWaiting()
			return m, m.openMore()
		}
	}
	if m.showApprovals() || m.apv.screen != nil {
		return m.handleApprovalKey(key)
	}
	if m.apv.section == sectionUnsent {
		return m.handleOutboxKey(key)
	}
	return m, m.handleWaitingRows(key)
}

// leaveWaiting closes what waits.
func (m *Model) leaveWaiting() {
	m.closeOverlay(overlayWaiting)
	m.forgetPreviews()
	m.leaveWaitingTab()
}

// leaveWaitingTab forgets the rows said to need no reply: they stay only while seen.
func (m *Model) leaveWaitingTab() {
	w := &m.waiting
	w.replies = slices.DeleteFunc(w.replies, func(r waitingReply) bool { return r.waived })
	w.replyCursor = clamp(w.replyCursor, 0, max(0, len(w.replies)-1))
	w.top = 0
	w.edit, w.picked = nil, nil // (marks never act on what is not seen)
}

// turnWaiting goes to the next tab (d 1) or the one before (-1), round.
func (m *Model) turnWaiting(d int) tea.Cmd {
	m.leaveWaitingTab()
	m.apv.section = (m.apv.section + d + sectionEnd) % sectionEnd
	m.outboxView.top = 0
	switch m.apv.section {
	case sectionApprovals:
		m.showApprovalCursor()
		return m.chooseApproval()
	case sectionUnsent:
		m.showOpCursor()
	}
	return nil
}

// moveWaiting moves the cursor of the tab of rows shown by d.
func (m *Model) moveWaiting(d int) {
	w := &m.waiting
	if m.apv.section == sectionReplies {
		w.replyCursor = clamp(w.replyCursor+d, 0, max(0, len(w.replies)-1))
		return
	}
	w.agentCursor = clamp(w.agentCursor+d, 0, max(0, len(w.agents)-1))
}

// handleWaitingRows are the keys of 返事待ち and AI が待っている.
func (m *Model) handleWaitingRows(key string) tea.Cmd {
	screen := screenReplies
	if m.apv.section == sectionAgents {
		screen = screenAgents
	}
	switch key {
	case "j", "down":
		m.moveWaiting(1)
		return nil
	case "k", "up":
		m.moveWaiting(-1)
		return nil
	case "g", "home":
		m.moveWaiting(-len(m.waiting.replies) - len(m.waiting.agents))
		return nil
	case "G", "end":
		m.moveWaiting(len(m.waiting.replies) + len(m.waiting.agents))
		return nil
	}
	per := 4 // the lines of a row, the blank one too
	rows := max(1, (m.outboxHeight()-3)/per)
	if d, ok := pageDelta(key, max(1, rows/2), rows); ok {
		m.moveWaiting(d)
		return nil
	}
	cmd := m.commandFor(screen, key)
	if cmd == "esc" || cmd == "q" || cmd == cmdCloseScreen {
		m.leaveWaiting()
		return nil
	}
	t := m.waitingTask()
	if t == nil {
		return nil
	}
	task := *t
	switch cmd {
	case "enter":
		reply := m.waitingReplyRow()
		var it awaitingItem
		if reply != nil {
			it = reply.awaitingItem
		}
		m.leaveWaiting()
		if reply != nil {
			return m.openAwaiting(&it)
		}
		return m.openTaskDetail(task.GID)
	case cmdComment:
		if task.Place.IsDesk() {
			return m.openComment(task)
		}
		return m.openAnchorComment(task.GID, desk.OneLine(task.Name))
	case cmdWaive:
		r := m.waitingReplyRow()
		return m.waiveReply(r.reply, !r.waived)
	case cmdAsk:
		return m.openAskWindow(askTaskTarget(task, app.AskScopeTree), "")
	case cmdOut:
		return m.openWaitingAct(windowOut, task)
	case cmdSet:
		return m.openWaitingAct(windowSet, task)
	case cmdMove:
		return m.openWaitingAct(windowMove, task)
	case cmdEdit:
		return m.editTask(task.GID)
	case cmdComplete:
		return m.toggleComplete(task)
	case cmdDiscard:
		return m.confirmDeleteOf(task, false)
	}
	return nil
}

// openWaitingAct opens window kind on t, a row of what waits.
func (m *Model) openWaitingAct(kind windowKind, t readmodel.TaskSummary) tea.Cmd {
	return m.showAct(&actWindow{kind: kind, tasks: []readmodel.TaskSummary{t}, waiting: true, startOK: true})
}

// --- no reply needed ---

// waiveReply says that the agent's comment of reply needs no reply, or that it does after
// all.
func (m *Model) waiveReply(reply readmodel.AwaitingReply, waive bool) tea.Cmd {
	d, ctx := m.deps.App.Desk(m.deps.Now), m.ctx
	return func() tea.Msg {
		now, changed, err := d.WaiveReply(ctx, reply, waive)
		return replyWaivedMsg{gid: reply.TaskGID, now: now, waive: waive, changed: changed, err: err}
	}
}

func (m *Model) onReplyWaived(msg replyWaivedMsg) tea.Cmd {
	l := m.lang
	i := slices.IndexFunc(m.waiting.replies, func(r waitingReply) bool { return r.task.GID == msg.gid })
	seen := m.showing(overlayWaiting) && m.apv.section == sectionReplies && i >= 0
	switch {
	case msg.err != nil:
		m.status = tWriteError.F(l, errText(l, msg.err))
	case msg.changed:
		m.status = tWaitGoneOn.In(l)
		if seen { // (it is read again: as it is now)
			m.waiting.replies[i].waived = false
		}
	default:
		switch {
		case !msg.waive:
			m.status = tWaitUnwaived.In(l)
		case seen:
			m.status = tWaitWaived.In(l)
		default:
			m.status = tWaitWaivedHere.In(l)
		}
		if seen {
			m.waiting.replies[i].reply, m.waiting.replies[i].waived = msg.now, msg.waive
		}
	}
	return m.reloadShown()
}

// waiveHere is x on comment c of the ⌂ tab: only the one that awaits the reply.
func (m *Model) waiveHere(c readmodel.DeskCommentRow) tea.Cmd {
	for _, a := range m.desk.awaiting {
		if a.Comment == c.GID && a.ChangedAt == c.ChangedAt { // (as it is shown)
			return m.waiveReply(a, true)
		}
	}
	m.status = tWaitOnlyAsked.In(m.lang)
	return nil
}

// awaitsHere reports whether c is the comment of the ⌂ tab that awaits the reply.
func (m *Model) awaitsHere(c *readmodel.DeskCommentRow) bool {
	return c != nil && slices.ContainsFunc(m.desk.awaiting, func(a readmodel.AwaitingReply) bool { return a.Comment == c.GID })
}

// --- a question over it ---

// waitAsk is a question asked over what waits: do is done on y (or enter).
type waitAsk struct {
	title string
	lines []string
	do    func(m *Model) tea.Cmd
	// enterOnly: y does not answer it, as y is the key that opened it (sendAskEnterOnly).
	enterOnly bool
}

// sendAskEnterOnly reports whether a question that the key that sends opened, and that may
// overwrite what Asana has, is answered with enter alone: when that key is y, y held down
// must not go through it (Issue #455 design.md 4 章).
func (m *Model) sendAskEnterOnly() bool { return m.commandFor(screenOutbox, "y") == cmdGoOn }

// handleWaitAsk answers the question: only y and enter do it, n and esc leave
// it; any other key does nothing, so that x pressed twice neither answers nor hides it.
func (m *Model) handleWaitAsk(key string) tea.Cmd {
	ask := m.waiting.ask
	switch key {
	case "y", "enter", "Y":
		if ask.enterOnly && key != "enter" {
			return nil
		}
		m.waiting.ask = nil
		return ask.do(m)
	case "n", "esc", "q":
		m.waiting.ask = nil
		m.status = tWaitStopped.In(m.lang)
	}
	return nil
}

// waitAskLines are the title and the lines of the question in a window at r.
func (m *Model) waitAskLines(r windowRect) (string, []string) {
	inner := max(1, r.w-4)
	title := m.waiting.ask.title
	var lines []string
	add := func(s string) { lines = append(lines, strings.Split(wrapText(s, inner, ""), "\n")...) }
	if ansi.StringWidth(title) > r.w-6 { // a question is never cut
		add(title)
		title = ""
	}
	for _, s := range m.waiting.ask.lines {
		add(s)
	}
	return title, lines
}

// renderWaitAsk draws the question over back.
func (m *Model) renderWaitAsk(back string, bodyH int) string {
	r := m.windowSize(confirmWidth, bodyH)
	title, lines := m.waitAskLines(r)
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.layWindow(back, m.box(title, "", lines, r.w, h, m.st.accent), r, bodyH)
}

func (m *Model) waitAskFooter() [][2]string {
	yes := "y"
	if m.waiting.ask.enterOnly {
		yes = "enter"
	}
	return [][2]string{{yes, tWaitYes.In(m.lang)}, {"esc", tPickCancel.In(m.lang)}}
}

// sendAgain is how long a key that sends is not taken after it was last pressed, taken or
// not: held down it repeats all the time, and must not go on to the next one.
const sendAgain = time.Second

// sendPress is a key that sends, and when it was pressed.
type sendPress struct {
	key string
	at  time.Time
}

// pressedAgain notes that key, one that sends, is pressed now, and reports how long after
// the press before it is, and whether that was of the same key within sendAgain (or later
// than now: the clock was set back).
func (m *Model) pressedAgain(key string) (since time.Duration, again bool) {
	last, now := m.waiting.lastSend, m.deps.Now()
	m.waiting.lastSend = sendPress{key: key, at: now}
	since = now.Sub(last.at)
	return since, last.key == key && since < sendAgain
}

// sendScreen is the screen of what waits whose keys send (ok false: none is shown).
func (m *Model) sendScreen() (s screenID, ok bool) {
	switch v := m.apv.screen; {
	case v != nil && v.table != nil:
		return screenApprovalEdit, true
	case v != nil, m.apv.section == sectionApprovals:
		return screenApprovals, true
	}
	return screenOutbox, m.apv.section == sectionUnsent
}

// sendHeld reports whether key, pressed in what waits, is one that sends (or the y of a
// question over it) that comes within sendAgain of the last time it was pressed: it is
// dropped, and said to be when it may have been meant (Issue #455 design.md 4 章). Called
// before anything else drops a key, so that every press counts. Another key pressed between
// shows that it was let go; one that only says where it went changes nothing.
func (m *Model) sendHeld(key string) bool {
	w := &m.waiting
	ask := m.topIs(layerWaitAsk) && m.showing(overlayWaiting)
	if !ask && (!m.topIs(layerWaiting) || m.wk != nil || w.edit != nil || m.typingApproval()) {
		return false // (a value is typed, …)
	}
	sends, moved := ask && (key == "y" || key == "Y"), false
	if s, ok := m.sendScreen(); ok && !ask {
		cmd := m.commandFor(s, key)
		sends, moved = cmd == cmdApprove || cmd == cmdGoOn, m.movedScreenKey(s, key) != ""
	}
	if !sends {
		if key != w.lastSend.key && !moved {
			w.lastSend = sendPress{}
		}
		return false
	}
	since, again := m.pressedAgain(strings.ToLower(key))
	if !again {
		return false
	}
	// (before confirmSettle it is a repeat of the terminal's; where enter answers, waiting
	// does not help)
	if since >= confirmSettle && !(ask && w.ask.enterOnly) {
		if said := tWaitHeld.F(m.lang, key); m.status == "" {
			m.status = said
		} else if !strings.Contains(m.status, said) {
			m.status += tStartAfterStatus.In(m.lang) + said
		}
	}
	return true
}

// waitSettling reports whether a key that sends or discards comes too soon after the cursor
// went on to the next one by itself.
func (m *Model) waitSettling() bool {
	if m.waiting.settleAt.IsZero() {
		return false
	}
	d := m.deps.Now().Sub(m.waiting.settleAt)
	return d >= 0 && d < confirmSettle
}

// --- drawing ---

// waitingHeadName is the name in the header: 待っているもの, and how many.
func (m *Model) waitingHeadName() string {
	if v := m.apv.screen; v != nil && m.wk == nil { // (boards 6-2)
		name := shortID(v.id)
		if i := m.approvalIndexAll(v.id); i >= 0 {
			name = m.approvalName(m.apv.all[i])
		}
		return m.st.paneTitle.Render(tWaitTabApprovals.In(m.lang)) + "  " + m.st.dim.Render(name)
	}
	n, _ := m.waitingCount()
	return m.st.paneTitle.Render(tWaitTitle.In(m.lang)) + "  " + m.st.dim.Render(tWaitCount.F(m.lang, n))
}

// waitingTrouble is what is wrong with the changes not sent, on the right of the header
// while their tab is shown ("": nothing).
func (m *Model) waitingTrouble() string {
	if m.apv.section != sectionUnsent {
		return ""
	}
	var parts []string
	for _, c := range []struct {
		n    int
		text i18n.Text
	}{{m.outbox.conflict, tWaitConflicts}, {m.outbox.failed, tWaitFailed}} {
		if c.n > 0 {
			parts = append(parts, c.text.F(m.lang, c.n))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return m.st.errorText.Render(strings.Join(parts, tSideSep.In(m.lang))) + "  "
}

// waitingApprovalCount is the number of the tab of approvals: those listed, "2/5" while the
// filter by lane hides some.
func (m *Model) waitingApprovalCount() string {
	shown, hidden := m.laneCounts()
	if m.apv.filter.on {
		return strconv.Itoa(shown) + "/" + strconv.Itoa(shown+hidden)
	}
	return strconv.Itoa(shown)
}

// waitingTabs is the line of the four tabs, w wide.
func (m *Model) waitingTabs(w int) string {
	l := m.lang
	replies, agents, unsent := m.repliesWaiting(), m.agentsWaiting(), len(m.outboxView.ops)
	line := func(waits i18n.Text) string {
		return m.tabLine([]string{tWaitTabApprovals.In(l) + " " + m.waitingApprovalCount(), tWaitTabReplies.In(l) + " " + strconv.Itoa(replies),
			waits.In(l) + " " + strconv.Itoa(agents), tWaitTabUnsent.In(l) + " " + strconv.Itoa(unsent)}, m.apv.section, nil, false)
	}
	if s := line(tWaitTabAgents); ansi.StringWidth(s) <= w {
		return s
	}
	return line(tWaitTabAgentsShort)
}

// waitingBand is the line under the tabs: how the filter by lane narrows the approvals.
func (m *Model) waitingBand() string {
	if m.apv.section != sectionApprovals || !m.apv.filter.on {
		return ""
	}
	return m.st.label.Render(m.laneBand())
}

func (m *Model) renderWaiting(w, h int) string {
	body := m.renderWaitingTab(w, h)
	if m.waiting.edit != nil && m.waiting.ask == nil { // (a question takes its place)
		return m.renderUnsentEdit(body, h)
	}
	return body
}

func (m *Model) renderWaitingTab(w, h int) string {
	switch {
	case m.wk != nil, m.apv.screen != nil, m.apv.section == sectionApprovals, m.apv.section == sectionUnsent:
		return m.renderOutbox(w, h)
	}
	inner := max(10, w-4)
	var rows []string
	note, none, cursor, n := tWaitRepliesNote, tAwaitingNone, m.waiting.replyCursor, len(m.waiting.replies)
	if m.apv.section == sectionAgents {
		note, none, cursor, n = tWaitAgentsNote, tWaitingAgentsNone, m.waiting.agentCursor, len(m.waiting.agents)
	}
	from, to := 0, 0
	for i := range n {
		if i > 0 {
			rows = append(rows, "")
		}
		var item []string
		if m.apv.section == sectionReplies {
			item = m.waitingReplyLines(m.waiting.replies[i], i == cursor, inner)
		} else {
			item = m.waitingAgentLines(m.waiting.agents[i], i == cursor, inner)
		}
		if i == cursor {
			from, to = len(rows), len(rows)+len(item)-1
		}
		rows = append(rows, item...)
	}
	head := []string{m.waitingTabs(inner), m.st.dim.Render(ansi.Truncate(note.In(m.lang), inner, "…")), ""}
	if n == 0 {
		head[1] = ""
		if m.waiting.loaded {
			head[1], head = none.In(m.lang), head[:2]
			head = []string{head[0], "", head[1]}
		}
	}
	bodyH := h - 2
	room := max(1, bodyH-len(head))
	var foot []string
	if legend := strings.Split(wrapText(tWaitLegend.In(m.lang), inner, ""), "\n"); len(rows)+len(legend)+1 <= room {
		for _, s := range legend {
			foot = append(foot, m.st.dim.Render(s))
		}
	}
	if len(rows) > room { // all the cursor's lines are seen
		top := clamp(m.waiting.top, to-(room-2), from)
		rows, m.waiting.top = m.scrolled(rows, top, -1, room)
	} else {
		m.waiting.top = 0
	}
	lines := append(head, rows...)
	for len(foot) > 0 && len(lines) < bodyH-len(foot) {
		lines = append(lines, "")
	}
	lines = append(lines, foot...)
	return m.boxPane(lines, w, h, true)
}

// waitingName is the name of a row, bold when it is the one selected (boards 1-2 and 6-1).
func (m *Model) waitingName(name string, selected bool) string {
	if !selected {
		return name
	}
	return m.st.text().Bold(true).Render(name)
}

// waitingFirst is the first line of a row: ☐, its name and what is on the right, cw wide.
func waitingFirst(name, right string, cw int) string {
	rw := ansi.StringWidth(right)
	left := ansi.Truncate(name, max(1, cw-rw-1), "…")
	return left + strings.Repeat(" ", max(1, cw-ansi.StringWidth(left)-rw)) + right
}

// waitingQuestionLines is how many lines of what the agent asked a row shows.
const waitingQuestionLines = 2

// waitingReplyLines draws row r of 返事待ち, inner wide: the task; who asked, when and where;
// and what was asked, outside the item.
func (m *Model) waitingReplyLines(r waitingReply, selected bool, inner int) []string {
	l, cw := m.lang, max(4, inner-2)
	chip := m.chip(tChipReply.In(l), chipAsked)
	name := m.st.dim.Render(markOpen) + " " + m.waitingName(one(desk.OneLine(r.task.Name)), selected && !r.waived)
	if r.waived {
		chip, name = m.chip(tWaitChipWaived.In(l), chipDim), m.st.dim.Render(name)
	}
	parts := []string{format.ThreadWho(l, r.reply.By)}
	if at, err := time.Parse(time.RFC3339Nano, r.reply.At); err == nil {
		parts = append(parts, waitAgo(l, at, m.deps.Now()))
	}
	parts = append(parts, m.waitingWhere(r.task))
	state := itemPlain
	if selected {
		state = itemSelected
	}
	out := m.renderItem([]string{waitingFirst(name, chip, cw), "  " + m.st.dim.Render(strings.Join(parts, tSideSep.In(l)))}, inner, state)
	text := one(oneline.String(r.reply.Text))
	if text == "" {
		return out
	}
	asked := strings.Split(wrapText(text, max(1, inner-5), ""), "\n")
	if len(asked) > waitingQuestionLines {
		asked = asked[:waitingQuestionLines]
		asked[len(asked)-1] = ansi.Truncate(asked[len(asked)-1], max(1, inner-6), "") + "…"
	}
	bar := "  " + m.st.dim.Render(desk.TextBar) + " "
	for _, s := range asked {
		if r.waived {
			s = m.st.dim.Render(s)
		}
		out = append(out, bar+s)
	}
	return out
}

// waitingWhere is where the conversation about t is: its local project, or the thread of an
// Asana task and its project.
func (m *Model) waitingWhere(t readmodel.TaskSummary) string {
	if t.Place.IsDesk() {
		return one(m.awaitingWhere(t))
	}
	if len(t.Memberships) > 0 {
		return tWaitThreadOf.F(m.lang, one(desk.OneLine(t.Memberships[0].ProjectName)))
	}
	return tWaitThread.In(m.lang)
}

// waitingAgentLines draws row a of AI が待っている, inner wide: the task; where it is and the
// agents' tasks that wait on it.
func (m *Model) waitingAgentLines(a waitingAgent, selected bool, inner int) []string {
	l := m.lang
	right := m.chip(tDeskAgentsWait.F(l, a.task.WaitingAgents), chipAsked)
	names := make([]string, 0, len(a.names))
	for _, n := range a.names {
		names = append(names, one(n))
	}
	under := markWaitingAgents + " " + strings.Join(names, tWaitingAgentsSep.In(l))
	if more := a.task.WaitingAgents - len(names); more > 0 {
		under += " " + tWaitingAgentsMore.F(l, more)
	}
	parts := []string{one(m.awaitingWhere(a.task))}
	if len(names) > 0 {
		parts = append(parts, under)
	}
	state := itemPlain
	if selected {
		state = itemSelected
	}
	return m.renderItem([]string{waitingFirst(m.st.dim.Render(markOpen)+" "+m.waitingName(one(desk.OneLine(a.task.Name)), selected), right, max(4, inner-2)),
		"  " + m.st.dim.Render(strings.Join(parts, tSideSep.In(l)))}, inner, state)
}

// waitAgo is when something at was, in words: "2 分前".
func waitAgo(l i18n.Lang, at, now time.Time) string {
	at = at.In(now.Location())
	d, day := now.Sub(at), at.Format(time.DateOnly)
	switch {
	case d < time.Minute:
		return tWaitNow.In(l)
	case d < time.Hour:
		return tWaitMin.F(l, int(d.Minutes()))
	case day == now.Format(time.DateOnly):
		return tWaitHours.F(l, int(d.Hours()))
	case day == now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tWaitDay.In(l)
	case d < 7*24*time.Hour:
		return tWaitDays.F(l, int(d.Hours()/24)+1)
	}
	return shortAgo(l, at, now)
}

// waitingFooter are the keys of the tab shown.
func (m *Model) waitingFooter() [][2]string {
	l := m.lang
	help := [2]string{"?", tFootHelp.In(l)}
	if m.narrow() {
		help[1] = ""
	}
	tab := [2]string{"tab", tFootWaitTabs.In(l)}
	if m.wk != nil { // (the passkeys' screen tells its keys itself)
		return m.footerHints()
	}
	switch m.apv.section {
	case sectionApprovals:
		return m.approvalFooter() // (approvalverbs.go)
	case sectionUnsent:
		return m.unsentFooter()
	case sectionReplies:
		return [][2]string{tab, {m.screenKeyOf(screenReplies, cmdComment), tFootReply.In(l)}, {"enter", tFootThread.In(l)}, {"x", tFootNoReply.In(l)}, {"@", tFootAsk.In(l)}, help}
	}
	return [][2]string{tab, {"x", tFootMarkDone.In(l)}, {"enter", tFootDetail.In(l)}, {"s", tFootSet.In(l)}, {"@", tFootAsk.In(l)}, help}
}
