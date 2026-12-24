package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Asking the agent of [agent] (Issue #173, openspec/changes/archive/2026-12-05-ask-agent
// design.md 6 章), as a conversation (Issue #262, openspec/changes/archive/2026-12-15-agent-chat design-tui.md
// 1・2 章): space . opens the question's prompt for the task chosen then, or in the sidebar
// for the project chosen (askTarget); tab there switches the scope (task → tree → project).
// Enter asks, and a screen (overlayAsk) waits for the answer (Esc stops the agent) and then
// shows the conversation: its older turns folded, the one open shown. A turn whose answer
// came back is kept (app.AgentChats); a turn asked again goes on in the same conversation,
// its earlier turns passed in the text. The answer is only shown: d puts the open turn's,
// as the user's (tui), on the local thread of the task asked about, never sent to Asana
// from here. p opens the open turn's proposals, to pick and make locally (proposals.go).

// AgentDeps is [agent] of the settings, for the TUI's questions.
type AgentDeps struct {
	// Asker is the agent (wire.Asker over the settings): an error says why it cannot be
	// used (no [agent], a refused setting). nil: there is no [agent].
	Asker func() (agentask.Asker, error)
	// Name is what the screens call it (the command's name, or the shared folder).
	Name string
	// Timeout is how long an answer is waited for (shown while waiting).
	Timeout time.Duration
	// Markdown converts a description or comment (html, plain) to Markdown for the text
	// (app.AskInput.Markdown). nil: plain text.
	Markdown func(html, plain string) string
}

// errNoAgent is said when there is no [agent].
var errNoAgent = i18n.Errorf(tAskNoAgent)

// askStopWait is how long StopAgent waits for a question being asked to stop.
const askStopWait = 5 * time.Second

type askPhase int

const (
	askWaiting askPhase = iota + 1
	askAnswered
)

// askTarget is what a question is about, fixed when its prompt opens (design-tui.md 1 章).
type askTarget struct {
	scope app.AskScope
	// task is the task asked about (the task and tree scopes), or the one the prompt was
	// opened on (a project scope reached with tab); "" for a project from the sidebar.
	task, taskName string
	// project is the task's first project (a local-only task's, where it is placed), or
	// the project chosen in the sidebar; "" when it has none (tab skips the scope).
	project, projectName string
	// marked are the tasks of the marked scope, markedName their names.
	marked     []string
	markedName string
	// fixed: tab does not switch the scope (a project from the sidebar, a turn going on).
	fixed bool
	// chat is the conversation the question goes on in ("": a new one), turn the number
	// of the turn asked in it.
	chat string
	turn int
}

// gid is what the question is about: the project of the project scope, what stands for the
// marked tasks, else the task.
func (t askTarget) gid() string {
	switch t.scope {
	case app.AskScopeProject:
		return t.project
	case app.AskScopeMarked:
		return agentchat.MarkedTarget(t.marked)
	}
	return t.task
}

// name is the name of what the question is about.
func (t askTarget) name() string {
	switch t.scope {
	case app.AskScopeProject:
		return t.projectName
	case app.AskScopeMarked:
		return t.markedName
	}
	return t.taskName
}

// ofTask reports whether the question is about one task (and what is under it): only then
// is there a local thread to put its answer on.
func (t askTarget) ofTask() bool {
	return t.task != "" && t.scope != app.AskScopeProject && t.scope != app.AskScopeMarked
}

// askTurn is a turn of the conversation's screen: one kept, or the last one asked when it
// could not be asked (err) or its answer not kept (notKept). Neither of those is kept.
type askTurn struct {
	seq              int
	question, answer string
	truncated        bool
	took             time.Duration
	at               string // when it was asked (RFC 3339; "": not kept)
	answeredBy       string // the watcher that answered it ("": the command of [agent])
	err              error
	notKept          error
}

// askScreen is the state of the question's screen (overlayAsk). seq tells one question
// from the next: what comes back for another one is dropped.
type askScreen struct {
	phase     askPhase
	seq       int
	target    askTarget // what is asked about (fixed when the prompt was opened)
	question  string    // the question being asked (or last asked)
	started   time.Time
	cancel    context.CancelFunc
	asker     agentask.Asker
	waitFetch bool // the task's details are being fetched: asked once they are
	// chatID is the conversation shown ("" when none is kept yet), chatAgent the agent it
	// was kept with.
	chatID, chatAgent string
	turns             []askTurn
	open              int  // the turn open: m puts its answer
	jump              bool // the next draw scrolls to the open turn
	stale             bool // asked with the cache's details (Asana could not be reached)
	offset            int
	placing           bool // m was pressed and the answer is being put
	// nTarget and nAll are how many conversations its target has, and how many there are
	// (the tabs over the turns).
	nTarget, nAll int

	// to is whom the question goes to; for a watcher, req is the request made (ID "": not
	// yet) and win the window it was asked from (askwatch.go).
	to  askTo
	req agentwatch.Request
	win *askWindow
	// replaces is the request the user gives up for this question ("": none), back the
	// screen it was asked from (nil: none of the agent's).
	replaces string
	back     *askScreen
	// draft is a question written but not asked, since the one before it was answered
	// first: the next @ types it again.
	draft string
}

// openTurn is the turn open, or nil.
func (v *askScreen) openTurn() *askTurn {
	if v.open < 0 || v.open >= len(v.turns) {
		return nil
	}
	return &v.turns[v.open]
}

// kept is how many of the turns shown are kept in the conversation.
func (v *askScreen) kept() int {
	n := 0
	for _, t := range v.turns {
		if t.err == nil && t.notKept == nil {
			n++
		}
	}
	return n
}

// full: the conversation has its most turns (@ needs a new one).
func (v *askScreen) full() bool {
	return v.chatID != "" && v.kept() >= readmodel.MaxAgentChatTurns
}

// askRuns are the questions being asked: their stops, and a wait for them all to return.
type askRuns struct {
	wg      sync.WaitGroup
	cancels map[int]context.CancelFunc // by seq, until its askDoneMsg comes
	running atomic.Int32               // questions not yet returned (one at a time: design-command.md)
}

type (
	// askDoneMsg is the answer (or the failure) of question seq; chat is its conversation
	// once the turn was kept (moved says why it went to a new one), keepErr why it was not.
	askDoneMsg struct {
		seq     int
		answer  agentask.Answer
		err     error
		stale   bool
		chat    readmodel.AgentChat
		moved   string
		keepErr error
	}
	// askTickMsg redraws the waiting screen of question seq (its seconds).
	askTickMsg struct{ seq int }
	// askPlacedMsg is the answer of question seq put on the task's local thread.
	askPlacedMsg struct {
		seq      int
		gid      string
		asanaGID bool // the thread of an Asana task (shown on the ; screen)
		err      error
	}
)

// askReady: @ is offered on a task, and in the sidebar on a project only.
func (m *Model) askReady() bool {
	return m.keyContext() != ctxSidebar || m.askReadyInSidebar()
}

// askReadyInSidebar: @ works in the sidebar on a project (not GitHub's).
func (m *Model) askReadyInSidebar() bool {
	sc := m.currentScope()
	return m.inSidebar() && !m.inDetail() && sc.kind == scopeProject && sc.project != "" && sc.gh == nil
}

// askTaskTarget is task t asked about in scope; its project is its first one (a local-only
// task's, where it is placed), none when it has none.
func askTaskTarget(t readmodel.TaskSummary, scope app.AskScope) askTarget {
	out := askTarget{scope: scope, task: t.GID, taskName: desk.OneLine(t.Name)}
	for _, ms := range t.Memberships {
		if ms.ProjectGID != "" && !app.OnGitHub(ms.ProjectGID) {
			out.project, out.projectName = ms.ProjectGID, desk.OneLine(ms.ProjectName)
			break
		}
	}
	if out.scope == app.AskScopeProject && out.project == "" {
		out.scope = app.AskScopeTask
	}
	return out
}

// askScopeWord names scope s.
func askScopeWord(l i18n.Lang, s app.AskScope) string {
	switch s {
	case app.AskScopeTree:
		return tAskScopeTree.In(l)
	case app.AskScopeProject:
		return tAskScopeProject.In(l)
	case app.AskScopeMarked:
		return tAskScopeMarked.In(l)
	}
	return tAskScopeTask.In(l)
}

// agentAsker is the agent of [agent], or why there is none.
func (m *Model) agentAsker() (agentask.Asker, error) {
	if m.deps.Agent.Asker == nil {
		return nil, errNoAgent
	}
	a, err := m.deps.Agent.Asker()
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, errNoAgent
	}
	return a, nil
}

// startAsk asks question about t and opens the waiting screen. The question is asked once
// the task's details being fetched (if they are) have come. A turn going on in the
// conversation shown keeps its turns, to show them again whatever the answer.
func (m *Model) startAsk(t askTarget, question string) tea.Cmd {
	q, err := app.AskQuestion(question)
	if err != nil { // (the prompt opens again with what was typed)
		cmd := m.askTyped(t, question)
		m.status = i18n.Message(m.lang, err)
		return cmd
	}
	to, win := askTo{to: agentwatch.ToAgent}, m.askWin
	if win != nil {
		to = win.to
	}
	if to.to != agentwatch.ToAgent && to.to != agentwatch.ToWatcher {
		cmd := m.askTyped(t, question)
		m.status = tAskToChoose.In(m.lang)
		return cmd
	}
	if win != nil && t.chat != "" && m.chatWaits(t.chat, win.replaces) { // (whoever is asked: its turns stay in order)
		cmd := m.askTyped(t, question)
		m.status = i18n.Message(m.lang, agentwatch.ErrChatWaits)
		return cmd
	}
	var a agentask.Asker
	if to.to == agentwatch.ToAgent {
		if a, err = m.agentAsker(); err != nil {
			m.status = i18n.Message(m.lang, err)
			return nil
		}
	}
	if a != nil && m.asks != nil && m.asks.running.Load() > 0 { // (the prompt opens again with what was typed)
		cmd := m.askTyped(t, question)
		m.status = tAskStillStopping.In(m.lang)
		return cmd
	}
	var turns []askTurn
	var chatAgent string
	if t.chat != "" && t.chat == m.askView.chatID {
		for _, tn := range m.askView.turns {
			if tn.err == nil && tn.notKept == nil {
				turns = append(turns, tn)
			}
		}
		chatAgent = m.askView.chatAgent
	} else if ch, err := m.chatToGoOn(t.chat); err == nil { // (from the window: another than the one shown)
		turns, chatAgent = keptTurns(ch), ch.Agent
	} else {
		t.chat = ""
	}
	m.askWin = nil
	m.stopAsk() // (none is open: the waiting screen takes every key but Esc)
	next := askScreen{phase: askWaiting, seq: m.askView.seq + 1, target: t, question: q,
		started: m.deps.Now(), asker: a, chatID: t.chat, chatAgent: chatAgent, turns: turns, to: to, win: win}
	if win != nil {
		next.replaces = win.replaces
		if m.showing(overlayAsk) {
			back := m.askView
			next.back = &back
		}
	}
	m.askView = next
	m.openOverlay(overlayAsk)
	tick := m.askTick(m.askView.seq)
	if t.ofTask() && m.detail.fetchingFor == t.task {
		m.askView.waitFetch = true
		return tick
	}
	var fetch []string
	about := []string{t.task}
	if !t.ofTask() {
		about = nil
	}
	if t.scope == app.AskScopeMarked { // (one gone meanwhile is left out of the text: not fetched)
		for _, g := range t.marked {
			if r, err := m.deps.App.Query().ReadTask(m.ctx, g); err == nil && (r.Task != nil || r.MovedTo != "") {
				about = append(about, g)
			}
		}
	}
	for _, g := range about {
		if g = m.askFetchGID(g); g != "" {
			fetch = append(fetch, g)
		}
	}
	return tea.Batch(m.sendAsk(fetch, false), tick)
}

// The longest the details are waited for before asking: a task's, and all of them (those
// of the marked tasks are fetched one after another).
const (
	askFetchOne = 15 * time.Second
	askFetchAll = 30 * time.Second
)

// fetchToAsk fetches the details of the Asana tasks gids, and reports whether one could not
// be: the cache is asked about then.
func fetchToAsk(ctx context.Context, syncer app.AsanaOnline, gids []string) (stale bool) {
	if len(gids) > 0 && syncer == nil {
		return true
	}
	all, done := context.WithTimeout(ctx, askFetchAll)
	defer done()
	for _, g := range gids {
		if all.Err() != nil {
			return true
		}
		one, cancel := context.WithTimeout(all, askFetchOne)
		var attErr *readmodel.AttachmentsError // (only the attachments were not fetched)
		if err := syncer.FetchDetails(one, g); err != nil && !errors.As(err, &attErr) {
			stale = true
		}
		cancel()
	}
	return stale
}

// askAfterFetch asks the question waiting for task g's details, now fetched (or not:
// fetchErr, and the text says it is the cache's).
func (m *Model) askAfterFetch(g string, fetchErr error) tea.Cmd {
	if m.askView.phase != askWaiting || !m.askView.waitFetch || m.askView.target.task != g {
		return nil
	}
	m.askView.waitFetch = false
	var attErr *readmodel.AttachmentsError // (only the attachments were not fetched)
	return m.sendAsk(nil, fetchErr != nil && !errors.As(fetchErr, &attErr))
}

// runAsk starts asking the question of m.askView in its own goroutine (so that StopAgent can
// wait for it even if the program is gone): the details of the Asana tasks fetch are
// fetched first, the conversation so far is read, the text is put together, the
// agent is asked, and a turn whose answer came back is kept.
func (m *Model) runAsk(fetch []string, stale bool) tea.Cmd {
	s := &m.askView
	ctx, cancel := context.WithCancel(m.ctx)
	s.cancel = cancel
	if m.asks == nil {
		m.asks = &askRuns{}
	}
	if m.asks.cancels == nil {
		m.asks.cancels = map[int]context.CancelFunc{}
	}
	m.asks.cancels[s.seq] = cancel
	seq, t, question, asker := s.seq, s.target, s.question, s.asker
	syncer := m.asana()
	q := m.deps.App.Query()
	chats := m.deps.App.AgentChats(m.deps.Now)
	md := m.deps.Agent.Markdown
	agent := m.deps.Agent.Name
	l := m.lang
	reqs, replaces := m.agentRequests(), s.replaces
	out := make(chan askDoneMsg, 1)
	runs := m.asks
	runs.wg.Add(1)
	runs.running.Add(1)
	go func() {
		defer runs.wg.Done()
		defer runs.running.Add(-1)
		defer cancel()
		stale = fetchToAsk(ctx, syncer, fetch) || stale
		in := app.AskInput{Task: t.task, Project: t.project, Scope: t.scope, Marked: t.marked, Question: question, Stale: stale,
			For: app.AskForCommand, Markdown: md}
		moved := ""
		if t.chat != "" {
			// A conversation deleted or filled elsewhere since it was shown: the question
			// starts a new one (as Add does when that happens while the agent answers).
			target, err := q.AskTarget(ctx, in)
			if err == nil {
				var ch readmodel.AgentChat
				if ch, moved, err = chats.ToContinueOrNew(ctx, t.chat, t.scope, target); err == nil {
					in.History = app.History(ch)
					if moved != "" {
						t.chat = ""
					}
				}
			}
			if err != nil {
				out <- askDoneMsg{seq: seq, err: err, stale: stale}
				return
			}
		}
		res, err := q.AskText(ctx, l, in)
		if err != nil {
			out <- askDoneMsg{seq: seq, err: err, stale: stale}
			return
		}
		if err := giveUp(ctx, reqs, replaces); err != nil {
			out <- askDoneMsg{seq: seq, err: err, stale: stale}
			return
		}
		ans, err := asker.Ask(ctx, res.Text)
		if err != nil {
			out <- askDoneMsg{seq: seq, answer: ans, err: err, stale: stale}
			return
		}
		done := askDoneMsg{seq: seq, answer: ans, stale: stale}
		added, err := chats.Add(context.WithoutCancel(ctx), app.AgentChatTurn{ChatID: t.chat, Scope: t.scope,
			Target: res.Target, TargetName: res.TargetName, Marked: t.marked, Agent: agent, Question: question,
			Answer: ans.Text, Truncated: ans.Truncated, Took: ans.Took})
		if err == nil {
			done.moved = cmp.Or(added.Moved, moved)
			done.chat, err = chats.Get(context.WithoutCancel(ctx), added.ChatID)
		}
		done.keepErr = err
		out <- done
	}()
	return func() tea.Msg { return <-out }
}

// askFetchGID is the Asana task whose details are to be fetched before asking about task
// g ("" when none: a local-only task, or details fetched a moment ago). A local-only task
// that was sent to Asana is asked about as the task it became.
func (m *Model) askFetchGID(g string) string {
	if app.LocalOnly(g) {
		r, err := m.deps.App.Query().ReadTask(m.ctx, g)
		if err != nil || r.MovedTo == "" || localgid.IsGitHub(r.MovedTo) {
			return ""
		}
		g = r.MovedTo
	}
	if !app.Can(g, capability.OpFetch) {
		return ""
	}
	if m.detail.task != nil && m.detail.task.GID == g && !m.needsDetailFetch() {
		return ""
	}
	return g
}

func (m *Model) askTick(seq int) tea.Cmd {
	return m.background(tea.Tick(time.Second, func(time.Time) tea.Msg { return askTickMsg{seq: seq} }))
}

// stopAsk stops the question being asked, if any (it returns in its own time).
func (m *Model) stopAsk() {
	if m.askView.cancel != nil {
		m.askView.cancel()
		m.askView.cancel = nil
	}
}

// StopAgent stops the questions being asked and waits, at most askStopWait, for them to
// return (their processes stopped, the shared folder's question removed). The TUI's
// caller calls it once the program has ended.
func (m *Model) StopAgent() { m.stopAgent(askStopWait) }

func (m *Model) stopAgent(wait time.Duration) {
	if m.asks == nil {
		return
	}
	for _, c := range m.asks.cancels {
		c()
	}
	done := make(chan struct{})
	go func() {
		m.asks.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

func (m *Model) updateAsk(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case askTickMsg:
		if msg.seq != m.askView.seq || m.askView.phase != askWaiting {
			return nil, true
		}
		if st := m.requestState(); st != "" && !st.Open() { // (nothing moves any more)
			return nil, true
		}
		return m.askTick(msg.seq), true
	case askDoneMsg:
		if m.asks != nil {
			delete(m.asks.cancels, msg.seq) // (it has returned)
		}
		if msg.seq != m.askView.seq || m.askView.phase != askWaiting || m.askView.waitsForRequest() {
			return nil, true // stopped (Esc), or an older question
		}
		if errors.Is(msg.err, agentwatch.ErrAnsweredBefore) {
			return m.requestNotMade(msg.err), true
		}
		m.askDone(msg)
		if !m.showing(overlayAsk) && m.overlay == overlayNone {
			m.openOverlay(overlayAsk)
		}
		return nil, true
	case agentsReadMsg:
		return m.onAgents(msg), true
	case requestMadeMsg:
		return m.onRequestMade(msg), true
	case askPlacedMsg:
		if msg.seq != m.askView.seq || m.askView.phase != askAnswered {
			return nil, true
		}
		m.askView.placing = false
		if msg.err != nil {
			m.sayErr(tAskPlaceError.F(m.lang, errText(m.lang, msg.err)), msg.err) // (the answer stays on its screen)
			return nil, true
		}
		name := m.askView.target.taskName
		m.closeAsk()
		m.status = tAskPlaced.In(m.lang)
		if msg.asanaGID {
			return m.openAnchor(msg.gid, name), true
		}
		m.list.selectAfter = msg.gid // (the list may have been sorted again meanwhile)
		return m.reloadShown(), true
	}
	return nil, false
}

// askDone shows the result of the question asked: the conversation kept, the turn open
// the one asked; a turn not asked, or not kept, after the kept ones.
func (m *Model) askDone(msg askDoneMsg) {
	v := &m.askView
	// The answer is cleaned again here (agentask cleans it already): whatever an Asker
	// returns, the screen never carries the terminal's control characters.
	msg.answer.Text = termsafe.String(strings.ToValidUTF8(msg.answer.Text, "�"))
	v.cancel = nil
	v.phase, v.offset, v.stale, v.jump = askAnswered, 0, msg.stale, true
	switch {
	case msg.err != nil:
		v.turns = append(v.turns, askTurn{seq: v.kept() + 1, question: v.question, err: msg.err})
	case msg.keepErr != nil:
		v.turns = append(v.turns, askTurn{seq: v.kept() + 1, question: v.question, answer: msg.answer.Text,
			truncated: msg.answer.Truncated, took: msg.answer.Took, notKept: msg.keepErr})
		m.status = tAskNotKept.F(m.lang, errText(m.lang, msg.keepErr))
	default:
		m.showChat(msg.chat)
		if msg.moved != "" {
			m.status = tAskChatMoved.In(m.lang)
		}
		// The turn just asked shows the answer as the agent returned it (what was kept is cut
		// at readmodel.MaxAgentChatAnswer bytes, as agentask cuts it already), and the time
		// it took (kept in milliseconds).
		if tn := v.openTurn(); tn != nil && tn.question == v.question {
			tn.answer, tn.took = msg.answer.Text, msg.answer.Took
			tn.truncated = msg.answer.Truncated
		}
		v.target.chat = v.chatID
	}
	v.open = len(v.turns) - 1
	m.countChats()
}

// showChat puts conversation ch on the question's screen, its last turn open.
func (m *Model) showChat(ch readmodel.AgentChat) {
	v := &m.askView
	v.chatID, v.chatAgent, v.turns = ch.ID, ch.Agent, keptTurns(ch)
	v.open, v.jump = len(v.turns)-1, true
}

// keptTurns are ch's turns as the screen has them.
func keptTurns(ch readmodel.AgentChat) []askTurn {
	var out []askTurn
	for _, t := range ch.TurnList {
		out = append(out, askTurn{seq: t.Seq, question: t.Question, answer: t.Answer, at: t.AskedAt, answeredBy: t.AnsweredBy,
			truncated: t.Truncated, took: time.Duration(t.TookMS) * time.Millisecond})
	}
	return out
}

// chatToGoOn is conversation id ("": none).
func (m *Model) chatToGoOn(id string) (readmodel.AgentChat, error) {
	if id == "" {
		return readmodel.AgentChat{}, readmodel.ErrNotFound
	}
	return m.deps.App.AgentChats(m.deps.Now).Get(m.ctx, id)
}

// closeAsk closes the question's screen and forgets the answer.
func (m *Model) closeAsk() {
	m.stopAsk()
	m.closeOverlay(overlayAsk)
	m.askView = askScreen{seq: m.askView.seq}
}

func (m *Model) handleAskKey(key string) (tea.Model, tea.Cmd) {
	v := &m.askView
	if v.waitsForRequest() {
		return m, m.handleAskWaitKey(key)
	}
	if v.phase == askWaiting {
		if key == "esc" {
			if v.back != nil && v.back.waitsForRequest() { // asked in a request's place: back to its screen
				m.backFromAsk(true)
				m.status = tAskStopped.In(m.lang)
				return m, m.readAgentsAnew() // (it may have been given up already)
			}
			if len(v.turns) > 0 { // going on: back to the turns kept (what comes back is dropped)
				m.stopAsk()
				v.phase, v.waitFetch, v.open, v.jump = askAnswered, false, len(v.turns)-1, true
			} else {
				m.closeAsk()
			}
			m.status = tAskStopped.In(m.lang)
		}
		return m, nil // (nothing else works while waiting)
	}
	if v.placing { // (the answer is being put: told how it went, then closed)
		return m, nil
	}
	if cmd, done := m.handleTalkKey(key); done {
		return m, cmd
	}
	switch m.commandFor(screenAsk, key) {
	case "esc", "q":
		m.closeAsk()
	case "j", "down":
		v.offset++
	case "k", "up":
		v.offset = max(0, v.offset-1)
	case "g", "home":
		v.offset = 0
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, 10, m.overlayHeight())
		v.offset = max(0, v.offset+d)
	case cmdPrevious:
		if v.open > 0 {
			v.open--
			v.jump = true
		}
	case cmdNext:
		if v.open < len(v.turns)-1 {
			v.open++
			v.jump = true
		}
	case cmdPutLocal:
		if m.askCanPlace() {
			return m, m.placeAnswer(false)
		}
	case cmdProposals:
		return m, m.openProposals()
	case cmdAskOn:
		return m, m.askAgain()
	case cmdChats:
		return m, m.openChatList(v.target.gid(), true)
	}
	return m, nil
}

// askCanPlace: m puts the open turn's answer (it has one, and a task was asked about).
func (m *Model) askCanPlace() bool {
	v := &m.askView
	tn := v.openTurn()
	return tn != nil && tn.err == nil && v.target.ofTask()
}

// askFooter are the keys of the question's screen for the footer, as handleAskKey takes
// them (#185: the task list's were shown).
func (m *Model) askFooter() [][2]string {
	v := &m.askView
	switch {
	case v.waitsForRequest():
		return m.askWaitFooter()
	case v.phase == askWaiting:
		return [][2]string{{"esc", tFootStop.In(m.lang)}}
	case v.placing:
		return nil // (no key works: how it went is told)
	}
	return m.talkFooter()
}

// placeAnswer puts the open turn's answer on the local thread of the task asked about, as
// the user's: a comment of a local-only task, or of an Asana task's thread. An answer cut
// (by the agent's limit, or here at desk.MaxTextLen) is put only once confirmed.
func (m *Model) placeAnswer(confirmed bool) tea.Cmd {
	tn := m.askView.openTurn()
	if m.askView.placing || tn == nil {
		return nil
	}
	text, cut := cutAnswer(tn.answer)
	cut = cut || tn.truncated
	if strings.TrimSpace(text) == "" {
		m.status = tAskEmpty.In(m.lang)
		return nil
	}
	if cut && !confirmed {
		m.waiting.ask = &waitAsk{title: tTalkCut.In(m.lang), lines: []string{one(m.askView.target.name())},
			do: func(m *Model) tea.Cmd { return m.placeAnswer(true) }}
		return nil
	}
	m.askView.placing = true
	seq, g := m.askView.seq, m.askView.target.task
	asanaGID := !app.LocalOnly(g)
	d := m.deps.App.Desk(m.deps.Now)
	ctx := m.ctx
	return func() tea.Msg {
		_, err := d.AddComment(ctx, g, text)
		return askPlacedMsg{seq: seq, gid: g, asanaGID: asanaGID, err: err}
	}
}

// cutAnswer is s within desk.MaxTextLen characters, and whether it was cut.
func cutAnswer(s string) (string, bool) {
	if utf8.RuneCountInString(s) <= desk.MaxTextLen {
		return s, false
	}
	n := 0
	for i := range s {
		if n == desk.MaxTextLen {
			return s[:i], true
		}
		n++
	}
	return s, false
}

// spinner frames of the waiting screen, one a second.
var askSpinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) renderAsk(w, h int) string {
	inner, l, v := max(10, w-4), m.lang, &m.askView
	wrap := func(s string) []string { return strings.Split(wrapText(s, inner, ""), "\n") }
	if v.waitsForRequest() {
		return m.renderAskWait(w, h)
	}
	if v.phase == askWaiting {
		secs := int(m.deps.Now().Sub(v.started) / time.Second)
		wait := tAskWaiting.N(l, max(0, secs), askSpinner[max(0, secs)%len(askSpinner)], max(0, secs))
		if t := m.deps.Agent.Timeout; t > 0 {
			wait += tAskLimit.F(l, askDuration(l, t))
		}
		lines := wrap(askScopeWord(l, v.target.scope) + ": " + v.target.name())
		lines = append(lines, wrap(tAskQuoted.F(l, oneline.String(v.question)))...)
		lines = append(lines, wait, "", m.st.dim.Render(tAskWaitKeys.In(l)))
		return m.pane(tAskWaitTitle.In(l), lines, w, h, true)
	}
	return m.renderTalk(w, h)
}

// askSize is n bytes as the folded turns say it ("820 B", "1.2 KB").
func askSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// wrapLines is s wrapped at width, as lines.
func wrapLines(s string, width int) []string {
	return strings.Split(wrapText(s, width, ""), "\n")
}

// agentName is what the screens call the agent.
func (m *Model) agentName() string {
	if m.deps.Agent.Name != "" {
		return oneline.String(m.deps.Agent.Name)
	}
	return tAskAgent.In(m.lang)
}

// askDuration is d as the screens say it ("18 秒", "5 分", "1 分 30 秒").
func askDuration(l i18n.Lang, d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return tAskSeconds.F(l, s)
	case s%60 == 0:
		return tAskMinutes.F(l, s/60)
	}
	return tAskMinSec.F(l, s/60, s%60)
}
