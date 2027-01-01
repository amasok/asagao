package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asking the agent (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs design-5.md 1 章, board
// 7-1): @ opens a window over what is shown, with the scope as tabs, four questions asked
// often, one's own words, and going on with the last conversation. A letter only chooses its
// row: enter asks. What is typed is the question's prompt (promptAsk), drawn in its row.

// askWindow is the window open. What it is about is settled when it opens.
type askWindow struct {
	target askTarget // the scope of the tab; its chat is that of the conversation shown
	chat   string    // the conversation the window was opened from ("": none)
	cursor int
	top    int
	// last and gives are read once for each scope: the conversation to go on with (ID "":
	// none), and what the agent gets.
	last  map[app.AskScope]readmodel.AgentChat
	gives map[app.AskScope]string

	// to is whom it asks, chosen by the user or settled (askwatch.go); projects what the
	// scopes are about.
	to       askTo
	chosen   bool
	projects map[app.AskScope][]string
	needsOK  bool   // the agents' writes to Asana wait for approval
	replaces string // the request given up once this question is asked ("": none)
	typed    string // what was typed when esc left the row, to choose whom to ask
}

const askWinWidth = 76

// The rows of the window, by their keys.
const (
	askOwnKey  = "@"
	askGoOnKey = "c"
	askToKey   = "t" // whom it asks, where an agent watches
)

// askRow is a row of the window.
type askRow struct {
	key, label, value string
	why               string // cannot be chosen: why
	question          bool   // label is what is asked
}

// windowScopes are the scopes a question about t can have, in the window's order.
func (t askTarget) windowScopes() []app.AskScope {
	var out []app.AskScope
	if t.task != "" {
		out = append(out, app.AskScopeTree, app.AskScopeTask)
	}
	if t.project != "" {
		out = append(out, app.AskScopeProject)
	}
	if len(t.marked) > 0 {
		out = append(out, app.AskScopeMarked)
	}
	return out
}

// askHere is @: the window about the marked tasks, the task under the cursor or shown, or
// the project of the sidebar or of the heading.
func (m *Model) askHere() tea.Cmd {
	var t askTarget
	project := func() {
		sc := m.currentScope()
		if sc.gh != nil || app.OnGitHub(sc.project) {
			m.status = errText(m.lang, app.ErrAskGitHub)
			return
		}
		if sc.kind == scopeProject && sc.project != "" {
			t = askTarget{scope: app.AskScopeProject, project: sc.project, projectName: desk.OneLine(sc.name)}
		}
	}
	task := m.actionTask()
	switch {
	case m.inSidebar() && !m.inDetail():
		project()
	case task == nil:
		if m.onHeading() {
			project()
		}
	case task.GitHub != nil || app.OnGitHub(task.GID):
		m.status = errText(m.lang, app.ErrAskGitHub)
		return nil
	default:
		t = askTaskTarget(*task, app.AskScopeTree)
	}
	if tasks := m.markedTasks(); len(tasks) > 0 {
		names := make([]string, len(tasks))
		for i, x := range tasks {
			t.marked, names[i] = append(t.marked, x.GID), desk.OneLine(x.Name)
		}
		t.scope, t.markedName = app.AskScopeMarked, ansi.Truncate(strings.Join(names, " / "), 200, "…")
		in := app.AskInput{Scope: t.scope, Marked: t.marked, For: app.AskForCommand}
		if _, err := m.deps.App.Query().AskTarget(m.ctx, in); err != nil { // (too many, one of GitHub's)
			m.status = errText(m.lang, err)
			return nil
		}
	}
	if t.scope == "" {
		if m.status == "" {
			m.status = tHeadOnTask.In(m.lang)
		}
		return nil
	}
	return m.openAskWindow(t, "")
}

// askWithoutTask reports whether @ works with no task under the cursor: on a
// project of the sidebar, or a heading in the list of one.
func (m *Model) askWithoutTask() bool {
	if m.askReadyInSidebar() {
		return true
	}
	sc := m.currentScope()
	return m.onHeading() && sc.kind == scopeProject && sc.project != "" && sc.gh == nil
}

// openAskWindow opens the window about t, with value typed ("": nothing is being typed). A
// target with a chat goes on with it unless another row is chosen. Without [agent] it opens
// only while an agent watches.
func (m *Model) openAskWindow(t askTarget, value string) tea.Cmd {
	l := m.lang
	m.readAgentsNow()
	if len(m.agents.now.Here()) == 0 {
		if _, err := m.agentAsker(); err != nil { // (what @ did elsewhere before is s a)
			m.status = errText(l, err) + tPropsSep.In(l) + tAskWinAssignee.F(l, m.assigneeKeys())
			return nil
		}
		if value == "" && m.asks != nil && m.asks.running.Load() > 0 {
			m.status = tAskStillStopping.In(l)
			return nil
		}
	}
	w := &askWindow{chat: t.chat, last: map[app.AskScope]readmodel.AgentChat{}, gives: map[app.AskScope]string{},
		projects: map[app.AskScope][]string{}}
	w.needsOK, _ = m.deps.App.ApprovalRequired() // (true with an error)
	t.chat, t.turn, t.fixed = "", 0, false
	w.target = t
	m.askWin = w
	key := askOwnKey
	if w.chat != "" {
		if i := m.askRowOf(askGoOnKey); i >= 0 && m.askRows()[i].why == "" {
			w.cursor, key = i, askGoOnKey
		}
	}
	m.settleAskTo()
	if value == "" {
		return nil
	}
	return m.typeQuestion(key, value)
}

// assigneeKeys are the keys that change the assignee.
func (m *Model) assigneeKeys() string {
	if a, ok := m.actionByID("assignee"); ok && len(a.shortcut) > 0 {
		return a.shortcut[0]
	}
	return m.actionKey("change") + " a"
}

// actionByID is action id with the keys in force.
func (m *Model) actionByID(id string) (action, bool) {
	as := m.withBindings(m.actions())
	if i := slices.IndexFunc(as, func(a action) bool { return a.id == id }); i >= 0 {
		return as[i], true
	}
	return action{}, false
}

// askLast is the conversation 前の会話の続き goes on with: the one the window was opened
// from, or the newest of the same target and scope (ID "": none).
func (m *Model) askLast() readmodel.AgentChat {
	w := m.askWin
	s := w.target.scope
	if ch, ok := w.last[s]; ok {
		return ch
	}
	chats := m.deps.App.AgentChats(m.deps.Now)
	target := w.target.gid()
	ch, err := chats.Of(m.ctx, w.chat, s, target)
	if err != nil {
		ch = readmodel.AgentChat{}
		if id, err := chats.Latest(m.ctx, s, target); err == nil && id != "" {
			if got, err := chats.Get(m.ctx, id); err == nil {
				ch = got
			}
		}
	}
	w.last[s] = ch
	return ch
}

func (m *Model) askRows() []askRow {
	l := m.lang
	out := []askRow{{key: "n", label: tAskWinNext.In(l), question: true}, {key: "m", label: tAskWinMissing.In(l), question: true},
		{key: "r", label: tAskWinRisk.In(l), question: true}, {key: "s", label: tAskWinSum.In(l), question: true},
		{key: askOwnKey, label: tAskWinOwn.In(l)}}
	if ch := m.askLast(); ch.ID != "" {
		r := askRow{key: askGoOnKey, label: tAskWinGoOn.In(l),
			value: tAskWinTurnAt.F(l, len(ch.TurnList)+1, deskActivityTime(l, ch.UpdatedAt, m.deps.Now()))}
		if len(ch.TurnList) >= readmodel.MaxAgentChatTurns {
			r.why = tAskWinFull.F(l, readmodel.MaxAgentChatTurns)
		}
		out = append(out, r)
	}
	if r, ok := m.askToRow(); ok {
		out = append(out, r)
	}
	return out
}

func (m *Model) askRowOf(key string) int {
	return slices.IndexFunc(m.askRows(), func(r askRow) bool { return r.key == key })
}

// handleAskWindowKey takes the keys of the window while nothing is typed.
func (m *Model) handleAskWindowKey(key string) tea.Cmd {
	w, rows := m.askWin, m.askRows()
	w.cursor = clamp(w.cursor, 0, len(rows)-1)
	defer func() {
		if m.askWin == w {
			m.settleAskTo()
		}
	}()
	switch key {
	case "esc", "q":
		m.askWin = nil
	case "down", "j":
		w.cursor = min(w.cursor+1, len(rows)-1)
	case "up", "k":
		w.cursor = max(w.cursor-1, 0)
	case "tab":
		m.turnAskScope(1)
	case "shift+tab":
		m.turnAskScope(-1)
	case "enter":
		return m.chooseAskRow(rows[w.cursor])
	case askOwnKey:
		return m.typeQuestion(askOwnKey, "")
	default:
		if i := m.askRowOf(key); i >= 0 { // (chosen only: enter asks)
			w.cursor = i
			return nil
		}
		m.status = tMoreArrows.F(m.lang, key)
	}
	return nil
}

func (m *Model) chooseAskRow(r askRow) tea.Cmd {
	switch {
	case r.why != "":
		m.status = r.why
		return nil
	case r.question:
		return m.startAsk(m.askWin.target, r.label)
	case r.key == askToKey:
		return m.openAskTo()
	}
	return m.typeQuestion(r.key, "")
}

// typeQuestion opens the prompt in the row of key, with value typed.
func (m *Model) typeQuestion(key, value string) tea.Cmd {
	w := m.askWin
	w.cursor = max(0, m.askRowOf(key))
	m.settleAskTo()
	if value == "" {
		value = w.typed
	}
	w.typed = ""
	target := w.target
	if key == askGoOnKey {
		ch := m.askLast()
		target.chat, target.turn = ch.ID, len(ch.TurnList)+1
	}
	return m.openPrompt(promptState{mode: promptAsk, value: value, ask: target, // (its row in the window is its title)
		submit:     func(m *Model, p *promptState, question string) tea.Cmd { return m.startAsk(p.ask, question) },
		onTab:      func(m *Model) { m.turnAskScope(1) },
		onShiftTab: func(m *Model) { m.turnAskScope(-1) },
		onEsc:      (*Model).keepQuestion})
}

// keepQuestion keeps what is typed of a question when its input closes to choose whom to
// ask: it is typed again then.
func (m *Model) keepQuestion() {
	if m.askWin == nil {
		return
	}
	if _, ok := m.askToRow(); ok {
		m.askWin.typed = m.prompt.input.Value()
	}
}

// turnAskScope goes to the next scope (d 1) or the one before; not while going on with a
// conversation, whose scope is settled.
func (m *Model) turnAskScope(d int) {
	w := m.askWin
	if w == nil {
		return
	}
	ss := w.target.windowScopes()
	if len(ss) < 2 || m.prompt.mode == promptAsk && m.prompt.ask.chat != "" {
		return
	}
	i := slices.Index(ss, w.target.scope)
	w.target.scope = ss[(i+d+len(ss))%len(ss)]
	w.cursor = min(w.cursor, len(m.askRows())-1)
	m.settleAskTo()
	if m.prompt.mode == promptAsk {
		m.prompt.ask.scope = w.target.scope
	}
}

// askGives says what the agent gets in the scope chosen.
func (m *Model) askGives() string {
	w := m.askWin
	if s, ok := w.gives[w.target.scope]; ok {
		return s
	}
	s := m.countGives(w.target)
	w.gives[w.target.scope] = s
	return s
}

func (m *Model) countGives(t askTarget) string {
	l, q := m.lang, m.deps.App.Query()
	material := func() []string {
		res, err := q.AskText(m.ctx, l, app.AskInput{Task: t.task, Project: t.project, Scope: t.scope, Question: "?", For: app.AskForCommand, Now: m.deps.Now()})
		if err != nil {
			return nil
		}
		return res.Material.Tasks
	}
	parts := []string{tAskWinName.In(l)}
	if t.scope == app.AskScopeProject {
		tasks := len(material())
		if len(m.projectSectionsOf(t.project)) > 0 {
			parts = append(parts, tAskWinSections.In(l))
		}
		if tasks >= app.AskProjectMax {
			parts = append(parts, tAskWinTasksOver.F(l, app.AskProjectMax))
		} else {
			parts = append(parts, tAskWinTasks.N(l, tasks, tasks))
		}
		return strings.Join(parts, tAskWinJoin.In(l))
	}
	about := []string{t.task}
	if t.scope == app.AskScopeMarked {
		about = t.marked
		parts = append([]string{tAskWinTasks.N(l, len(about), len(about))}, parts...)
	}
	notes, subs, comments := false, false, 0
	for _, g := range about {
		r, err := q.ReadTask(m.ctx, g)
		if err != nil || r.Task == nil {
			continue
		}
		notes = notes || strings.TrimSpace(r.Task.Notes+r.Task.HTMLNotes) != ""
		subs = subs || len(r.Task.Subtasks) > 0
		for _, s := range r.Task.Stories {
			if s.Type == "comment" {
				comments++
			}
		}
	}
	if notes {
		parts = append(parts, tAskWinNotes.In(l))
	}
	under := 0
	if t.scope == app.AskScopeTree { // (those hung under it on this computer too)
		under = max(0, len(material())-1)
	}
	switch {
	case under >= app.AskTreeMax:
		parts = append(parts, tAskWinSubsOver.F(l, app.AskTreeMax))
	case subs || under > 0:
		parts = append(parts, tAskWinSubs.In(l))
	}
	if comments > 0 {
		parts = append(parts, tAskWinComments.N(l, comments, comments))
	}
	return strings.Join(parts, tAskWinJoin.In(l))
}

// projectSectionsOf are the sections of project g as the sidebar has them.
func (m *Model) projectSectionsOf(g string) []readmodel.SectionView {
	for _, s := range m.scopes {
		if s.kind == scopeProject && s.project == g {
			return s.sections
		}
	}
	return nil
}

// --- drawing ---

func (m *Model) askScopeName(s app.AskScope) string {
	l := m.lang
	switch s {
	case app.AskScopeTree:
		return tAskWinTree.In(l)
	case app.AskScopeProject:
		return tAskWinProject.In(l)
	case app.AskScopeMarked:
		return tAskWinMarked.F(l, len(m.askWin.target.marked))
	}
	return tAskWinTask.In(l)
}

// askScopeLines are the scopes as tabs after their label, on as many lines as they need.
func (m *Model) askScopeLines(w int) []string {
	ss := m.askWin.target.windowScopes()
	label := tAskWinScope.In(m.lang) + "  "
	indent := strings.Repeat(" ", ansi.StringWidth(label))
	lines := []string{m.st.dim.Render(label)}
	for _, s := range ss {
		on := -1
		if s == m.askWin.target.scope {
			on = 0
		}
		tab := m.tabLine([]string{m.askScopeName(s)}, on, nil, false)
		if on == 0 && !m.noColor { // (board 7-1: not as the tabs of a screen)
			tab = m.st.chipMark.Render("[" + m.askScopeName(s) + "]")
		}
		n := len(lines) - 1
		switch {
		case lines[n] == m.st.dim.Render(label) || lines[n] == indent:
			lines[n] += tab
		case ansi.StringWidth(lines[n])+1+ansi.StringWidth(tab) <= w:
			lines[n] += " " + tab
		default:
			lines = append(lines, indent+tab)
		}
	}
	return lines
}

// renderAskWindow draws the window over back.
func (m *Model) renderAskWindow(back string, bodyH int) string {
	w, l := m.askWin, m.lang
	r := m.windowSize(askWinWidth, bodyH)
	inner := max(1, r.w-4)
	rule := m.ruleLine(inner)
	typing := m.prompt.mode == promptAsk
	lines := append(m.askScopeLines(inner), rule)
	keep := -1
	ruled := false
	for i, x := range m.askRows() {
		if !ruled && (x.key == askGoOnKey || x.key == askToKey) {
			lines, ruled = append(lines, rule), true
		}
		if i == w.cursor {
			keep = len(lines)
		}
		if i == w.cursor && typing {
			m.prompt.input.SetWidth(max(5, inner-4))
			lines = append(lines, m.st.keyCap.Render(x.key)+"  "+strings.ReplaceAll(m.prompt.input.View(), "\x00", " "))
			continue
		}
		lines = append(lines, m.windowRowLine(windowRow{key: x.key, label: x.label, value: x.value, why: x.why}, 1, inner, i == w.cursor))
	}
	var foot []string
	if !ruled {
		foot = append(foot, rule) // (c's is over it: board 7-1)
	}
	foot = append(append(foot, m.wrapped(m.st.dim, tAskWinGives.F(l, m.askGives()), inner)...), rule)
	foot = append(foot, m.askToLines(inner)...)
	foot = append(foot, m.st.dim.Render(ansi.Truncate(tAskWinAssignee.F(l, m.assigneeKeys()), inner, "…")))
	room := r.maxH - 2
	if len(lines)+len(foot) <= room || room-len(foot) >= 4 {
		lines, w.top = m.scrolled(lines, w.top, keep, room-len(foot))
		lines = append(lines, foot...)
	} else { // (too low for both: the rows)
		lines, w.top = m.scrolled(lines, w.top, keep, room)
	}
	h := 0
	if r.alone {
		h = r.maxH
	}
	title := tAskWin.In(l)
	right := ""
	if n := r.w - ansi.StringWidth(title) - 10; n >= 4 {
		right = m.st.dim.Render(ansi.Truncate(one(w.target.name()), n, "…"))
	}
	return m.layWindow(back, m.box(title, right, lines, r.w, h, m.st.accent), r, bodyH)
}

// askWindowFooter are the keys of the window.
func (m *Model) askWindowFooter() [][2]string {
	l := m.lang
	ask, scope := [2]string{"enter", tFootAskSend.In(l)}, [2]string{"tab", tFootAskScope.In(l)}
	many := len(m.askWin.target.windowScopes()) > 1
	if m.prompt.mode == promptAsk {
		out := [][2]string{ask}
		if many && m.prompt.ask.chat == "" {
			out = append(out, scope)
		}
		return append(out, [2]string{"esc", tFootBack.In(l)})
	}
	out := [][2]string{{askOwnKey, tFootAskWord.In(l)}}
	if many {
		out = append(out, scope)
	}
	if rows := m.askRows(); m.askWin.cursor < len(rows) && rows[m.askWin.cursor].key == askToKey {
		ask[1] = tFootChoose.In(l)
	}
	return append(out, ask, [2]string{"esc", tFootStop.In(l)})
}
