package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/ui/format"
)

// Asking an agent that watches (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-tui.md,
// design-tui-answer.md 4 章), in verbs only: whom the window of @ (askverbs.go) asks, the
// request made for it, the screen that waits for its answer and may be closed meanwhile,
// and what the header and the footer tell of the requests that ended. What the agents and
// the requests are is read with the desk's tick. A watcher's id is never drawn, nor put in
// a chooser: its name, lane and folder are only what the agent says they are.

// agentsState is what was last read of the watchers and the requests.
type agentsState struct {
	now app.AgentsNow
	// seq numbers the reads; what one older than shown read is dropped.
	seq, shown int
	// mine are the requests made here whose end was not told yet; last is the watcher asked
	// last.
	mine map[string]bool
	last string
	// closed is what the footer says since the waiting screen was closed: how a request
	// ended may take its place.
	closed string
}

// askTo is whom a question goes to.
type askTo struct {
	to agentwatch.To
	w  agentwatch.Watcher // of agentwatch.ToWatcher
}

type (
	// agentsReadMsg is a read of the watchers and the requests; needsOK (read while the
	// window of @ is open) is whether the agents' writes to Asana wait for approval.
	agentsReadMsg struct {
		seq     int
		now     app.AgentsNow
		window  bool
		needsOK bool
		err     error
	}
	// requestMadeMsg is the request made for question seq, or why it was not.
	requestMadeMsg struct {
		seq int
		req agentwatch.Request
		err error
	}
)

func (m *Model) agentRequests() *app.AgentRequests { return m.deps.App.AgentRequests(m.deps.Now) }

// readAgents reads the watchers and the requests (verbs: classic shows none of them).
func (m *Model) readAgents() tea.Cmd {
	if !m.verbs() || m.deps.App == nil {
		return nil
	}
	m.agents.seq++
	seq, reqs, window, uc := m.agents.seq, m.agentRequests(), m.askWin != nil, m.deps.App
	return func() tea.Msg {
		msg := agentsReadMsg{seq: seq, window: window}
		msg.now, msg.err = reqs.Now(m.ctx)
		if window {
			msg.needsOK, _ = uc.ApprovalRequired() // (true with an error)
		}
		return msg
	}
}

// readAgentsAnew is readAgents after a change made here: what was being read is dropped.
func (m *Model) readAgentsAnew() tea.Cmd {
	cmd := m.readAgents()
	m.agents.shown = m.agents.seq
	return cmd
}

// readAgentsNow reads them at once, for a window about to open or a choice just made. What
// was read last stays when it fails.
func (m *Model) readAgentsNow() {
	now, err := m.agentRequests().Now(m.ctx)
	if err != nil {
		return
	}
	m.agents.seq++
	m.agents.now, m.agents.shown = now, m.agents.seq
}

func (m *Model) onAgents(msg agentsReadMsg) tea.Cmd {
	if msg.err != nil || msg.seq < m.agents.shown {
		return nil // (read again at the next tick)
	}
	changed := !slices.EqualFunc(m.agents.now.Requests, msg.now.Requests, func(a, b agentwatch.Request) bool {
		return a.ID == b.ID && a.State == b.State && unseenEnd(a) == unseenEnd(b)
	})
	m.agents.now, m.agents.shown = msg.now, msg.seq
	if w := m.askWin; w != nil && msg.window {
		w.needsOK = msg.needsOK
		w.cursor = clamp(w.cursor, 0, len(m.askRows())-1)
	}
	if changed && (m.showing(overlayChatList) || m.showing(overlayHelp) && m.helpFrom == overlayChatList) {
		m.refreshChatList()
	}
	cmd := m.followRequest()
	m.tellRequestEnd()
	return cmd
}

// --- the header ---

// agentsHead are the header's words about the watchers and the requests that ended unseen,
// the most first, for as many as there is room for; short is without the word.
func (m *Model) agentsHead(short bool) []string {
	l := m.lang
	unseen := 0
	for _, r := range m.agents.now.Requests {
		if unseenEnd(r) {
			unseen++
		}
	}
	watch, answers := "", ""
	if n := len(m.agents.now.Here()); n > 0 {
		say := tHeadWatching
		if short {
			say = tHeadWatchingShort
		}
		watch = m.st.dim.Render(say.F(l, markWatch, n)) + "  "
	}
	if unseen > 0 {
		answers = m.chip(tHeadAnswers.F(l, unseen), chipAsk) + "  "
	}
	switch {
	case watch != "" && answers != "":
		return []string{answers + watch, answers}
	case watch+answers != "":
		return []string{watch + answers}
	}
	return nil
}

// unseenEnd reports whether r ended without the user, who has not seen how.
func unseenEnd(r agentwatch.Request) bool {
	return !r.State.Open() && r.State != agentwatch.Cancelled && r.SeenAt.IsZero()
}

// --- whom the window asks ---

// noAgent reports whether there is no command of [agent].
func (m *Model) noAgent() bool {
	_, err := m.agentAsker()
	return err != nil
}

// asking is what the question of the window is about, for whom it goes to.
func (m *Model) asking() agentwatch.Asking {
	w := m.askWin
	a := agentwatch.Asking{Lane: m.deps.Lane, Projects: m.askedProjects(), Last: m.agents.last, HasAgent: !m.noAgent()}
	if m.askRows()[w.cursor].key == askGoOnKey {
		if ch := m.askLast(); len(ch.TurnList) > 0 {
			a.Previous = agentwatch.PreviousOf(m.agents.now.Requests, ch.ID, ch.TurnList[len(ch.TurnList)-1].Seq)
		}
	}
	return a
}

// askedProjects are the projects of what the window is about, read once for each scope.
func (m *Model) askedProjects() []string {
	w := m.askWin
	t := w.target
	if out, ok := w.projects[t.scope]; ok {
		return out
	}
	about := []string{t.task}
	switch t.scope {
	case app.AskScopeProject:
		w.projects[t.scope] = []string{t.project}
		return w.projects[t.scope]
	case app.AskScopeMarked:
		about = t.marked
	}
	var out []string
	for _, g := range about {
		r, err := m.deps.App.Query().ReadTask(m.ctx, g)
		if err != nil || r.Task == nil {
			continue
		}
		for _, ms := range r.Task.Memberships {
			if ms.ProjectGID != "" && !slices.Contains(out, ms.ProjectGID) {
				out = append(out, ms.ProjectGID)
			}
		}
	}
	w.projects[t.scope] = out
	return out
}

// settleAskTo decides whom the window asks, unless the user chose. It is done when the
// window opens and when its scope or its row changes, never by itself in between: enter
// asks who is shown.
func (m *Model) settleAskTo() {
	w := m.askWin
	if w.chosen || m.askRows()[w.cursor].key == askToKey {
		return
	}
	w.to.to, w.to.w = agentwatch.Default(m.agents.now.Watchers, m.asking(), m.agents.now.At)
}

// watcherWords are watcher w's mark, name and lane, and since when it watches ("": busy
// says so instead), cut so that they always fit the window's row.
func (m *Model) watcherWords(w agentwatch.Watcher) (string, string) {
	return watcherLabel(w.By, w.Lane), m.watcherSince(w)
}

const (
	watcherNameWidth = 24
	watcherLaneWidth = 12
)

// watcherLabel is who a watcher says it is, on one line and cut.
func watcherLabel(by, lane string) string {
	s := watcherName(by)
	if lane = one(desk.OneLine(lane)); lane != "" {
		s += "  " + ansi.Truncate(lane, watcherLaneWidth, "…")
	}
	return s
}

func watcherName(by string) string {
	return ansi.Truncate(one(format.WatcherName(by)), watcherNameWidth, "…")
}

// watcherSince is since when w watches, that it is busy, or that it is gone.
func (m *Model) watcherSince(w agentwatch.Watcher) string {
	l, now := m.lang, m.agents.now.At
	switch agentwatch.StateOf(w, now) {
	case agentwatch.Gone:
		return tWatchGone.In(l)
	case agentwatch.Busy:
		return tWatchBusy.In(l)
	}
	switch d := max(0, now.Sub(w.Since)); {
	case d < time.Minute:
		return tWatchSinceSec.F(l, int(d.Seconds()))
	case d < time.Hour:
		return tWatchSinceMin.F(l, int(d.Minutes()))
	case d < 24*time.Hour:
		return tWatchSinceHour.F(l, int(d.Hours()))
	default:
		return tWatchSinceDay.F(l, int(d.Hours()/24))
	}
}

// askToRow is the window's row t, whom it asks; ok is false when there is no watcher, and
// the window is as without them.
func (m *Model) askToRow() (askRow, bool) {
	w, l := m.askWin, m.lang
	here := m.agents.now.Here()
	if len(here) == 0 && (w.to.to == agentwatch.ToAgent || w.to.to == agentwatch.ToNobody) {
		return askRow{}, false
	}
	others := 0
	for _, x := range here {
		if x.Takes && (w.to.to != agentwatch.ToWatcher || x.ID != w.to.w.ID) {
			others++
		}
	}
	value := tAskToNone.In(l)
	switch w.to.to {
	case agentwatch.ToWatcher:
		who := m.agents.now.Watcher(w.to.w.ID)
		if who.ID == "" { // (its row was deleted)
			value = watcherLabel(w.to.w.By, w.to.w.Lane) + "  " + tWatchGone.In(l)
			break
		}
		name, since := m.watcherWords(who)
		value = name + "  " + since
		if agentwatch.StateOf(who, m.agents.now.At) != agentwatch.Gone {
			value = markWatch + " " + value
		}
	case agentwatch.ToAgent:
		value = ansi.Truncate(m.agentName(), watcherNameWidth, "…")
	}
	if others > 0 {
		value += "  " + tAskToMore.F(l, others)
	}
	return askRow{key: askToKey, label: tAskTo.In(l), value: value}, true
}

// askToLines say under the window what whom it asks does with Asana.
func (m *Model) askToLines(w int) []string {
	l, win := m.lang, m.askWin
	switch win.to.to {
	case agentwatch.ToAgent:
		out := m.wrapped(m.st.dim, tAskWinGoes.F(l, m.agentName()), w)
		if len(m.agents.now.Here()) == 0 {
			out = append(out, m.wrapped(m.st.dim, tAskNoWatcher.In(l), w)...)
		}
		return out
	case agentwatch.ToWatcher:
		if win.needsOK {
			return m.wrapped(m.st.dim, tAskToolsApproval.In(l), w)
		}
		return m.wrapped(m.st.today, tAskToolsFree.In(l), w)
	}
	return m.wrapped(m.st.today, tAskToChoose.In(l), w)
}

// openAskTo opens the chooser of whom the window asks. Its rows stay as they are while it
// is open; the items carry their place in w.choices, not the watchers' ids.
func (m *Model) openAskTo() tea.Cmd {
	m.readAgentsNow()
	w, l, now := m.askWin, m.lang, m.agents.now.At
	a := m.asking()
	ws := agentwatch.Candidates(m.agents.now.Watchers, a, now)
	rest := m.agents.now.Here()
	for _, fits := range [][]agentwatch.Fit{{agentwatch.Fits}, {agentwatch.LongBusy}, {agentwatch.OtherLane, agentwatch.OtherProject}, {agentwatch.NoTakes}} {
		for _, x := range rest {
			if slices.Contains(fits, agentwatch.FitOf(x, a, now)) && !slices.ContainsFunc(ws, func(y agentwatch.Watcher) bool { return y.ID == x.ID }) {
				ws = append(ws, x)
			}
		}
	}
	w.choices = nil
	p := &picker{kind: pickAskTo, title: tAskTo.In(l), foot: tAskToSaid.In(l)}
	var rows [][3]string
	for _, x := range ws {
		hint, off := m.watcherSince(x), false
		why := ""
		switch agentwatch.FitOf(x, a, now) {
		case agentwatch.OtherLane:
			why = tAskToLane.In(l)
		case agentwatch.OtherProject:
			why = tAskToProject.In(l)
		case agentwatch.NoTakes:
			hint, off = tAskToNoTakes.In(l), true
			if x.ReadOnly {
				hint = tAskToReadOnly.In(l)
			}
		}
		if why != "" {
			hint += tSideSep.In(l) + why
		}
		if w.to.to == agentwatch.ToWatcher && x.ID == w.to.w.ID {
			p.cursor = len(p.items)
		}
		rows = append(rows, [3]string{one(format.WatcherName(x.By)), one(desk.OneLine(x.Lane)), one(desk.OneLine(x.Folder))})
		p.items = append(p.items, pickerItem{value: strconv.Itoa(len(w.choices)), hint: hint, disabled: off})
		w.choices = append(w.choices, askTo{agentwatch.ToWatcher, x})
	}
	hints := 0
	for _, it := range p.items {
		hints = max(hints, ansi.StringWidth(it.hint))
	}
	labels := columns(rows, m.windowSize(askWinWidth, m.height).w-4-2-2-hints)
	for i := range p.items {
		p.items[i].label = markWatch + " " + labels[i]
	}
	if a.HasAgent {
		if w.to.to == agentwatch.ToAgent {
			p.cursor = len(p.items)
		}
		p.items = append(p.items, pickerItem{label: "  " + m.agentName(), value: strconv.Itoa(len(w.choices)), hint: tAskToAgent.In(l)})
		w.choices = append(w.choices, askTo{to: agentwatch.ToAgent})
	}
	if len(p.items) == 0 {
		m.status = tAskNoWatcher.In(l)
		return nil
	}
	p.cursor = nextChoosable(p.items, p.cursor, 1)
	m.picker = p
	return nil
}

// columns are rows with their cells lined up, two spaces apart, in at most w columns: the
// widest is cut first.
func columns(rows [][3]string, w int) []string {
	var wide [3]int
	for _, r := range rows {
		for i, c := range r {
			wide[i] = max(wide[i], ansi.StringWidth(c))
		}
	}
	for sum := wide[0] + wide[1] + wide[2] + 4; sum > w; sum-- {
		i := 0
		for j := range wide {
			if wide[j] > wide[i] {
				i = j
			}
		}
		if wide[i] <= 4 {
			break
		}
		wide[i]--
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		var cells []string
		for j, c := range r {
			if wide[j] > 0 {
				cells = append(cells, padRight(ansi.Truncate(c, wide[j], "…"), wide[j]))
			}
		}
		out[i] = strings.Join(cells, "  ")
	}
	return out
}

// askToChosen is the choice made in openAskTo's chooser: not one that is gone meanwhile.
func (m *Model) askToChosen(item pickerItem) {
	w := m.askWin
	i, err := strconv.Atoi(item.value)
	if w == nil || err != nil || i < 0 || i >= len(w.choices) {
		return
	}
	to := w.choices[i]
	if to.to == agentwatch.ToWatcher {
		m.readAgentsNow()
		if agentwatch.StateOf(m.agents.now.Watcher(to.w.ID), m.agents.now.At) == agentwatch.Gone {
			m.status = i18n.Message(m.lang, agentwatch.ErrWatcherGone)
			return
		}
	}
	w.to, w.chosen = to, true
	w.cursor = max(0, m.askRowOf(askToKey))
}

func (m *Model) askToOpen() bool {
	return m.askWin != nil && m.picker != nil && m.picker.kind == pickAskTo
}

// askTyped opens the window's question again with value typed, as it was.
func (m *Model) askTyped(t askTarget, value string) tea.Cmd {
	if !m.verbs() || m.askWin == nil {
		return m.openAskPrompt(t, value)
	}
	key := askOwnKey
	if t.chat != "" && m.askRowOf(askGoOnKey) >= 0 {
		key = askGoOnKey
	}
	return m.typeQuestion(key, value)
}

// --- asking ---

// sendAsk asks the question of m.askView once what it is about was fetched: the watcher
// chosen, or the command of [agent].
func (m *Model) sendAsk(fetch []string, stale bool) tea.Cmd {
	if m.askView.to.to == agentwatch.ToWatcher {
		return m.makeRequest(fetch, stale)
	}
	return m.runAsk(fetch, stale)
}

// chatWaits reports whether a request other than replaces, going on with conversation id,
// has not ended.
func (m *Model) chatWaits(id, replaces string) bool {
	m.readAgentsNow()
	return slices.ContainsFunc(m.agents.now.Requests, func(r agentwatch.Request) bool {
		return r.ChatID == id && r.ID != replaces && r.State.Open()
	})
}

// makeRequest fetches the details of the Asana tasks fetch and makes the request. The one
// given up for it, if any, is cancelled with it, and only then.
func (m *Model) makeRequest(fetch []string, stale bool) tea.Cmd {
	v := &m.askView
	ctx, cancel := context.WithCancel(m.ctx)
	v.cancel = cancel
	seq, t, question, to, replaces := v.seq, v.target, v.question, v.to, v.replaces
	syncer, reqs := m.asana(), m.agentRequests()
	return func() tea.Msg {
		defer cancel()
		stale := fetchToAsk(ctx, syncer, fetch) || stale
		if err := ctx.Err(); err != nil {
			return requestMadeMsg{seq: seq, err: err}
		}
		r, _, err := reqs.Create(ctx, app.NewAgentRequest{Watcher: to.w.ID, Scope: t.scope, Task: t.task, Project: t.project, Marked: t.marked,
			TargetName: t.name(), Question: question, Stale: stale, ChatID: t.chat, Replaces: replaces})
		return requestMadeMsg{seq: seq, req: r, err: err}
	}
}

func (m *Model) onRequestMade(msg requestMadeMsg) tea.Cmd {
	v := &m.askView
	if msg.seq != v.seq || !v.waitsForRequest() || v.req.ID != "" {
		// (v.req: the screen that waits for the request before came back)
		if msg.err == nil { // (stopped while it was being made: no one waits for it)
			_ = m.agentRequests().Cancel(m.ctx, msg.req.ID)
		}
		return m.readAgentsAnew()
	}
	v.cancel = nil
	if msg.err != nil {
		return m.requestNotMade(msg.err)
	}
	if v.back != nil && v.back.phase == askWaiting { // (given up, or ended: then it is told)
		v.back = v.back.back
	}
	v.req = msg.req
	if m.agents.mine == nil {
		m.agents.mine = map[string]bool{}
	}
	m.agents.mine[msg.req.ID], m.agents.last = true, msg.req.Watcher
	return m.readAgentsAnew()
}

// requestNotMade goes back to the window with the question typed, saying why; to the answer
// when the request it was to replace has one.
func (m *Model) requestNotMade(err error) tea.Cmd {
	v := &m.askView
	win, question, t, replaces := v.win, v.question, v.target, v.replaces
	m.backFromAsk(true)
	if errors.Is(err, agentwatch.ErrAnsweredBefore) {
		cmd := m.showOldAnswer(replaces, question)
		if m.status == "" {
			m.status = i18n.Message(m.lang, err)
		}
		return cmd
	}
	m.askWin = win
	win.chosen = true // (no other takes its place until the user chooses one)
	m.readAgentsNow()
	win.cursor = clamp(win.cursor, 0, len(m.askRows())-1)
	cmd := m.askTyped(t, question)
	m.status = i18n.Message(m.lang, err)
	return cmd
}

// showOldAnswer shows the answer of request id, which came while another was asked in its
// place. draft, the question not asked, is typed again by the next @ there.
func (m *Model) showOldAnswer(id, draft string) tea.Cmd {
	r, err := m.agentRequests().Get(m.ctx, id)
	if err != nil {
		m.status = i18n.Message(m.lang, err)
		return nil
	}
	cmd := m.showAnswer(r, r.ChatID)
	if draft != r.Question {
		m.askView.draft = draft
	}
	return cmd
}

// backFromAsk leaves the waiting screen: for the conversation it was opened from, with any
// also for the screen that waits for the request before, else for what is behind.
func (m *Model) backFromAsk(any bool) {
	v := &m.askView
	back, seq := v.back, v.seq
	if back == nil || back.phase != askAnswered && !any {
		m.closeAsk()
		return
	}
	m.stopAsk()
	b := *back
	b.seq = seq
	m.askView = b
}

// --- waiting ---

// waitsForRequest reports whether the question's screen is that of a request.
func (v *askScreen) waitsForRequest() bool {
	return v.phase == askWaiting && v.to.to == agentwatch.ToWatcher
}

// requestState is the step of the request the screen waits for, "" before it is made.
func (m *Model) requestState() agentwatch.RequestState {
	if m.askView.req.ID == "" {
		return ""
	}
	return agentwatch.RequestStateOf(m.askView.req, m.deps.Now())
}

// handleAskWaitKey takes the keys of the screen that waits for a request.
func (m *Model) handleAskWaitKey(key string) tea.Cmd {
	v, l := &m.askView, m.lang
	st := m.requestState()
	if st == "" { // (the details are being fetched: there is no request yet)
		if key == "esc" {
			m.backFromAsk(true)
			m.status = tAskStopped.In(l)
		}
		return nil
	}
	var seen tea.Cmd
	if ended := v.req; !st.Open() { // (it may have expired since the last read)
		ended.State = st
		seen = m.seeRequests(ended)
	}
	switch m.commandFor(screenAskWait, key) {
	case "esc", "q":
		m.backFromAsk(false)
		if st.Open() {
			m.status = tAskWaitClosed.F(l, m.chatsKeys())
			m.agents.closed = m.status
		}
	case cmdDiscard:
		if !st.Open() {
			return seen
		}
		if err := m.agentRequests().Cancel(m.ctx, v.req.ID); err != nil {
			m.status = m.notCancelled(err) // (how it ended is shown once it is read)
			return m.readAgentsAnew()
		}
		delete(m.agents.mine, v.req.ID)
		m.backFromAsk(false)
		m.status = tAskWaitCancelled.In(l)
		return m.readAgentsAnew()
	case cmdAskOn:
		replaces := ""
		if st.Open() {
			replaces = v.req.ID
		}
		cmd := m.openAskWindow(v.target, v.question)
		if m.askWin != nil {
			m.askWin.replaces = replaces
		}
		return tea.Batch(seen, cmd)
	case "?":
		m.openHelpOver(overlayAsk)
	}
	return seen
}

// chatsKeys are the keys that list the conversations.
func (m *Model) chatsKeys() string { return m.actionKey("agent_chats") }

// followRequest puts what was just read of the request waited for on its screen, and shows
// the answer in its place once there is one. Nothing moves under a window or the help.
func (m *Model) followRequest() tea.Cmd {
	v := &m.askView
	if !v.waitsForRequest() || v.req.ID == "" || !m.showing(overlayAsk) || m.askWin != nil {
		return nil
	}
	i := slices.IndexFunc(m.agents.now.Requests, func(r agentwatch.Request) bool { return r.ID == v.req.ID })
	if i < 0 { // (another account was logged in to)
		delete(m.agents.mine, v.req.ID)
		m.backFromAsk(false)
		m.status = i18n.Message(m.lang, &agentwatch.Refused{Why: agentwatch.NotFound})
		return nil
	}
	asked := v.target.chat
	v.req = m.agents.now.Requests[i]
	switch v.req.State {
	case agentwatch.Answered:
		return m.showAnswer(v.req, asked)
	case agentwatch.Cancelled:
		delete(m.agents.mine, v.req.ID)
		m.backFromAsk(false)
		m.status = tAskWaitElsewhere.In(m.lang)
	case agentwatch.Returned, agentwatch.Expired:
		return m.seeRequests(v.req)
	}
	return nil
}

// showAnswer shows the turn that answers r, which was asked in conversation asked ("": a new
// one).
func (m *Model) showAnswer(r agentwatch.Request, asked string) tea.Cmd {
	kept := slices.Clone(m.agents.now.Requests) // (openChat sees all the answers of the conversation)
	if i := slices.IndexFunc(kept, func(k agentwatch.Request) bool { return k.ID == r.ID }); i >= 0 {
		kept[i] = r
	} else {
		kept = append(kept, r)
	}
	m.agents.now.Requests = kept
	m.closeAsk()
	cmd := m.openChat(r.ChatID)
	if !m.showing(overlayAsk) { // (deleted meanwhile; said)
		return m.seeRequests(r)
	}
	v := &m.askView
	v.stale = r.Stale
	if i := slices.IndexFunc(v.turns, func(t askTurn) bool { return t.seq == r.TurnSeq }); i >= 0 {
		v.open = i
	}
	if asked != "" && asked != r.ChatID {
		m.status = tAskChatMoved.In(m.lang)
	}
	return cmd
}

// seeChat records that the answers in conversation id were seen.
func (m *Model) seeChat(id string) tea.Cmd {
	var rs []agentwatch.Request
	for _, r := range m.agents.now.Requests {
		if r.State == agentwatch.Answered && r.ChatID == id {
			rs = append(rs, r)
		}
	}
	return m.seeRequests(rs...)
}

// seeRequests records that the user saw how rs ended (not those seen before).
func (m *Model) seeRequests(rs ...agentwatch.Request) tea.Cmd {
	var ids []string
	for _, r := range rs {
		delete(m.agents.mine, r.ID)
		if unseenEnd(r) {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	kept := slices.Clone(m.agents.now.Requests)
	for i := range kept {
		if slices.Contains(ids, kept[i].ID) {
			kept[i].SeenAt = m.deps.Now()
		}
	}
	m.agents.now.Requests = kept
	reqs, read := m.agentRequests(), m.readAgentsAnew()
	return func() tea.Msg {
		for _, id := range ids {
			_ = reqs.See(m.ctx, id) // (seen again the next time)
		}
		return read()
	}
}

// occupied reports whether something is typed, moved or asked about now, which the footer is
// for. Unlike composing, a conversation that is read and marks do not count.
func (m *Model) occupied() bool {
	switch {
	case m.prompt.mode != promptNone, m.search.active, m.askWin != nil, m.editorOpen, m.sendAfterEdit != nil,
		m.showing(overlayChatList) && (m.chatList.finding || m.chatList.confirm), m.showing(overlayMenu) && m.win.search.typing:
		return true
	case m.secMove != nil, m.taskMove != nil:
		return true
	case m.waiting.ask != nil, m.waiting.edit != nil, m.picker != nil, m.bulkAsk != nil, m.act != nil, m.wk != nil,
		m.arrive.askFor != nil, m.keysWin, m.apv.ask != nil, m.apv.asking, m.showing(overlayProposals) && m.proposals.confirm:
		return true
	}
	v := m.apv.screen
	return v != nil && m.showing(overlayWaiting) &&
		(v.approving || v.ask != "" || v.edit != nil || v.exclude != nil || v.excludeAll || v.busy)
}

// notCancelled says why a request was not cancelled: it ended before, or err.
func (m *Model) notCancelled(err error) string {
	if agentwatch.WhyOf(err) != "" { // (its text is for the agent)
		return tAskEndedBefore.In(m.lang)
	}
	return i18n.Message(m.lang, err)
}

// tellRequestEnd tells in the footer, for a few seconds, how a request made here ended
// while its screen was closed; one at a time, and once nothing else is said or typed.
func (m *Model) tellRequestEnd() {
	free := m.status == "" || m.status == m.agents.closed
	if !free || m.occupied() {
		return
	}
	for _, r := range m.agents.now.Requests {
		if !m.agents.mine[r.ID] || r.State.Open() || m.showing(overlayAsk) && m.askView.waitsForRequest() && m.askView.req.ID == r.ID {
			continue
		}
		delete(m.agents.mine, r.ID)
		if !unseenEnd(r) {
			continue
		}
		say := tAskToldAnswer
		switch r.State {
		case agentwatch.Returned:
			say = tAskToldReturned
		case agentwatch.Expired:
			say = tAskToldExpired
		}
		name := ansi.Truncate(one(desk.OneLine(r.TargetName)), 30, "…")
		text := say.F(m.lang, watcherName(r.WatcherBy), name, m.chatsKeys())
		if r.State == agentwatch.Returned && r.TakenAt.IsZero() { // (asagao gave it back, not the agent)
			text = tAskToldNotGiven.F(m.lang, name, m.chatsKeys())
		}
		m.status, m.desk.notice, m.desk.noticeUntil = text, text, m.deps.Now().Add(deskNoticeFor)
		return
	}
}

func (m *Model) askWaitFooter() [][2]string {
	l := m.lang
	st := m.requestState()
	if st == "" {
		return [][2]string{{"esc", tFootStop.In(l)}}
	}
	if !st.Open() {
		return [][2]string{{"@", tFootAskAnew.In(l)}, {"esc", tFootClose.In(l)}}
	}
	return [][2]string{{"esc", tFootCloseWait.In(l)}, {"d", tFootCancelAsk.In(l)}, {"@", tFootAskOther.In(l)}}
}

// renderAskWait draws the screen that waits for a request in w×h.
func (m *Model) renderAskWait(w, h int) string {
	v, l, inner := &m.askView, m.lang, max(10, w-4)
	r, now := v.req, m.deps.Now()
	st := m.requestState()
	by, lane := cmp.Or(r.WatcherBy, v.to.w.By), r.WatcherLane
	if r.ID == "" {
		lane = v.to.w.Lane
	}
	who := m.agents.now.Watcher(v.to.w.ID)
	lost := r.ID != "" && agentwatch.Lost(who, r, m.agents.now.At)
	spin := func(from time.Time) (string, time.Duration) {
		d := max(0, now.Sub(from))
		return askSpinner[int(d/time.Second)%len(askSpinner)], d
	}

	title := tAskWaitTitle
	var say []string
	switch {
	case st == "":
		s, _ := spin(v.started)
		say = m.wrapped(m.st.text(), tAskWaitFetch.F(l, s), inner)
	case st == agentwatch.Returned:
		title = tAskReturned
		if !r.TakenAt.IsZero() { // (else asagao gave it back, not the agent)
			say = m.wrapped(m.st.text(), tAskReturnedWhy.F(l, watcherName(by)), inner)
		}
		for _, s := range wrapLines(tAskQuoted.F(l, one(oneline.String(r.Reason))), inner) {
			say = append(say, m.st.text().Render(s))
		}
	case st == agentwatch.Expired && r.TakenAt.IsZero():
		title = tAskNotTaken
		say = m.wrapped(m.st.text(), tAskNotTakenWhy.F(l, askDuration(l, agentwatch.WaitingFor)), inner)
	case st == agentwatch.Expired:
		title = tAskExpired
		say = m.wrapped(m.st.text(), tAskExpiredWhy.F(l, int(agentwatch.TakenFor/time.Hour)), inner)
	case lost && who.ID == "":
		say = m.wrapped(m.st.errorText, tAskLost.F(l, markFailed), inner)
	case lost:
		ago := waitAgo(l, who.SeenAt, now)
		if d := now.Sub(who.SeenAt); d < time.Minute { // (not "now": it is gone)
			ago = tAskAgoSec.F(l, int(max(0, d).Seconds()))
		}
		say = m.wrapped(m.st.errorText, tAskLostAt.F(l, markFailed, ago), inner)
	case st == agentwatch.Waiting:
		s, d := spin(r.AskedAt)
		say = m.wrapped(m.st.text(), tAskWaitTake.F(l, s, askDuration(l, d.Truncate(time.Second)), askDuration(l, agentwatch.WaitingFor)), inner)
	case st == agentwatch.Taken:
		s, d := spin(r.TakenAt)
		text := tAskWaitAnswer.F(l, s, askDuration(l, d.Truncate(time.Second)))
		if d >= askLongWait {
			text = tAskWaitLong.F(l, s, askDuration(l, d.Truncate(time.Minute)))
		}
		say = m.wrapped(m.st.text(), text, inner)
	}
	mark := ""
	if (st == "" || st.Open()) && !lost {
		mark = markWatch + " "
	}
	lines := wrapLines(m.askTargetWords(v.target), inner)
	lines = append(lines, wrapLines(tAskQuoted.F(l, oneline.String(v.question)), inner)...)
	lines = append(lines, tAskGivenTo.F(l, mark+watcherLabel(by, lane)), "")
	return m.pane(title.In(l), append(lines, say...), w, h, true)
}

// askLongWait is how long after a request was taken its screen says that no answer came.
const askLongWait = 10 * time.Minute

// askTargetWords is the scope and the name of what t is about.
func (m *Model) askTargetWords(t askTarget) string {
	l := m.lang
	scope := tAskWinTask.In(l)
	switch t.scope {
	case app.AskScopeTree:
		scope = tAskWinTree.In(l)
	case app.AskScopeProject:
		scope = tAskWinProject.In(l)
	case app.AskScopeMarked:
		scope = tAskWinMarked.F(l, len(t.marked))
	}
	return scope + ": " + one(t.name())
}

// giveUp cancels request id just before another agent is asked in its place, by reqs in
// the goroutine of runAsk; agentwatch.ErrAnsweredBefore when it was answered meanwhile.
func giveUp(ctx context.Context, reqs *app.AgentRequests, id string) error {
	if id == "" {
		return nil
	}
	err := reqs.Cancel(ctx, id)
	if err == nil {
		return nil
	}
	var refused *agentwatch.Refused
	if !errors.As(err, &refused) {
		return err
	}
	if r, err := reqs.Get(ctx, id); err == nil && r.State == agentwatch.Answered {
		return agentwatch.ErrAnsweredBefore
	}
	return nil // (it ended without an answer, or is not there)
}

// turnAgent is who answered turn tn of the conversation shown.
func (m *Model) turnAgent(tn *askTurn) string {
	if tn.answeredBy != "" {
		return watcherName(tn.answeredBy)
	}
	return cmp.Or(oneline.String(m.askView.chatAgent), m.agentName())
}
