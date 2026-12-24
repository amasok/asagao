package tui

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// The proposals of a turn in verbs (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs design-5.md 3 章,
// board 7-3): a makes the marked ones (or the cursor's) once asked, e writes the name and
// the text again in the editor, d takes one off this screen only. What may be made, and
// where, is told by app.Proposals as in classic (proposals.go).

const proposalsWide = 100 // the least width the text is beside the list at

// proposalAskNames is how many names the question before making them says.
const proposalAskNames = 5

// proposalEditorMsg is proposal n of the screen opened at seq, back from the editor.
type proposalEditorMsg struct {
	seq, n int
	turn   int
	path   string
	err    error
}

// shownProposals are the proposals not taken off the screen.
func (m *Model) shownProposals() []app.ProposalState {
	var out []app.ProposalState
	for _, st := range m.proposals.tp.Items {
		if !m.proposals.dropped[st.N] {
			out = append(out, st)
		}
	}
	return out
}

// cursorProposal is the proposal under the cursor (nil: none).
func (m *Model) cursorProposal() *app.ProposalState {
	items := m.shownProposals()
	if i := m.proposals.cursor; i >= 0 && i < len(items) {
		return &items[i]
	}
	return nil
}

// chosenProposals are the marked proposals, or the one under the cursor when none is.
func (m *Model) chosenProposals() []app.ProposalState {
	if picked := m.pickedProposals(); len(picked) > 0 {
		return picked
	}
	if st := m.cursorProposal(); st != nil {
		return []app.ProposalState{*st}
	}
	return nil
}

// handleProposalVerbs takes the keys of the screen in verbs.
func (m *Model) handleProposalVerbs(key string) tea.Cmd {
	v := &m.proposals
	if v.applying {
		return nil
	}
	if v.full {
		switch key {
		case "esc", "q", "enter":
			v.full, v.fullOffset = false, 0
		default:
			v.fullOffset = max(0, scrollTo(v.fullOffset, key, m.overlayHeight()))
		}
		return nil
	}
	items := m.shownProposals()
	last := max(0, len(items)-1)
	st := m.cursorProposal()
	switch key {
	case "?":
		m.openHelpOver(overlayProposals)
		return nil
	case "esc", "q":
		m.closeProposals()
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
	}
	cmd := m.commandFor(screenProposals, key)
	if cmd == cmdApprove || cmd == cmdDiscard { // (pressed again: it is about another now)
		if d := m.deps.Now().Sub(v.settledAt); d >= 0 && d < confirmSettle {
			return nil
		}
	}
	switch cmd {
	case cmdPick:
		if st == nil {
			return nil
		}
		if !pickable(*st) {
			m.status = tPropsCannotPick.F(m.lang, m.proposalWhyNot(*st))
			return nil
		}
		v.picked[st.N] = !v.picked[st.N]
	case cmdPickAll:
		m.pickAllProposals(items)
	case cmdApprove:
		m.askProposals()
	case cmdDiscard:
		m.dropProposals()
	case cmdEdit:
		if st != nil {
			return m.openProposalEdit(*st)
		}
	case cmdFull:
		if st != nil {
			v.full, v.fullOffset = true, 0
		}
	default:
		if s := m.movedScreenKey(screenProposals, key); s != "" {
			m.status = s
		} else if d, ok := pageDelta(key, max(1, m.overlayHeight()/4), max(1, m.overlayHeight()/2)); ok {
			v.cursor = clamp(v.cursor+d, 0, last)
		}
	}
	return nil
}

// scrollTo is the line offset key goes to from off in a text, page lines at a time.
func scrollTo(off int, key string, page int) int {
	switch key {
	case "j", "down":
		return off + 1
	case "k", "up":
		return off - 1
	case "g", "home":
		return 0
	}
	d, _ := pageDelta(key, 10, page)
	return off + d
}

// pickAllProposals marks all that may be made and are not yet; all marked, it unmarks them.
func (m *Model) pickAllProposals(items []app.ProposalState) {
	v := &m.proposals
	var can []int
	all := true
	for _, st := range items {
		if pickable(st) && len(st.Applied) == 0 {
			can = append(can, st.N)
			all = all && v.picked[st.N]
		}
	}
	for _, n := range can {
		v.picked[n] = !all
	}
}

// askProposals asks before making the proposals chosen.
func (m *Model) askProposals() {
	l := m.lang
	list := m.chosenProposals()
	for _, st := range list { // (only the cursor's can be one: the marked ones can be made)
		if !pickable(st) {
			m.status = tPropsCannotPick.F(l, m.proposalWhyNot(st))
			return
		}
	}
	if len(list) == 0 {
		return
	}
	what, note := m.proposalsWhat(list)
	var lines []string
	for i, st := range list {
		if i == proposalAskNames && len(list) > proposalAskNames+1 {
			lines = append(lines, "  "+tWaitMoreItems.F(l, len(list)-i))
			break
		}
		lines = append(lines, "  "+ansi.Truncate(m.proposalName(st), confirmWidth-8, "…"))
	}
	lines = append(lines, "", tPropAskWhat.F(l, what))
	if note != "" {
		lines = append(lines, m.st.today.Render(strings.TrimSpace(note)))
	}
	m.waiting.ask = &waitAsk{title: tPropAskTitle.N(l, len(list), len(list)), lines: lines,
		do: func(m *Model) tea.Cmd { return m.applyProposals(list) }}
}

// dropProposals takes the proposals chosen off the screen: the conversation keeps them.
func (m *Model) dropProposals() {
	v := &m.proposals
	list := m.chosenProposals()
	if len(list) == 0 {
		return
	}
	for _, st := range list {
		v.dropped[st.N] = true
		delete(v.picked, st.N)
		if w, ok := m.rewritten[proposalTurn{chat: v.tp.Chat.ID, turn: v.tp.Turn}]; ok {
			w.dropped[st.N] = true
		}
	}
	v.settledAt = m.deps.Now()
	left := len(m.shownProposals())
	v.cursor = clamp(v.cursor, 0, max(0, left-1))
	if left == 0 {
		m.closeProposals()
	}
	m.status = tPropDropped.N(m.lang, len(list), len(list))
}

// openProposalEdit opens st in the editor: a subtask's name, then its notes; a note whole.
func (m *Model) openProposalEdit(st app.ProposalState) tea.Cmd {
	l := m.lang
	if !pickable(st) {
		m.status = tPropsCannotPick.F(l, m.proposalWhyNot(st))
		return nil
	}
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(l)
		return nil
	}
	path, err := writeTemp("asagao-proposal-*.md", m.proposalDoc(st)+"\n")
	if err != nil {
		m.status = tEditStartError.F(l, errText(l, err))
		return nil
	}
	seq, turn := m.proposals.seq, m.proposals.tp.Turn
	return m.runEditor(path, func(err error) tea.Msg {
		return proposalEditorMsg{seq: seq, turn: turn, n: st.N, path: path, err: err}
	})
}

// proposalDoc is st as the editor has it.
func (m *Model) proposalDoc(st app.ProposalState) string {
	text := strings.TrimSpace(m.proposalText(st))
	if st.Kind == agentchat.KindMemo {
		return text
	}
	if text == "" {
		return m.proposalName(st)
	}
	return m.proposalName(st) + "\n\n" + text
}

// onProposalEditor takes what was written in the editor. What cannot be taken stays in its
// file, and where is said.
func (m *Model) onProposalEditor(msg proposalEditorMsg) {
	l, v := m.lang, &m.proposals
	kept := func(why string) { m.sayLeft(tPropBodyKept.F(l, why, msg.path)) }
	if msg.err != nil {
		kept(tEditEditorError.F(l, errText(l, msg.err)))
		return
	}
	var st *app.ProposalState
	if m.showing(overlayProposals) && v.seq == msg.seq && v.tp.Turn == msg.turn {
		for i := range v.tp.Items {
			if v.tp.Items[i].N == msg.n && !v.dropped[msg.n] {
				st = &v.tp.Items[i]
			}
		}
	}
	if st == nil {
		kept(tPropGone.In(l))
		return
	}
	f, err := os.Open(msg.path)
	if err != nil {
		m.sayLeft(tEditUnreadable.F(l, errText(l, err), msg.path))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxApvDoc+1))
	switch {
	case err != nil:
		kept(errText(l, err))
		return
	case len(raw) > maxApvDoc:
		kept(tApvDocTooBig.F(l, maxApvDoc>>10))
		return
	case !utf8.Valid(raw):
		kept(tPropNotText.In(l))
		return
	}
	doc := strings.TrimSpace(string(raw))
	if doc == strings.TrimSpace(m.proposalDoc(*st)) {
		_ = os.Remove(msg.path)
		m.status = tUnsentSameText.In(l)
		return
	}
	name, body := "", doc
	if st.Kind != agentchat.KindMemo {
		name, body, _ = strings.Cut(doc, "\n")
		if n := utf8.RuneCountInString(desk.OneLine(agentchat.Clean(name))); n > agentchat.MaxName { // (not cut unsaid)
			kept(tPropNameLong.F(l, agentchat.MaxName, n))
			return
		}
		if name = agentchat.Name(name); name == "" {
			kept(tPropNoName.In(l))
			return
		}
	}
	if body, err = app.CheckBody(st.Kind, body); err != nil {
		kept(i18n.Message(l, err))
		return
	}
	w := m.rewrittenOf(v.tp.Chat.ID, v.tp.Turn) // (its maps are the screen's, unless they were forgotten meanwhile)
	if name != "" {
		v.names[st.N], w.names[st.N] = name, name
	}
	v.bodies[st.N], w.bodies[st.N] = body, body
	w.fixed(*st)
	_ = os.Remove(msg.path)
	m.status = tPropFixed.F(l, st.N)
}

// proposalsMade is what Apply did, in verbs: the screen stays with those made marked, until
// none is left to make; then the place they were made at is shown.
func (m *Model) proposalsMade(res app.ApplyResult) tea.Cmd {
	v := &m.proposals
	v.applying, v.settledAt = false, m.deps.Now()
	said := m.proposalsResult(res)
	m.status = said
	if len(res.Made) == 0 {
		return nil
	}
	for _, mk := range res.Made {
		delete(v.picked, mk.N)
	}
	if tp, err := m.deps.App.Proposals(m.deps.Now, m.lang).Read(m.ctx, v.tp.Chat.ID, v.tp.Turn, true); err == nil {
		v.tp = tp
	} else {
		m.status = said + tPropsSep.In(m.lang) + tPropsReadError.F(m.lang, errText(m.lang, err))
		return m.reloadShown()
	}
	for _, st := range m.shownProposals() {
		if st.Placeable && len(st.Applied) == 0 {
			return m.reloadShown()
		}
	}
	at, name := "", ""
	for _, st := range v.tp.Items { // (the task the first of them was made at)
		if st.N == res.Made[0].N && !st.PlaceSection && (st.Place != "" || v.tp.Chat.Scope != string(app.AskScopeProject)) {
			at, name = st.PlaceGID, desk.OneLine(st.PlaceName)
		}
	}
	unkept := false // (closing would lose it)
	for _, tn := range m.askView.turns {
		unkept = unkept || tn.notKept != nil
	}
	if at == "" || unkept {
		m.closeProposals()
		return m.reloadShown()
	}
	m.closeOverlay(overlayProposals)
	m.proposals = proposalsScreen{}
	m.closeAsk()
	var open tea.Cmd
	if app.LocalOnly(at) {
		m.detail.tab = tabTalk
		open = m.openTaskDetail(at)
		m.detail.pinned = true // (whatever is selected in the list read again)
	} else {
		open = m.openAnchor(at, name)
	}
	m.status = said
	return tea.Batch(m.reloadShown(), open)
}

// proposalVerbsFooter are the keys of the screen in verbs (board 7-3).
func (m *Model) proposalVerbsFooter() [][2]string {
	l, v := m.lang, &m.proposals
	switch {
	case v.applying:
		return nil
	case v.full:
		return [][2]string{{"ctrl+d/u", tFootScroll.In(l)}, {"esc", tFootBack.In(l)}}
	}
	return [][2]string{{"a", tPropAccept.In(l)}, {"e", tFootFix.In(l)}, {"d", tFootDrop.In(l)}, {"V", tFootMark.In(l)},
		{"*", tFootMarkAll.In(l)}, {"?", tFootHelp.In(l)}}
}

// --- drawing ---

// renderProposalVerbs draws the screen in w×h: the proposals, and the text of the one under
// the cursor beside them (below them on a narrow terminal).
func (m *Model) renderProposalVerbs(w, h int) string {
	l, v := m.lang, &m.proposals
	items := m.shownProposals()
	v.cursor = clamp(v.cursor, 0, max(0, len(items)-1))
	if v.full && v.cursor < len(items) {
		return m.renderProposalFull(items[v.cursor], w, h)
	}
	title := tPropPane.In(l)
	if w >= proposalsWide {
		left := w * 10 / 19
		return lipgloss.JoinHorizontal(lipgloss.Top,
			m.titledPane(title, "", "", m.proposalList(items, left-4, h-3), left, h, true),
			m.proposalSide(items, w-left, h))
	}
	if h < 16 { // (too low for both)
		return m.titledPane(title, "", "", m.proposalList(items, w-4, h-3), w, h, true)
	}
	top := h * 6 / 10
	return lipgloss.JoinVertical(lipgloss.Left, m.titledPane(title, "", "", m.proposalList(items, w-4, top-3), w, top, true),
		m.proposalSide(items, w, h-top))
}

// proposalList is the list, inner wide and room high.
func (m *Model) proposalList(items []app.ProposalState, inner, room int) []string {
	l, v := m.lang, &m.proposals
	var head, foot []string
	if v.tp.MaterialErr != "" {
		head = append(head, m.wrapped(m.st.errorText, oneline.String(v.tp.MaterialErr), inner)...)
	}
	if n := v.tp.BadLines + v.tp.UnknownKinds + v.tp.Skipped + v.tp.Over; n > 0 {
		head = append(head, m.st.dim.Render(tPropsSkipped.F(l, n)))
	}
	if note := m.wrapped(m.st.dim, tPropNote.In(l), inner); room-len(head)-len(note)-1 >= 4 {
		foot = append([]string{""}, note...)
	}
	free := room - len(head) - len(foot)
	apart := 3*len(items)-1 <= free // (a blank between them when all fit so)
	rows := max(1, (free-1)/2)      // (two lines each, one for how many are left)
	v.top = clamp(clamp(v.top, v.cursor-rows+1, v.cursor), 0, max(0, len(items)-rows))
	lines := head
	marks := len(m.pickedProposals()) > 0
	for i := v.top; i < len(items) && i < v.top+rows; i++ {
		if apart && i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.proposalRow(items[i], i == v.cursor, marks, inner)...)
	}
	if left := len(items) - v.top - rows; left > 0 {
		lines = append(lines, m.st.dim.Render("  "+tMoreMore.F(l, left)))
	}
	for len(foot) > 0 && len(lines) < room-len(foot) { // (at the bottom)
		lines = append(lines, "")
	}
	return append(lines, foot...)
}

// proposalRow are st's two lines: its name with what becomes of it, and where it goes (or
// why it cannot be made).
func (m *Model) proposalRow(st app.ProposalState, cursor, marks bool, inner int) []string {
	l, cw := m.lang, max(4, inner-2)
	chip := ""
	picked := m.proposals.picked[st.N] && pickable(st)
	switch {
	case picked, cursor && !marks && pickable(st) && len(st.Applied) == 0:
		chip = m.chip(tPropTake.In(l), chipUnsent)
	case len(st.Applied) > 0:
		chip = m.chip(tPropsMade.In(l), chipDim)
	}
	mark := m.st.dim.Render(markOpen)
	switch {
	case !pickable(st):
		mark = m.st.errorText.Render("✗")
	case picked:
		mark = m.picked()
	}
	second := m.st.dim.Render("  " + m.proposalWhere(st))
	if !pickable(st) {
		second = m.st.errorText.Render("  " + m.proposalWhyNot(st))
	}
	state := itemPlain
	if cursor {
		state = itemSelected
	}
	return m.renderItem([]string{waitingFirst(mark+" "+m.waitingName(m.proposalName(st), cursor), chip, cw), second}, inner, state)
}

// proposalWhere is what st becomes, and where.
func (m *Model) proposalWhere(st app.ProposalState) string {
	l, kind := m.lang, m.proposalKind(st)
	name := desk.OneLine(st.PlaceName)
	if name == "" {
		name = oneline.String(st.PlaceGID)
	}
	project := m.proposals.tp.Chat.Scope == string(app.AskScopeProject)
	switch {
	case project && (st.Place == "" || st.PlaceSection):
		return tPropTask.F(l, kind, name)
	case app.LocalOnly(st.PlaceGID):
		return kind + " " + m.proposalPlace(st)
	case st.Kind == agentchat.KindMemo:
		return tPropThread.F(l, kind, name)
	}
	return tPropUnder.F(l, kind, name)
}

// proposalSide is the pane of the text of the proposal under the cursor.
func (m *Model) proposalSide(items []app.ProposalState, w, h int) string {
	l, v, inner := m.lang, &m.proposals, max(1, w-4)
	if v.cursor >= len(items) {
		return m.titledPane("", "", "", nil, w, h, false)
	}
	st := items[v.cursor]
	lines := m.wrapped(m.st.text().Bold(true), m.proposalName(st), inner)
	text := m.proposalText(st)
	if st.Kind == agentchat.KindMemo { // (its first line is the name above)
		_, text, _ = strings.Cut(text, "\n")
	}
	if text = strings.TrimSpace(text); text != "" {
		lines = append(lines, "")
		for _, s := range strings.Split(text, "\n") {
			lines = append(lines, wrapLines(s, inner)...)
		}
	} else if st.Kind != agentchat.KindMemo {
		lines = append(lines, "", m.st.dim.Render(tPropsNoText.In(l)))
	}
	var values, foot []string
	if st.Kind != agentchat.KindMemo { // (as the local task made is: desk.DefaultAssignee)
		label := max(ansi.StringWidth(tPropDue.In(l)), ansi.StringWidth(tPropWho.In(l))) + 4
		values = append(values, "", m.st.dim.Render(padRight(tPropDue.In(l), label))+tPropNone.In(l),
			m.st.dim.Render(padRight(tPropWho.In(l), label))+tPropMe.In(l))
	}
	if pickable(st) {
		foot = append([]string{""}, m.wrapped(m.st.dim, tPropFixHere.In(l), inner)...)
	}
	room := h - 3
	if room-len(values)-len(foot) < 3 {
		values, foot = nil, nil
	}
	lines, _ = m.scrolled(lines, 0, -1, room-len(values)-len(foot)) // (whole with enter)
	lines = append(lines, values...)
	for len(foot) > 0 && len(lines) < room-len(foot) { // (at the bottom)
		lines = append(lines, "")
	}
	return m.titledPane(tPropsBody.F(l, st.N), "", "", append(lines, foot...), w, h, false)
}
