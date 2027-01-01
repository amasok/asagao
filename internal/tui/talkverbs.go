package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The conversation with the agent (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs
// design-5.md 2 章, board 7-2): its turns on the left, the answer of the one open on the
// right with how many proposals it has. A narrow terminal has them in one column. The
// waiting screen, the limits and what is done are those of ask.go.

const (
	talkTurnsWidth = 32  // the pane of the turns
	talkWide       = 100 // the least width the two panes are side by side at
)

// chatScreen reports whether one of the agent's screens is shown: the conversation,
// its proposals or the list. A question asked there is waiting.ask, as over what waits.
func (m *Model) chatScreen() bool {
	return m.showing(overlayAsk) || m.showing(overlayProposals) || m.showing(overlayChatList)
}

// countChats counts the conversations for the tabs over the turns.
func (m *Model) countChats() {
	v := &m.askView
	v.nTarget, v.nAll = 0, 0
	all, err := m.deps.App.AgentChats(m.deps.Now).List(m.ctx, readmodel.AgentChatFilter{})
	if err != nil { // (the numbers only: the conversation is shown all the same)
		return
	}
	g := v.target.gid()
	asks, all := chatAsks(m.agents.now.Requests, all) // (as the list counts its rows)
	v.nAll = len(asks) + len(all)
	for _, a := range asks {
		if a.req.TargetGID == g {
			v.nTarget++
		}
	}
	for _, c := range all {
		if c.TargetGID == g {
			v.nTarget++
		}
	}
}

// handleTalkKey takes the conversation's keys that are not of its phase (handleAskKey).
func (m *Model) handleTalkKey(key string) (tea.Cmd, bool) {
	v := &m.askView
	switch key {
	case "space": // (the other operations are about what is behind it)
		if tn := v.openTurn(); tn != nil && tn.notKept != nil {
			m.status = tTalkUnkept.In(m.lang)
			return nil, true
		}
		m.closeAsk()
		return m.openMore(), true
	case "?":
		m.openHelpOver(overlayAsk)
		return nil, true
	}
	switch m.commandFor(screenAsk, key) {
	case cmdOut:
		tn := v.openTurn()
		if tn == nil || tn.err != nil || strings.TrimSpace(tn.answer) == "" {
			m.status = tTalkEmpty.In(m.lang)
			return nil, true
		}
		text := agentchat.WithoutBlock(tn.answer) // (as it is shown)
		if strings.TrimSpace(text) == "" {
			text = tn.answer
		}
		return m.copyOut(termsafe.String(text), tTalkCopied.F(m.lang, tn.seq)), true
	case cmdPutLocal:
		if !v.target.ofTask() {
			m.status = tTalkNoThread.In(m.lang)
			return nil, true
		}
	}
	if s := m.movedScreenKey(screenAsk, key); s != "" {
		m.status = s
		return nil, true
	}
	return nil, false
}

// askAgain is @ on the conversation's screen: the window, going on with it unless another
// row is chosen; the question that could not be asked is typed again.
func (m *Model) askAgain() tea.Cmd {
	v := &m.askView
	t := v.target
	t.chat = v.chatID
	value := v.draft
	v.draft = ""
	if tn := v.openTurn(); tn != nil && tn.err != nil && tn == &v.turns[len(v.turns)-1] {
		value = tn.question
	}
	return m.openAskWindow(t, value)
}

// talkFooter are the keys of the conversation's screen (board 7-2).
func (m *Model) talkFooter() [][2]string {
	l, v := m.lang, &m.askView
	var out [][2]string
	pick := m.askCanPick()
	if pick {
		out = append(out, [2]string{"enter", tFootProposals.In(l)})
	}
	tn := v.openTurn()
	ask := tFootAskOn
	switch {
	case tn != nil && tn.err != nil:
		ask = tFootAskAgain
	case v.full() || v.chatID == "":
		ask = tFootNewAsk
	}
	out = append(out, [2]string{"@", ask.In(l)})
	if len(v.turns) > 1 {
		out = append(out, [2]string{"[ ]", tFootTurns.In(l)})
	}
	if tn != nil && tn.err == nil {
		out = append(out, [2]string{"o", tFootCopyAnswer.In(l)})
	}
	out = append(out, [2]string{"tab", tFootAllChats.In(l)})
	if !pick && m.askCanPlace() {
		out = append(out, [2]string{"m", tFootPutLocal.In(l)})
	}
	return append(out, [2]string{"?", tFootHelp.In(l)})
}

// --- drawing ---

// chatHeadName is the header's name of the agent's screens ("": none is shown).
func (m *Model) chatHeadName() string {
	l := m.lang
	head := func(name, more string) string { return m.st.paneTitle.Render(name) + "  " + m.st.dim.Render(more) }
	switch {
	case m.showing(overlayAsk):
		return head(tTalkTitle.In(l), one(m.askView.target.name()))
	case m.showing(overlayChatList):
		return head(tTalkTitle.In(l), tTalkTabAll.F(l, m.chatList.nAll))
	case m.showing(overlayProposals):
		n, turn := len(m.proposals.tp.Items), m.proposals.tp.Turn
		return head(tPropHead.In(l), tPropFrom.N(l, n, turn, n))
	}
	return ""
}

// renderTalk draws the conversation in w×h.
func (m *Model) renderTalk(w, h int) string {
	if w < talkWide {
		return m.renderTalkNarrow(w, h)
	}
	v := &m.askView
	right := w - talkTurnsWidth
	inner := max(10, right-4)
	title := ""
	var lines []string
	if v.stale {
		lines = append(lines, m.wrapped(m.st.today, tAskStale.In(m.lang), inner)...)
	}
	if tn := v.openTurn(); tn != nil {
		title = oneline.String(tn.question)
		lines = append(lines, m.talkAnswer(tn, inner)...)
	}
	if v.full() {
		lines = append(lines, "", m.st.today.Render(tTalkFull.F(m.lang, readmodel.MaxAgentChatTurns)))
	}
	v.jump = false
	return lipgloss.JoinHorizontal(lipgloss.Top, m.renderTurns(talkTurnsWidth, h),
		m.titledPane(title, "", "", m.overProposals(lines, inner, h-3), right, h, true))
}

// overProposals are lines, scrolled to the room of h lines, with the frame that says how
// many proposals the open turn has at the bottom.
func (m *Model) overProposals(lines []string, inner, h int) []string {
	v := &m.askView
	var foot []string
	if m.askCanPick() {
		foot = append([]string{""}, strings.Split(m.box("", "", []string{m.talkProposals(v.openTurn())}, inner, 0, m.st.lineFocus), "\n")...)
	}
	if h-len(foot) < 3 { // (too low for both: the footer has the key)
		foot = nil
	}
	room := max(1, h-len(foot))
	lines, v.offset = m.scrolled(lines, v.offset, -1, room)
	if len(foot) == 0 {
		return lines
	}
	for len(lines) < room {
		lines = append(lines, "")
	}
	return append(lines, foot...)
}

// talkProposals says how many proposals tn has, and of what kinds.
func (m *Model) talkProposals(tn *askTurn) string {
	l := m.lang
	p := agentchat.Parse(tn.answer)
	subs, memos := 0, 0
	for _, x := range p.Proposals {
		if x.Kind == agentchat.KindMemo {
			memos++
		} else {
			subs++
		}
	}
	var kinds []string
	if subs > 0 {
		kinds = append(kinds, tTalkSubtasks.F(l, subs))
	}
	if memos > 0 {
		kinds = append(kinds, tTalkMemos.F(l, memos))
	}
	if p.Source == agentchat.SourceList {
		kinds = append(kinds, tTalkFromList.In(l))
	}
	n := len(p.Proposals)
	return m.st.who.Render("◆ "+tTalkProposals.N(l, n, n)) + "  " + strings.Join(kinds, tSideSep.In(l)) + "    " +
		m.st.keyCap.Render("enter") + " " + tFootChoose.In(l)
}

// talkAnswer is the answer of turn tn (or why it has none), w wide.
func (m *Model) talkAnswer(tn *askTurn, w int) []string {
	l := m.lang
	var out []string
	if tn.err != nil {
		for _, s := range strings.Split(errText(l, tn.err), "\n") { // (with the end of the standard error)
			for _, x := range wrapLines(s, w) {
				out = append(out, m.st.errorText.Render(x))
			}
		}
		return out
	}
	var command []string
	if id := m.askView.chatID; id != "" && tn.notKept == nil {
		command = []string{"asagao chat show", id}
	}
	out = strings.Split(strings.TrimRight(m.markdown(agentchat.WithoutBlock(tn.answer), w, command...), "\n "), "\n")
	if tn.truncated {
		out = append(out, m.st.today.Render(tAskTruncated.F(l, agentask.MaxAnswer>>10)))
	}
	if tn.notKept != nil {
		out = append(out, m.st.today.Render(tAskTurnNotKept.In(l)))
	}
	out = append(out, "")
	return append(out, m.wrapped(m.st.dim, tTalkCheck.In(l), w)...)
}

func (m *Model) talkTabs() string {
	v := &m.askView
	return m.tabLine([]string{tTalkTabThis.F(m.lang, v.nTarget), tTalkTabAll.F(m.lang, v.nAll)}, 0, nil, false)
}

// turnWhen is when turn tn was asked, "" when it is not kept.
func (m *Model) turnWhen(tn *askTurn) string {
	switch {
	case tn.err != nil:
		return tTalkTurnNow.In(m.lang)
	case tn.at == "":
		return ""
	}
	return deskActivityTime(m.lang, tn.at, m.deps.Now())
}

// turnMeta is who answered turn tn, and how long it took.
func (m *Model) turnMeta(tn *askTurn) string {
	if tn.err != nil {
		return m.agentName()
	}
	return m.turnAgent(tn) + tSideSep.In(m.lang) + askDuration(m.lang, tn.took)
}

// renderTurns is the pane of the turns.
func (m *Model) renderTurns(w, h int) string {
	v, l, inner := &m.askView, m.lang, max(1, w-4)
	var rows []string
	from, to := 0, 0
	for i := range v.turns {
		tn := &v.turns[i]
		if i > 0 {
			rows = append(rows, "")
		}
		head, q := tTalkTurn.F(l, tn.seq), oneline.String(tn.question)
		when := m.turnWhen(tn)
		if i != v.open {
			for _, s := range []string{m.st.dim.Render(head + "  " + when), q} {
				if m.noColor {
					s = "  " + s
				}
				rows = append(rows, ansi.Truncate(s, inner, "…"))
			}
			continue
		}
		from = len(rows)
		for _, s := range []string{m.st.text().Bold(true).Render(head + "  " + when), q, m.st.dim.Render(m.turnMeta(tn))} {
			if m.noColor {
				rows = append(rows, ansi.Truncate(selectedBar+" "+s, inner, "…"))
				continue
			}
			rows = append(rows, onBackground(padRight(ansi.Truncate(s, inner, "…"), inner), m.st.itemBlurBg))
		}
		to = len(rows) - 1
	}
	foot := m.wrapped(m.st.dim, tTalkGoes.In(l), inner)
	room := h - 2 - 2 - len(foot) // (the tabs and the blank below them)
	if room < 3 {
		foot, room = nil, max(1, h-4)
	}
	top := 0
	if len(rows) > room { // (all the lines of the open one are seen)
		top = clamp(from-1, to-(room-2), from)
	}
	rows, _ = m.scrolled(rows, top, -1, room)
	for len(foot) > 0 && len(rows) < room {
		rows = append(rows, "")
	}
	return m.boxPane(append(append([]string{m.talkTabs(), ""}, rows...), foot...), w, h, false)
}

// renderTalkNarrow draws the turns in one column: the open one with its answer, the others
// a line each.
func (m *Model) renderTalkNarrow(w, h int) string {
	v, l, inner := &m.askView, m.lang, max(10, w-4)
	tabs, room := []string{m.talkTabs(), ""}, h-2 // (they stay while the rest scrolls)
	if room < 8 {
		tabs = nil
	}
	var lines []string
	if v.stale {
		lines = append(lines, m.wrapped(m.st.today, tAskStale.In(l), inner)...)
	}
	head := 0
	for i := range v.turns {
		tn := &v.turns[i]
		q := oneline.String(tn.question)
		if i != v.open {
			size := tAskFailedShort.In(l)
			if tn.err == nil {
				size = tAskAnswerSize.F(l, askSize(len(tn.answer)))
			}
			lines = append(lines, m.st.dim.Render(ansi.Truncate(tAskTurnFolded.F(l, tn.seq, q, size), inner, "…")))
			continue
		}
		head = len(lines)
		say := []string{tTalkTurn.F(l, tn.seq)}
		if when := m.turnWhen(tn); when != "" {
			say = append(say, when)
		}
		lines = append(lines, m.st.dim.Render(ansi.Truncate(strings.Join(append(say, m.turnMeta(tn)), tSideSep.In(l)), inner, "…")))
		lines = append(lines, m.wrapped(m.st.paneTitle.Bold(true), q, inner)...)
		lines = append(append(append(lines, ""), m.talkAnswer(tn, inner)...), "")
	}
	if v.full() {
		lines = append(lines, m.wrapped(m.st.today, tTalkFull.F(l, readmodel.MaxAgentChatTurns), inner)...)
	}
	if v.jump {
		v.offset, v.jump = 0, false
		if v.open > 0 {
			v.offset = max(0, head-1)
		}
	}
	return m.boxPane(append(tabs, m.overProposals(lines, inner, room-len(tabs))...), w, h, true)
}
