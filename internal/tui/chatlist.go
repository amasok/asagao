package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The list of the conversations with the agent kept on this computer (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-tui.md 4 章): from the conversation's screen (all
// of them, tab for its target's) or from the space window. The keys and the drawing are in
// chatlistverbs.go.

// chatListScreen is the state of the list (overlayChatList).
type chatListScreen struct {
	// target is the target the list was opened for ("": from the space window, all of them);
	// all shows every conversation, not only target's.
	target string
	all    bool
	// fromAsk: opened from the conversation's screen, which esc goes back to.
	fromAsk bool
	// asks are the requests to the watching agents that have not ended, or whose end the user
	// has not seen (chatlistverbs.go): the rows above items, which are the
	// conversations but those an ask shown answers in. cursor is over both.
	asks  []chatAsk
	items []readmodel.AgentChatSummary
	// nTarget and nAll are how many rows are about target, and how many there are.
	nTarget, nAll int
	cursor, top   int
	err           error
	// query narrows the list (/), finding while it is typed.
	query   string
	finding bool
}

// openChatList opens the list of all the conversations, which tab narrows to target's ("":
// it does not), from the conversation's screen when fromAsk.
func (m *Model) openChatList(target string, fromAsk bool) tea.Cmd {
	m.chatList = chatListScreen{target: target, all: true, fromAsk: fromAsk}
	m.readAgentsNow()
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
	asks, all := chatAsks(m.agents.now.Requests, all)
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
