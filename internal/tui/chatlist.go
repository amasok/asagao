package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
)

// The list of the conversations with the agent kept on this computer (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-tui.md 4 章): l on the conversation's screen (that
// target's, tab for all) or , in the space menu (all). enter opens one on the
// conversation's screen, x deletes one once confirmed (it cannot be brought back).

// chatListScreen is the state of the list (overlayChatList).
type chatListScreen struct {
	// target is the target the list was opened for ("": from the menu, all of them);
	// all shows every conversation, not only target's.
	target string
	all    bool
	// fromAsk: opened from the conversation's screen, which esc goes back to.
	fromAsk bool
	// asks are the requests to the watching agents that have not ended, or whose end the user
	// has not seen (verbs: chatlistverbs.go): the rows above items, which are the
	// conversations but those an ask shown answers in. cursor is over both.
	asks  []chatAsk
	items []readmodel.AgentChatSummary
	// nTarget and nAll are how many rows are about target, and how many there are.
	nTarget, nAll int
	cursor, top   int
	confirm       bool // x was pressed: y deletes the conversation under the cursor
	err           error
	// query narrows the list (verbs: /), finding while it is typed.
	query   string
	finding bool
}

// openChatList opens the list of the conversations: target's ("" all of them), from the
// conversation's screen when fromAsk.
func (m *Model) openChatList(target string, fromAsk bool) tea.Cmd {
	m.chatList = chatListScreen{target: target, all: target == "" || m.verbs(), fromAsk: fromAsk}
	if m.verbs() {
		m.readAgentsNow()
	}
	m.loadChatList()
	m.openOverlay(overlayChatList)
	return nil
}

// loadChatList reads the conversations of the list again (at most readmodel.MaxAgentChats:
// they are read at once), the cursor kept on the same row number.
func (m *Model) loadChatList() {
	v := &m.chatList
	chats := m.deps.App.AgentChats(m.deps.Now)
	all, err := chats.List(m.ctx, readmodel.AgentChatFilter{})
	v.err = err
	asks, all := chatAsks(m.agents.now.Requests, all) // (none in classic: they are not read)
	v.asks, v.items, v.nAll, v.nTarget = nil, nil, len(asks)+len(all), 0
	for _, a := range asks {
		if v.target != "" && a.req.TargetGID == v.target {
			v.nTarget++
		}
		if (v.all || a.req.TargetGID == v.target) && m.chatMatches(a.summary()) {
			v.asks = append(v.asks, a)
		}
	}
	for _, c := range all {
		if v.target != "" && c.TargetGID == v.target {
			v.nTarget++
		}
		if (v.all || c.TargetGID == v.target) && m.chatMatches(c) {
			v.items = append(v.items, c)
		}
	}
	v.cursor = clamp(v.cursor, 0, max(0, v.rows()-1))
}

func (m *Model) handleChatListKey(key string) (tea.Model, tea.Cmd) {
	v := &m.chatList
	if v.confirm {
		v.confirm = false
		if key == "y" && v.cursor < len(v.items) {
			return m, m.deleteChat(v.items[v.cursor].ID)
		}
		return m, nil
	}
	switch key {
	case "esc", "q":
		m.closeChatList()
	case "j", "down":
		v.cursor = min(v.cursor+1, max(0, len(v.items)-1))
	case "k", "up":
		v.cursor = max(0, v.cursor-1)
	case "g", "home":
		v.cursor = 0
	case "G", "end":
		v.cursor = max(0, len(v.items)-1)
	case "tab":
		if v.target != "" {
			v.all = !v.all
			v.cursor, v.top = 0, 0
			m.loadChatList()
		}
	case "x":
		if v.cursor < len(v.items) {
			v.confirm = true
		}
	case "enter":
		if v.cursor < len(v.items) {
			return m, m.openChat(v.items[v.cursor].ID)
		}
	}
	return m, nil
}

// closeChatList closes the list, back to the conversation it was opened from.
func (m *Model) closeChatList() {
	m.closeOverlay(overlayChatList)
	if m.chatList.fromAsk && m.askView.phase == askAnswered {
		m.openOverlay(overlayAsk)
		m.countChats()
	}
	m.chatList = chatListScreen{}
}

// deleteChat deletes conversation id, and closes the conversation's screen when it shows
// it (nothing of it is left to go back to). The answers in it count as seen.
func (m *Model) deleteChat(id string) tea.Cmd {
	if err := m.deps.App.AgentChats(m.deps.Now).Delete(m.ctx, id); err != nil {
		m.status = tChatListDeleteError.F(m.lang, errText(m.lang, err))
		return nil
	}
	m.forgetRewritten(id)
	if m.askView.chatID == id && m.askView.phase == askAnswered {
		m.askView = askScreen{seq: m.askView.seq}
		m.chatList.fromAsk = false
	}
	m.status = tChatListDeleted.In(m.lang)
	seen := m.seeChat(id)
	m.loadChatList()
	return seen
}

// openChat shows conversation id on the conversation's screen, its last turn open. Its
// target's name is the one Asana's (or the desk's) cache has now, else the one kept.
func (m *Model) openChat(id string) tea.Cmd {
	ch, err := m.deps.App.AgentChats(m.deps.Now).Get(m.ctx, id)
	if err != nil {
		m.status = tChatListError.F(m.lang, errText(m.lang, err))
		m.loadChatList()
		return nil
	}
	t, err := m.keptTarget(ch.Scope, ch.TargetGID, ch.TargetName, ch.MarkedGIDs)
	if err != nil {
		m.status = tChatListError.F(m.lang, errText(m.lang, err))
		return nil
	}
	t.chat = ch.ID
	m.stopAsk()
	m.askView = askScreen{phase: askAnswered, seq: m.askView.seq + 1, target: t}
	m.showChat(ch)
	m.countChats()
	m.chatList = chatListScreen{}
	m.openOverlay(overlayAsk)
	return m.seeChat(ch.ID)
}

// keptTarget is what a conversation or a request kept is about: scope, gid, its name then and
// the marked tasks. The name is the one the cache has now, if it has it.
func (m *Model) keptTarget(kept, gid, name string, marked []string) (askTarget, error) {
	name = desk.OneLine(name)
	if kept == string(app.AskScopeMarked) { // (never read from outside: ParseAskScope refuses it)
		return askTarget{scope: app.AskScopeMarked, marked: marked, markedName: name, fixed: true}, nil
	}
	scope, err := app.ParseAskScope(kept)
	if err != nil {
		return askTarget{}, err
	}
	if scope == app.AskScopeProject {
		t := askTarget{scope: scope, project: gid, projectName: name, fixed: true}
		for _, s := range m.scopes {
			if s.kind == scopeProject && s.project == gid && s.name != "" {
				t.projectName = desk.OneLine(s.name)
			}
		}
		return t, nil
	}
	if r, err := m.deps.App.Query().ReadTask(m.ctx, gid); err == nil && r.Task != nil {
		return askTaskTarget(r.Task.TaskSummary, scope), nil
	}
	return askTarget{scope: scope, task: gid, taskName: name}, nil
}

// chatListFooter are the keys of the list for the footer.
func (m *Model) chatListFooter() [][2]string {
	l, v := m.lang, &m.chatList
	if m.verbs() {
		return m.chatListVerbsFooter()
	}
	if v.confirm {
		return [][2]string{{"y", tFootDelete.In(l)}, {"n", tFootBack.In(l)}}
	}
	out := [][2]string{{"j/k", tFootMove.In(l)}}
	if len(v.items) > 0 {
		out = append(out, [2]string{"enter", tFootOpenProject.In(l)}, [2]string{"x", tFootDelete.In(l)})
	}
	if v.target != "" {
		out = append(out, [2]string{"tab", tFootChatScope.In(l)})
	}
	return append(out, [2]string{"esc", tFootClose.In(l)})
}

func (m *Model) renderChatList(w, h int) string {
	if m.verbs() {
		return m.renderChatListVerbs(w, h)
	}
	inner, l, v := max(10, w-4), m.lang, &m.chatList
	title := tChatListTitleAll.F(l, v.nAll)
	if v.target != "" {
		title = tChatListTitle.F(l, v.nTarget, v.nAll)
	}
	var head []string
	if v.confirm && v.cursor < len(v.items) {
		head = append(head, m.st.today.Render(tChatListDeleteAsk.N(l, v.items[v.cursor].Turns, v.items[v.cursor].Turns)), "")
	}
	if v.err != nil {
		head = append(head, m.st.errorText.Render(ansi.Truncate(tChatListError.F(l, errText(l, v.err)), inner, "…")))
	}
	foot := []string{"", m.st.dim.Render(ansi.Truncate(tChatListNote.In(l), inner, "…"))}
	rows := max(1, overlayRows(h)-len(head)-len(foot))
	var body []string
	if len(v.items) == 0 && v.err == nil {
		body = append(body, m.st.dim.Render(tChatListEmpty.In(l)))
	}
	if v.cursor < v.top {
		v.top = v.cursor
	} else if v.cursor >= v.top+rows {
		v.top = v.cursor - rows + 1
	}
	v.top = clamp(v.top, 0, max(0, len(v.items)-1))
	for i := v.top; i < len(v.items) && i < v.top+rows; i++ {
		state := itemPlain // the bar and the background (openspec tui-charm design-3.md 2 章)
		if i == v.cursor {
			state = itemSelected
		}
		body = append(body, m.renderItem([]string{m.chatListRow(v.items[i])}, inner, state)...)
	}
	lines := append(append(head, body...), foot...)
	return m.pane(title, lines, w, h, true)
}

// chatListRow is a conversation's line: its last turn's time, scope, target, number of
// turns and the head of its last question.
func (m *Model) chatListRow(c readmodel.AgentChatSummary) string {
	l := m.lang
	scope, err := app.ParseAskScope(c.Scope)
	word := chatScopeName(l, c)
	if err == nil {
		word = askScopeWord(l, scope)
	}
	name := desk.OneLine(c.TargetName)
	if name == "" {
		name = oneline.String(c.TargetGID)
	}
	wide := 0 // (the widest scope's word, so that the columns line up)
	for _, s := range []app.AskScope{app.AskScopeTask, app.AskScopeTree, app.AskScopeProject} {
		wide = max(wide, ansi.StringWidth(askScopeWord(l, s)))
	}
	return fmt.Sprintf("%s  %s  %s  %s  %s", chatListTime(c.UpdatedAt), padRight(ansi.Truncate(word, wide, "…"), wide),
		padRight(ansi.Truncate(name, 24, "…"), 24), padRight(tChatListTurns.N(l, c.Turns, c.Turns), 8),
		oneline.String(c.LastQuestion))
}

// chatListTime is RFC 3339 time s as the list shows it ("12-15 10:24", local time).
func chatListTime(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return oneline.String(s)
	}
	return t.Local().Format("01-02 15:04")
}
