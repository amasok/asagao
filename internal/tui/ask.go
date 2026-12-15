package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Asking the agent of [agent] about a task (Issue #173, openspec/changes/archive/2026-12-05-ask-agent
// design.md 6 章): space . opens the question's prompt for the task chosen then
// (promptState.askGID); Enter asks, and a screen (overlayAsk) waits for the answer (Esc
// stops the agent) and then shows it. The answer is only shown: d puts it, as the user's
// (tui), on the local thread of the task asked about, never sent to Asana from here.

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

// askScreen is the state of the question's screen (overlayAsk). seq tells one question
// from the next: what comes back for another one is dropped.
type askScreen struct {
	phase      askPhase
	seq        int
	gid, name  string // the task asked about (fixed when the prompt was opened)
	question   string
	started    time.Time
	cancel     context.CancelFunc
	asker      agentask.Asker
	waitFetch  bool // the task's details are being fetched: asked once they are
	answer     agentask.Answer
	err        error
	stale      bool // asked with the cache's details (Asana could not be reached)
	offset     int
	confirmCut bool // asked whether to put an answer that was cut (y/n)
	placing    bool // d was pressed and the answer is being put
}

// askRuns are the questions being asked: their stops, and a wait for them all to return.
type askRuns struct {
	wg      sync.WaitGroup
	cancels map[int]context.CancelFunc // by seq, until its askDoneMsg comes
	running atomic.Int32               // questions not yet returned (one at a time: design-command.md)
}

type (
	// askDoneMsg is the answer (or the failure) of question seq.
	askDoneMsg struct {
		seq    int
		answer agentask.Answer
		err    error
		stale  bool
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

// startAskPrompt opens the question's prompt for the task chosen (space .).
func (m *Model) startAskPrompt() tea.Cmd {
	t := m.actionTask()
	if t == nil || m.focus == paneSidebar && !m.inDetail() {
		return nil
	}
	if t.GitHub != nil || app.OnGitHub(t.GID) {
		m.status = app.ErrAskGitHub.Error()
		return nil
	}
	return m.openAskPrompt(t.GID, desk.OneLine(t.Name), "")
}

// openAskPrompt opens the question's prompt for task g (named name), with value typed.
func (m *Model) openAskPrompt(g, name, value string) tea.Cmd {
	if _, err := m.agentAsker(); err != nil {
		m.status = errText(m.lang, err)
		return nil
	}
	if m.asks != nil && m.asks.running.Load() > 0 {
		m.status = tAskStillStopping.In(m.lang)
		return nil
	}
	m.openPrompt(promptAsk)
	m.prompt.askGID, m.prompt.askName = g, name
	m.prompt.input.SetValue(value)
	return m.prompt.input.Focus()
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

// startAsk asks question about task g (named name) and opens the waiting screen. The
// question is asked once the task's details being fetched (if they are) have come.
func (m *Model) startAsk(g, name, question string) tea.Cmd {
	q, err := app.AskQuestion(question)
	if err != nil { // (the prompt opens again with what was typed)
		cmd := m.openAskPrompt(g, name, question)
		m.status = i18n.Message(m.lang, err)
		return cmd
	}
	a, err := m.agentAsker()
	if err != nil {
		m.status = i18n.Message(m.lang, err)
		return nil
	}
	if m.asks != nil && m.asks.running.Load() > 0 { // (the prompt opens again with what was typed)
		m.openPrompt(promptAsk)
		m.prompt.askGID, m.prompt.askName = g, name
		m.prompt.input.SetValue(question)
		m.status = tAskStillStopping.In(m.lang)
		return m.prompt.input.Focus()
	}
	m.stopAsk() // (none is open: the waiting screen takes every key but Esc)
	m.askView = askScreen{phase: askWaiting, seq: m.askView.seq + 1, gid: g, name: name, question: q,
		started: m.deps.Now(), asker: a}
	m.openOverlay(overlayAsk)
	tick := m.askTick(m.askView.seq)
	if m.detail.fetchingFor == g {
		m.askView.waitFetch = true
		return tick
	}
	return tea.Batch(m.runAsk(m.askFetchGID(g), false), tick)
}

// askAfterFetch asks the question waiting for task g's details, now fetched (or not:
// fetchErr, and the text says it is the cache's).
func (m *Model) askAfterFetch(g string, fetchErr error) tea.Cmd {
	if m.askView.phase != askWaiting || !m.askView.waitFetch || m.askView.gid != g {
		return nil
	}
	m.askView.waitFetch = false
	var attErr *readmodel.AttachmentsError // (only the attachments were not fetched)
	return m.runAsk("", fetchErr != nil && !errors.As(fetchErr, &attErr))
}

// runAsk starts asking the question of m.askView in its own goroutine (so that StopAgent can
// wait for it even if the program is gone): the details of Asana task fetch are fetched
// first (fetch "": not), the text is put together, and the agent is asked.
func (m *Model) runAsk(fetch string, stale bool) tea.Cmd {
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
	seq, g, question, asker := s.seq, s.gid, s.question, s.asker
	syncer := m.asana()
	q := m.deps.App.Query()
	md := m.deps.Agent.Markdown
	l := m.lang
	out := make(chan askDoneMsg, 1)
	runs := m.asks
	runs.wg.Add(1)
	runs.running.Add(1)
	go func() {
		defer runs.wg.Done()
		defer runs.running.Add(-1)
		defer cancel()
		if fetch != "" {
			if syncer == nil {
				stale = true
			} else {
				fctx, fcancel := context.WithTimeout(ctx, 15*time.Second)
				var attErr *readmodel.AttachmentsError
				if err := syncer.FetchDetails(fctx, fetch); err != nil && !errors.As(err, &attErr) {
					stale = true
				}
				fcancel()
			}
		}
		text, err := q.AskText(ctx, l, app.AskInput{Task: g, Question: question, Stale: stale,
			For: app.AskForCommand, Markdown: md})
		if err != nil {
			out <- askDoneMsg{seq: seq, err: err, stale: stale}
			return
		}
		ans, err := asker.Ask(ctx, text.Text)
		out <- askDoneMsg{seq: seq, answer: ans, err: err, stale: stale}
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
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return askTickMsg{seq: seq} })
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
		return m.askTick(msg.seq), true
	case askDoneMsg:
		if m.asks != nil {
			delete(m.asks.cancels, msg.seq) // (it has returned)
		}
		if msg.seq != m.askView.seq || m.askView.phase != askWaiting {
			return nil, true // stopped (Esc), or an older question
		}
		// The answer is cleaned again here (agentask cleans it already): whatever an Asker
		// returns, the screen never carries the terminal's control characters.
		msg.answer.Text = termsafe.String(strings.ToValidUTF8(msg.answer.Text, "�"))
		m.askView.cancel = nil
		m.askView.phase, m.askView.answer, m.askView.err, m.askView.offset = askAnswered, msg.answer, msg.err, 0
		m.askView.stale = msg.stale
		if !m.showing(overlayAsk) && m.overlay == overlayNone {
			m.openOverlay(overlayAsk)
		}
		return nil, true
	case askPlacedMsg:
		if msg.seq != m.askView.seq || m.askView.phase != askAnswered {
			return nil, true
		}
		m.askView.placing = false
		if msg.err != nil {
			m.status = tAskPlaceError.F(m.lang, errText(m.lang, msg.err)) // (the answer stays on its screen)
			return nil, true
		}
		name := m.askView.name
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

// closeAsk closes the question's screen and forgets the answer.
func (m *Model) closeAsk() {
	m.stopAsk()
	m.closeOverlay(overlayAsk)
	m.askView = askScreen{seq: m.askView.seq}
}

func (m *Model) handleAskKey(key string) (tea.Model, tea.Cmd) {
	if m.askView.phase == askWaiting {
		if key == "esc" {
			m.closeAsk()
			m.status = tAskStopped.In(m.lang)
		}
		return m, nil // (nothing else works while waiting)
	}
	if m.askView.confirmCut {
		m.askView.confirmCut = false
		if key == "y" {
			return m, m.placeAnswer(true)
		}
		return m, nil
	}
	if m.askView.placing { // (the answer is being put: told how it went, then closed)
		return m, nil
	}
	switch key {
	case "esc", "q":
		m.closeAsk()
	case "j", "down":
		m.askView.offset++
	case "k", "up":
		m.askView.offset = max(0, m.askView.offset-1)
	case "g", "home":
		m.askView.offset = 0
	case "space":
		m.askView.offset += 10
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, 10, m.overlayHeight())
		m.askView.offset = max(0, m.askView.offset+d)
	case "d":
		if m.askView.err == nil {
			return m, m.placeAnswer(false)
		}
	case "a":
		g, name := m.askView.gid, m.askView.name
		m.closeAsk()
		return m, m.openAskPrompt(g, name, "")
	}
	return m, nil
}

// askFooter are the keys of the question's screen for the footer, as handleAskKey takes
// them (#185: the task list's were shown).
func (m *Model) askFooter() [][2]string {
	l, v := m.lang, &m.askView
	switch {
	case v.phase == askWaiting:
		return [][2]string{{"esc", tFootStop.In(l)}}
	case v.placing:
		return nil // (no key works: how it went is told)
	case v.confirmCut:
		return [][2]string{{"y", tFootPut.In(l)}, {"n", tFootDontPut.In(l)}}
	}
	out := [][2]string{{"j/k", tFootMove.In(l)}, {"ctrl+d/u", tFootScroll.In(l)}}
	if v.err == nil {
		out = append(out, [2]string{"d", tFootPutLocal.In(l)})
	}
	return append(out, [2]string{"a", tFootAskAgain.In(l)}, [2]string{"esc", tFootClose.In(l)})
}

// placeAnswer puts the answer on the local thread of the task asked about, as the
// user's: a comment of a local-only task, or of an Asana task's thread. An answer cut
// (by the agent's limit, or here at desk.MaxTextLen) is put only once confirmed.
func (m *Model) placeAnswer(confirmed bool) tea.Cmd {
	if m.askView.placing {
		return nil
	}
	text, cut := cutAnswer(m.askView.answer.Text)
	cut = cut || m.askView.answer.Truncated
	if strings.TrimSpace(text) == "" {
		m.status = tAskEmpty.In(m.lang)
		return nil
	}
	if cut && !confirmed {
		m.askView.confirmCut = true
		return nil
	}
	m.askView.placing = true
	seq, g := m.askView.seq, m.askView.gid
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
	inner, l := max(10, w-4), m.lang
	wrap := func(s string) []string { return strings.Split(ansi.Wrap(s, inner, ""), "\n") }
	if m.askView.phase == askWaiting {
		secs := int(m.deps.Now().Sub(m.askView.started) / time.Second)
		wait := tAskWaiting.N(l, max(0, secs), askSpinner[max(0, secs)%len(askSpinner)], max(0, secs))
		if t := m.deps.Agent.Timeout; t > 0 {
			wait += tAskLimit.F(l, askDuration(l, t))
		}
		lines := wrap(m.askView.name)
		lines = append(lines, wrap(tAskQuoted.F(l, oneline.String(m.askView.question)))...)
		lines = append(lines, wait, "", m.st.dim.Render(tAskWaitKeys.In(l)))
		return m.pane(tAskWaitTitle.In(l), lines, w, h, true)
	}
	var lines []string
	if m.askView.confirmCut {
		lines = append(lines, m.st.today.Render(tAskConfirmCut.In(l)))
	} else if m.askView.err != nil {
		lines = append(lines, m.st.dim.Render(tAskErrKeys.In(l)))
	} else {
		lines = append(lines, m.st.dim.Render(tAskKeys.In(l)))
	}
	lines = append(lines, "", m.st.dim.Render(m.askView.name))
	lines = append(lines, wrap("Q: "+oneline.String(m.askView.question))...)
	lines = append(lines, m.st.dim.Render(strings.Repeat("─", inner)))
	if m.askView.stale {
		lines = append(lines, m.st.today.Render(tAskStale.In(l)))
	}
	title := tAskAnswerTitle.F(l, m.agentName(), askDuration(l, m.askView.answer.Took))
	if m.askView.err != nil {
		title = tAskFailedTitle.F(l, m.agentName())
		for _, l := range strings.Split(termsafe.String(errText(m.lang, m.askView.err)), "\n") { // (with the end of the standard error)
			for _, w := range wrapLines(l, inner) {
				lines = append(lines, m.st.errorText.Render(w))
			}
		}
	} else {
		lines = append(lines, strings.Split(m.markdown(m.askView.answer.Text, max(10, w-6)), "\n")...)
		if m.askView.answer.Truncated {
			lines = append(lines, m.st.today.Render(tAskTruncated.F(l, agentask.MaxAnswer>>10)))
		}
		lines = append(lines, m.st.dim.Render(tAskCheck.In(l)))
	}
	m.askView.offset = clamp(m.askView.offset, 0, max(0, len(lines)-overlayRows(h)))
	return m.pane(title, lines[m.askView.offset:], w, h, true)
}

// wrapLines is s wrapped at width, as lines.
func wrapLines(s string, width int) []string {
	return strings.Split(ansi.Wrap(s, width, ""), "\n")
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
