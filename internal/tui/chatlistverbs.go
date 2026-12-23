package tui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The list of the conversations in verbs (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs design-5.md
// 4 章, board 7-5): a table, found by the name asked about and the last question with /, and
// d deletes once asked. What it reads and deletes is chatlist.go's.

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
	last := max(0, len(v.items)-1)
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
		if v.cursor < len(v.items) {
			return m.openChat(v.items[v.cursor].ID)
		}
		return nil
	}
	switch m.commandFor(screenChatList, key) {
	case cmdFind:
		v.finding = true
	case cmdOtherTab:
		m.turnChatList()
	case cmdDiscard:
		if v.cursor < len(v.items) {
			m.askDeleteChat(v.items[v.cursor])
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
	}, do: func(m *Model) tea.Cmd {
		m.deleteChat(c.ID)
		return nil
	}}
}

// chatListVerbsFooter are the keys of the list in verbs (board 7-5).
func (m *Model) chatListVerbsFooter() [][2]string {
	l, v := m.lang, &m.chatList
	if v.finding {
		return [][2]string{{"↑ ↓", tFootMove.In(l)}, {"enter", tFootChoose.In(l)}, {"esc", tFootBack.In(l)}}
	}
	var out [][2]string
	if len(v.items) > 0 {
		out = append(out, [2]string{"enter", tFootOpenProject.In(l)}, [2]string{"/", tFootFind.In(l)}, [2]string{"d", tFootDelete.In(l)})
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
// a hundred), what a time and a scope need at least.
func chatColumns(l i18n.Lang, w int) [5]int {
	scope := 0
	for _, t := range []i18n.Text{tChatsTask, tChatsTree, tChatsProject} {
		scope = max(scope, ansi.StringWidth(t.In(l)))
	}
	when := max(w*14/100, ansi.StringWidth(tYesterdayAt.F(l, "15:04"))+2, 13)
	scope = max(w*14/100, scope+2)
	turns := max(w*8/100, ansi.StringWidth(tChatsTurns.In(l))+2)
	if w-when-scope-turns < 16 { // (too narrow for all: whose it is and what was asked)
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
	note := m.wrapped(m.st.dim, tChatsHere.In(l), inner)
	room := h - 2 - len(lines) - len(note) - 1
	if room < 4 { // (too low: the rows)
		note, room = nil, h-2-len(lines)
	}
	widths := chatColumns(l, inner)
	var body []string
	switch {
	case len(v.items) == 0 && v.err != nil:
	case len(v.items) == 0 && v.query != "":
		body = append(body, m.st.dim.Render(tChatsNoMatch.In(l)))
	case len(v.items) == 0:
		body = append(body, m.st.dim.Render(tChatListEmpty.In(l)))
	default:
		head := chatTableLine([5]string{tChatsWhen.In(l), tChatsWith.In(l), tChatsScope.In(l), tChatsTurns.In(l), tChatsLast.In(l)}, widths)
		body = append(body, m.st.dim.Bold(true).Underline(true).Render(head))
		rows := max(1, (room-1)/2) // (a thin line under each)
		v.top = clamp(clamp(v.top, v.cursor-rows+1, v.cursor), 0, max(0, len(v.items)-rows))
		for i := v.top; i < len(v.items) && i < v.top+rows; i++ {
			body = append(body, m.chatTableRow(v.items[i], i == v.cursor, widths, inner), m.ruleLine(inner))
		}
		if left := len(v.items) - v.top - rows; left > 0 { // (in place of the last thin line)
			body[len(body)-1] = m.st.dim.Render(tMoreMore.F(l, left))
		}
	}
	for len(note) > 0 && len(body) <= room {
		body = append(body, "")
	}
	return m.boxPane(append(append(lines, body...), note...), w, h, true)
}

func (m *Model) chatTableRow(c readmodel.AgentChatSummary, cursor bool, widths [5]int, inner int) string {
	when := m.st.text().Bold(true).Render(dayTime(m.lang, c.UpdatedAt, m.deps.Now()))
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
