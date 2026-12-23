package tui

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The list of the conversations in verbs (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs design-5.md
// 4 章, board 7-5): a table, found by the name asked about and the last question with /, and
// d deletes once asked. What it reads and deletes is chatlist.go's.
//
// Over it are the agents that watch, and first in it the requests to them that have not ended
// or whose end the user has not seen (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design-tui-answer.md 5 章): what was asked is found here after its screen was closed.

// chatAsk is a row of the list: request req and, once it is answered, the conversation its
// answer is in (ID "": deleted); or conversation chat alone (req.ID "").
type chatAsk struct {
	req   agentwatch.Request
	chat  readmodel.AgentChatSummary
	turns int // of the conversation, that of the answer awaited too
}

// chatAsks are the rows of the requests of reqs that have not ended or whose end was not
// seen, in their order, and those of chats that are not one of them. Answers in the same
// conversation, which are seen together, are one row.
func chatAsks(reqs []agentwatch.Request, chats []readmodel.AgentChatSummary) ([]chatAsk, []readmodel.AgentChatSummary) {
	var asks []chatAsk
	answered := map[string]bool{}
	for _, r := range reqs {
		if !r.State.Open() && !agentwatch.Unseen(r) || answered[r.ChatID] && r.State == agentwatch.Answered {
			continue
		}
		a := chatAsk{req: r, turns: 1}
		i := slices.IndexFunc(chats, func(c readmodel.AgentChatSummary) bool { return r.ChatID != "" && c.ID == r.ChatID })
		switch {
		case r.State == agentwatch.Answered:
			answered[r.ChatID] = true
			if i >= 0 {
				a.chat, a.turns = chats[i], chats[i].Turns
			}
		case i >= 0:
			a.turns = chats[i].Turns + 1
		}
		asks = append(asks, a)
	}
	var rest []readmodel.AgentChatSummary
	for _, c := range chats {
		if !answered[c.ID] {
			rest = append(rest, c)
		}
	}
	return asks, rest
}

// summary is the row as a conversation, for its columns and for /.
func (a chatAsk) summary() readmodel.AgentChatSummary {
	if a.req.ID == "" {
		return a.chat
	}
	r := a.req
	return readmodel.AgentChatSummary{ID: a.chat.ID, Scope: r.Scope, TargetGID: r.TargetGID, TargetName: r.TargetName, MarkedGIDs: r.MarkedGIDs,
		Turns: a.turns, LastQuestion: r.Question}
}

// rows is how many rows there are, row the i-th (false: there is none).
func (v *chatListScreen) rows() int { return len(v.asks) + len(v.items) }

func (v *chatListScreen) row(i int) (chatAsk, bool) {
	switch {
	case i < 0 || i >= v.rows():
		return chatAsk{}, false
	case i < len(v.asks):
		return v.asks[i], true
	}
	return chatAsk{chat: v.items[i-len(v.asks)]}, true
}

// refreshChatList reads the list again with the cursor on the same row, wherever it is now:
// a request seen is its conversation's row.
func (m *Model) refreshChatList() {
	v := &m.chatList
	was, ok := v.row(v.cursor)
	m.loadChatList()
	if !ok {
		return
	}
	at := -1
	for i := range v.rows() {
		a, _ := v.row(i)
		if was.req.ID != "" && a.req.ID == was.req.ID {
			v.cursor = i
			return
		}
		if was.chat.ID != "" && a.chat.ID == was.chat.ID {
			at = i
		}
	}
	if at >= 0 {
		v.cursor = at
	}
}

// openChatRow is enter on row a: the conversation, or the screen of a request without an
// answer.
func (m *Model) openChatRow(a chatAsk) tea.Cmd {
	if a.req.ID == "" {
		return m.openChat(a.chat.ID)
	}
	m.readAgentsNow() // (it may have ended since the list was read)
	r := a.req
	if i := slices.IndexFunc(m.agents.now.Requests, func(x agentwatch.Request) bool { return x.ID == r.ID }); i >= 0 {
		r = m.agents.now.Requests[i]
	}
	switch r.State {
	case agentwatch.Answered:
		return m.openAnswer(r)
	case agentwatch.Cancelled:
		m.status = tAskWaitElsewhere.In(m.lang)
		m.refreshChatList()
		return nil
	}
	return m.openRequest(r)
}

// openAnswer shows the answer of r. When its conversation was deleted it says so, and the
// answers in it count as seen: nothing is left to read.
func (m *Model) openAnswer(r agentwatch.Request) tea.Cmd {
	chats, err := m.deps.App.AgentChats(m.deps.Now).List(m.ctx, readmodel.AgentChatFilter{})
	if err != nil {
		m.status = tChatListError.F(m.lang, errText(m.lang, err))
		return nil
	}
	if slices.ContainsFunc(chats, func(c readmodel.AgentChatSummary) bool { return c.ID == r.ChatID }) {
		return m.showAnswer(r, r.ChatID)
	}
	m.status = tChatsDeleted.In(m.lang)
	seen := m.seeChat(r.ChatID)
	m.refreshChatList()
	return seen
}

// openRequest shows r, which has no answer, on the screen that waits for it: as if it had not
// been closed. How it ended counts as seen then; until it ends, it is told of here once the
// screen is closed again.
func (m *Model) openRequest(r agentwatch.Request) tea.Cmd {
	t, err := m.keptTarget(r.Scope, r.TargetGID, r.TargetName, r.MarkedGIDs)
	if err != nil {
		m.status = tChatListError.F(m.lang, errText(m.lang, err))
		return nil
	}
	t.chat = r.ChatID
	w := m.agents.now.Watcher(r.Watcher)
	if w.ID == "" { // (not recorded any more)
		w = agentwatch.Watcher{ID: r.Watcher, By: r.WatcherBy, Lane: r.WatcherLane}
	}
	m.stopAsk()
	m.askView = askScreen{phase: askWaiting, seq: m.askView.seq + 1, target: t, question: r.Question, started: r.AskedAt,
		to: askTo{agentwatch.ToWatcher, w}, req: r}
	m.chatList = chatListScreen{}
	m.openOverlay(overlayAsk)
	if !r.State.Open() {
		return m.seeRequests(r)
	}
	if m.agents.mine == nil {
		m.agents.mine = map[string]bool{}
	}
	m.agents.mine[r.ID] = true
	return m.askTick(m.askView.seq)
}

// dropChatRow is d on row a: a request that has not ended is cancelled, one that ended
// without an answer taken off the list, and a conversation deleted once asked.
func (m *Model) dropChatRow(a chatAsk) tea.Cmd {
	r := a.req
	switch {
	case r.ID != "" && r.State.Open():
		if err := m.agentRequests().Cancel(m.ctx, r.ID); err != nil {
			m.status = m.notCancelled(err) // (how it ended is on its row now)
		} else {
			delete(m.agents.mine, r.ID)
			m.status = tAskWaitCancelled.In(m.lang)
		}
		m.readAgentsNow()
		m.refreshChatList()
		return nil
	case r.ID != "" && (r.State != agentwatch.Answered || a.chat.ID == "" && m.chatList.err == nil):
		m.status = tChatsOff.In(m.lang)
		var seen tea.Cmd
		if r.State == agentwatch.Answered {
			seen = m.seeChat(r.ChatID)
		} else {
			seen = m.seeRequests(r)
		}
		m.refreshChatList()
		return seen
	case a.chat.ID != "":
		m.askDeleteChat(a.summary())
	}
	return nil
}

// chatMatches reports whether c is one of those looked for.
func (m *Model) chatMatches(c readmodel.AgentChatSummary) bool {
	q := strings.ToLower(strings.TrimSpace(m.chatList.query))
	return q == "" || strings.Contains(strings.ToLower(chatName(c)), q) ||
		strings.Contains(strings.ToLower(oneline.String(c.LastQuestion)), q)
}

// chatName is what c is about, as the list says it.
func chatName(c readmodel.AgentChatSummary) string {
	if name := desk.OneLine(c.TargetName); name != "" {
		return name
	}
	return oneline.String(c.TargetGID)
}

// chatScopeName is the scope of c, as the table says it.
func chatScopeName(l i18n.Lang, c readmodel.AgentChatSummary) string {
	switch app.AskScope(c.Scope) {
	case app.AskScopeTask:
		return tChatsTask.In(l)
	case app.AskScopeTree:
		return tChatsTree.In(l)
	case app.AskScopeProject:
		return tChatsProject.In(l)
	case app.AskScopeMarked:
		return tAskWinMarked.F(l, len(c.MarkedGIDs))
	}
	return oneline.String(c.Scope)
}

// handleChatListVerbs takes the keys of the list in verbs.
func (m *Model) handleChatListVerbs(msg tea.KeyPressMsg) tea.Cmd {
	v, key := &m.chatList, msg.String()
	last := max(0, v.rows()-1)
	find := func(q string) {
		v.query, v.cursor, v.top = q, 0, 0
		m.loadChatList()
	}
	if v.finding {
		switch key {
		case "esc":
			v.finding = false
			find("")
		case "enter":
			v.finding = false
		case "down":
			v.cursor = min(v.cursor+1, last)
		case "up":
			v.cursor = max(0, v.cursor-1)
		case "backspace", "ctrl+h":
			_, n := utf8.DecodeLastRuneInString(v.query)
			find(v.query[:len(v.query)-n])
		case "ctrl+u", "ctrl+w":
			find("")
		default:
			if t := typed(msg); t != "" && utf8.RuneCountInString(v.query+t) <= pickerQueryMax {
				find(v.query + t)
			}
		}
		return nil
	}
	switch key {
	case "?":
		m.openHelpOver(overlayChatList)
		return nil
	case "esc":
		if v.query != "" {
			find("")
			return nil
		}
		m.closeChatList()
		return nil
	case "q":
		m.closeChatList()
		return nil
	case "j", "down":
		v.cursor = min(v.cursor+1, last)
		return nil
	case "k", "up":
		v.cursor = max(0, v.cursor-1)
		return nil
	case "g", "home":
		v.cursor = 0
		return nil
	case "G", "end":
		v.cursor = last
		return nil
	case "enter":
		if a, ok := v.row(v.cursor); ok {
			return m.openChatRow(a)
		}
		return nil
	}
	switch m.commandFor(screenChatList, key) {
	case cmdFind:
		v.finding = true
	case cmdOtherTab:
		m.turnChatList()
	case cmdDiscard:
		if a, ok := v.row(v.cursor); ok {
			return m.dropChatRow(a)
		}
	default:
		if s := m.movedScreenKey(screenChatList, key); s != "" {
			m.status = s
		} else if d, ok := pageDelta(key, max(1, m.overlayHeight()/4), max(1, m.overlayHeight()/2)); ok {
			v.cursor = clamp(v.cursor+d, 0, last)
		}
	}
	return nil
}

// turnChatList is tab: this target's conversations, or all of them.
func (m *Model) turnChatList() {
	if v := &m.chatList; v.target != "" {
		v.all = !v.all
		v.cursor, v.top = 0, 0
		m.loadChatList()
	}
}

// askDeleteChat asks before deleting conversation c.
func (m *Model) askDeleteChat(c readmodel.AgentChatSummary) {
	l, cut := m.lang, confirmWidth-8
	m.waiting.ask = &waitAsk{title: tChatsAsk.In(l), lines: []string{
		ansi.Truncate(tChatsAskWhat.N(l, c.Turns, one(chatName(c)), c.Turns), cut, "…"),
		m.st.dim.Render(ansi.Truncate(oneline.String(c.LastQuestion), cut, "…")), "",
		m.st.errorText.Render(tChatsNoWay.In(l)),
	}, do: func(m *Model) tea.Cmd { return m.deleteChat(c.ID) }}
}

// chatListVerbsFooter are the keys of the list in verbs (board 7-5).
func (m *Model) chatListVerbsFooter() [][2]string {
	l, v := m.lang, &m.chatList
	if v.finding {
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, {"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	var out [][2]string
	if a, ok := v.row(v.cursor); ok {
		drop := tFootDelete
		switch {
		case a.req.ID == "" || a.req.State == agentwatch.Answered && a.chat.ID != "":
		case a.req.State.Open():
			drop = tFootCancelAsk
		default:
			drop = tFootOffList
		}
		out = append(out, [2]string{"enter", tFootOpenProject.In(l)}, [2]string{"/", tFootFind.In(l)}, [2]string{"d", drop.In(l)})
	}
	if v.target != "" {
		label := tFootAllChats
		if v.all {
			label = tFootThisChat
		}
		out = append(out, [2]string{"tab", label.In(l)})
	}
	return append(out, [2]string{"esc", tFootClose.In(l)}, [2]string{"?", tFootHelp.In(l)})
}

// --- drawing ---

// chatColumns are the widths of the table's columns in w (board 7-5: 14, 30, 14, 8 and 34 of
// a hundred), what a time (or state wide columns) and a scope need at least.
func chatColumns(l i18n.Lang, w, state int) [5]int {
	scope := 0
	for _, t := range []i18n.Text{tChatsTask, tChatsTree, tChatsProject} {
		scope = max(scope, ansi.StringWidth(t.In(l)))
	}
	when := max(w*14/100, ansi.StringWidth(tYesterdayAt.F(l, "15:04"))+2, 13, state+2)
	scope = max(w*14/100, scope+2)
	turns := max(w*8/100, ansi.StringWidth(tChatsTurns.In(l))+2)
	least := 16
	if state > 0 { // (the names are what tells the requests apart)
		least = 40
	}
	if w-when-scope-turns < least { // (too narrow for all: whose it is and what was asked)
		scope, turns = 0, 0
	}
	rest := max(8, w-when-scope-turns)
	name := rest * 30 / 64
	return [5]int{when, name, scope, turns, rest - name}
}

// chatTableLine is cells in columns widths wide, each cut before the next.
func chatTableLine(cells [5]string, widths [5]int) string {
	var b strings.Builder
	for i, c := range cells {
		if widths[i] == 0 {
			continue
		}
		room := widths[i] - 2
		if i == len(cells)-1 {
			room = widths[i]
		}
		b.WriteString(padRight(ansi.Truncate(c, max(1, room), "…"), widths[i]))
	}
	return b.String()
}

func (m *Model) renderChatListVerbs(w, h int) string {
	inner, l, v := max(10, w-4), m.lang, &m.chatList
	names, on := []string{tTalkTabAll.F(l, v.nAll)}, 0
	if v.target != "" {
		names = []string{tTalkTabThis.F(l, v.nTarget), names[0]}
		if v.all {
			on = 1
		}
	}
	tabs := m.tabLine(names, on, nil, false)
	if v.finding || v.query != "" {
		tabs += "   / " + v.query
		if v.finding {
			tabs += "▏"
		}
	}
	lines := []string{tabs, ""}
	if v.err != nil {
		lines = append(lines, m.wrapped(m.st.errorText, tChatListError.F(l, errText(l, v.err)), inner)...)
	}
	if h-2-len(lines)-2 >= 4 { // (too low: the rows)
		lines = append(lines, m.watchLine(inner), "")
	}
	note := m.wrapped(m.st.dim, tChatsHere.In(l), inner)
	room := h - 2 - len(lines) - len(note) - 1
	if room < 4 {
		note, room = nil, h-2-len(lines)
	}
	state := 0
	for _, a := range v.asks {
		word, _ := m.askState(a.req)
		state = max(state, ansi.StringWidth(word))
	}
	widths := chatColumns(l, inner, state)
	var body []string
	switch {
	case v.rows() == 0 && v.err != nil:
	case v.rows() == 0 && v.query != "":
		body = append(body, m.st.dim.Render(tChatsNoMatch.In(l)))
	case v.rows() == 0:
		body = append(body, m.st.dim.Render(tChatListEmpty.In(l)))
	default:
		head := chatTableLine([5]string{tChatsWhen.In(l), tChatsWith.In(l), tChatsScope.In(l), tChatsTurns.In(l), tChatsLast.In(l)}, widths)
		body = append(body, m.st.dim.Bold(true).Underline(true).Render(head))
		rows := max(1, (room-1)/2) // (a thin line under each)
		v.top = clamp(clamp(v.top, v.cursor-rows+1, v.cursor), 0, max(0, v.rows()-rows))
		for i := v.top; i < v.rows() && i < v.top+rows; i++ {
			a, _ := v.row(i)
			body = append(body, m.chatTableRow(a, i == v.cursor, widths, inner), m.ruleLine(inner))
		}
		if left := v.rows() - v.top - rows; left > 0 { // (in place of the last thin line)
			body[len(body)-1] = m.st.dim.Render(tMoreMore.F(l, left))
		}
	}
	for len(note) > 0 && len(body) <= room {
		body = append(body, "")
	}
	return m.boxPane(append(append(lines, body...), note...), w, h, true)
}

// watchLine is who watches, as many as fit in w: here (and in the window of @) their names,
// lanes and since when are seen.
func (m *Model) watchLine(w int) string {
	l, here := m.lang, m.agents.now.Here()
	if len(here) == 0 {
		return m.st.dim.Render(ansi.Truncate(tAskNoWatcher.In(l), w, "…"))
	}
	line := tChatsWatching.In(l)
	for i, x := range here {
		name, since := m.watcherWords(x)
		sep, more := "    ", ""
		if i == 0 {
			sep = "  "
		}
		if left := len(here) - i - 1; left > 0 {
			more = "  " + tAskToMore.F(l, left)
		}
		next := line + sep + markWatch + " " + name + "  " + since
		if i > 0 && ansi.StringWidth(next+more) > w {
			line += "  " + tAskToMore.F(l, len(here)-i)
			break
		}
		line = next
	}
	return m.st.dim.Render(ansi.Truncate(line, w, "…"))
}

// askState is what a request's row says in place of the time, and how it is drawn.
func (m *Model) askState(r agentwatch.Request) (string, lipgloss.Style) {
	l, now := m.lang, m.deps.Now()
	at := r.ClosedAt.In(now.Location())
	closed := at.Format("15:04")
	if at.Format(time.DateOnly) != now.Format(time.DateOnly) {
		closed = at.Format("1/2")
	}
	switch r.State {
	case agentwatch.Answered:
		return tChatsAnswered.F(l, closed), m.st.today
	case agentwatch.Returned:
		return tChatsReturned.F(l, closed), m.st.today
	case agentwatch.Expired:
		return tAskExpired.In(l), m.st.today
	}
	if agentwatch.Lost(m.agents.now.Watcher(r.Watcher), r, m.agents.now.At) {
		return tChatsLost.In(l), m.st.errorText
	}
	if r.State == agentwatch.Taken {
		return tChatsTaken.F(l, askFor(l, now.Sub(r.TakenAt))), m.st.text()
	}
	return tChatsWaiting.F(l, askFor(l, now.Sub(r.AskedAt))), m.st.text()
}

// askFor is d in its largest unit: how long a request has been waited for.
func askFor(l i18n.Lang, d time.Duration) string {
	switch d = max(0, d); {
	case d < time.Minute:
		return tAskSeconds.F(l, int(d/time.Second))
	case d < time.Hour:
		return tAskMinutes.F(l, int(d/time.Minute))
	}
	return tAskHours.F(l, int(d/time.Hour))
}

func (m *Model) chatTableRow(a chatAsk, cursor bool, widths [5]int, inner int) string {
	c := a.summary()
	var when string
	if a.req.ID != "" {
		word, style := m.askState(a.req)
		when = style.Bold(true).Render(word)
	} else {
		when = m.st.text().Bold(true).Render(dayTime(m.lang, c.UpdatedAt, m.deps.Now()))
	}
	if m.noColor {
		bar := "  "
		if cursor {
			bar = selectedBar + " "
		}
		widths[1] -= 2
		return bar + chatTableLine([5]string{when, one(chatName(c)), chatScopeName(m.lang, c), strconv.Itoa(c.Turns), oneline.String(c.LastQuestion)}, widths)
	}
	line := chatTableLine([5]string{when, one(chatName(c)), chatScopeName(m.lang, c), strconv.Itoa(c.Turns), oneline.String(c.LastQuestion)}, widths)
	if !cursor {
		return line
	}
	return onBackground(padRight(line, inner), m.st.itemSelBg)
}
