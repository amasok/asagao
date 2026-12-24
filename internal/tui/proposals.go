package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Picking the proposals of a turn and making them locally (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-tui.md 3 章, design-proposals.md): p on the
// conversation's screen opens the open turn's proposals, none picked. space picks one
// (not one marked ✗: where it goes is not in the conversation's material), A all, e
// writes the name of the one under the cursor again, v shows it in full; enter asks
// (y/n) and makes those picked through app.Proposals.Apply (as tui), then goes back to
// the conversation and says the gids made. Nothing is sent to Asana.

// proposalsBodyLines is how many lines of the text of the proposal under the cursor the
// screen shows below the list.
const proposalsBodyLines = 6

// proposalsScreen is the state of the proposals' screen (overlayProposals).
type proposalsScreen struct {
	// seq is the question's screen's seq when opened (a result for another is dropped).
	seq        int
	tp         app.TurnProposals
	picked     map[int]bool   // by the proposal's number
	names      map[int]string // the names written again (e), by number
	bodies     map[int]string // verbs: the texts written again, whole (app.ApplyInput.Bodies)
	dropped    map[int]bool   // verbs: those taken off this screen
	settledAt  time.Time      // verbs: a and d are not taken for confirmSettle from here
	cursor     int
	top        int
	confirm    bool // enter was pressed: y makes those picked
	applying   bool // being made: told how it went, then back to the conversation
	full       bool // v: the proposal under the cursor in full
	fullOffset int
}

// proposalsAppliedMsg is what Apply did with in for the screen opened at seq.
type proposalsAppliedMsg struct {
	seq int
	in  app.ApplyInput
	res app.ApplyResult
	err error
}

// turnProposals is how many proposals turn tn's answer has, and where they come from.
func turnProposals(tn *askTurn) (int, agentchat.Source) {
	if tn == nil || tn.err != nil {
		return 0, ""
	}
	p := agentchat.Parse(tn.answer)
	return len(p.Proposals), p.Source
}

// askCanPick: p opens the proposals of the open turn (it has some, and it is kept).
func (m *Model) askCanPick() bool {
	v := &m.askView
	tn := v.openTurn()
	n, _ := turnProposals(tn)
	return n > 0 && v.chatID != "" && tn.notKept == nil
}

// openProposals is p: the open turn's proposals, read and checked again now.
func (m *Model) openProposals() tea.Cmd {
	v := &m.askView
	tn := v.openTurn()
	if tn == nil || tn.err != nil {
		return nil
	}
	if n, _ := turnProposals(tn); n == 0 {
		m.status = tPropsNone.In(m.lang)
		return nil
	}
	if v.chatID == "" || tn.notKept != nil {
		m.status = tPropsNotKept.In(m.lang)
		return nil
	}
	tp, err := m.deps.App.Proposals(m.deps.Now, m.lang).Read(m.ctx, v.chatID, tn.seq, true)
	if err != nil {
		m.status = tPropsReadError.F(m.lang, errText(m.lang, err))
		return nil
	}
	if len(tp.Items) == 0 {
		m.status = tPropsNone.In(m.lang)
		return nil
	}
	m.proposals = proposalsScreen{seq: v.seq, tp: tp, picked: map[int]bool{}, names: map[int]string{},
		bodies: map[int]string{}, dropped: map[int]bool{}}
	if m.verbs() {
		w := m.rewrittenOf(v.chatID, tn.seq)
		m.proposals.names, m.proposals.bodies = w.names, w.bodies
	}
	m.openOverlay(overlayProposals)
	return nil
}

// proposalTurn is a turn of a conversation, by the conversation's id.
type proposalTurn struct {
	chat string
	turn int
}

// rewritten are the names and texts of a turn's proposals written again, by number.
type rewritten struct {
	names, bodies map[int]string
	// What tells whether one would be lost if asagao ended (unmade): as the answer wrote it,
	// as it was last made, and whether it was taken off the screen since it was written (d).
	was, made map[int]proposalWords
	dropped   map[int]bool
}

// proposalWords is a proposal's name and text, as they are written again.
type proposalWords struct{ name, body string }

// fixed notes that st was just written again.
func (w rewritten) fixed(st app.ProposalState) {
	delete(w.dropped, st.N)
	if body, err := app.CheckBody(st.Kind, strings.TrimSpace(termsafe.String(st.Text))); err == nil {
		was := proposalWords{body: body}
		if st.Kind != agentchat.KindMemo {
			was.name = agentchat.Name(desk.OneLine(st.Name))
		}
		w.was[st.N] = was
	}
}

// madeWith notes that proposal n was made with what in says (a proposal not written again
// is not in it: harmless).
func (w rewritten) madeWith(in app.ApplyInput, n int) {
	w.made[n] = proposalWords{name: in.Names[n], body: in.Bodies[n]}
}

// unmade reports whether one written again is neither made as it is now, nor back to what
// the answer wrote, nor taken off the screen.
func (w rewritten) unmade() bool {
	for _, of := range []map[int]string{w.names, w.bodies} {
		for n := range of {
			now := proposalWords{name: w.names[n], body: w.bodies[n]}
			if made, ok := w.made[n]; w.dropped[n] || ok && now == made || now == w.was[n] {
				continue
			}
			return true
		}
	}
	return false
}

// forgetRewritten forgets what was written again for the proposals of conversation chat,
// which is gone.
func (m *Model) forgetRewritten(chat string) {
	maps.DeleteFunc(m.rewritten, func(k proposalTurn, _ rewritten) bool { return k.chat == chat })
}

// chatsGoneMsg are the conversations of m.rewritten that are gone.
type chatsGoneMsg struct{ chats []string }

// findChatsGone looks, at each deskTick, whether the conversations of the proposals written
// again are still there: another process may have deleted one, and deleting one does not
// raise the desk's revision. Nothing is read when none was written again.
func (m *Model) findChatsGone() tea.Cmd {
	ids := map[string]bool{}
	for k, w := range m.rewritten {
		if len(w.names)+len(w.bodies) > 0 { // (else its screen was only opened)
			ids[k.chat] = true
		}
	}
	if len(ids) == 0 || m.deps.App == nil {
		return nil
	}
	chats, ctx := m.deps.App.AgentChats(m.deps.Now), m.ctx
	return m.background(func() tea.Msg {
		there, err := chats.List(ctx, readmodel.AgentChatFilter{})
		if err != nil {
			return nil // (looked at again at the next tick)
		}
		for _, ch := range there {
			delete(ids, ch.ID)
		}
		if len(ids) == 0 {
			return nil
		}
		return chatsGoneMsg{chats: slices.Collect(maps.Keys(ids))}
	})
}

// rewrittenOf is what was written again for turn of chat. It stays until asagao closes
// (verbs): leaving the screen does not throw away what the user wrote.
func (m *Model) rewrittenOf(chat string, turn int) rewritten {
	k := proposalTurn{chat: chat, turn: turn}
	w, ok := m.rewritten[k]
	if !ok {
		w = rewritten{names: map[int]string{}, bodies: map[int]string{}, was: map[int]proposalWords{},
			made: map[int]proposalWords{}, dropped: map[int]bool{}}
		if m.rewritten == nil {
			m.rewritten = map[proposalTurn]rewritten{}
		}
		m.rewritten[k] = w
	}
	return w
}

// pickable: st may be picked (where it goes is in the material, and it is not being made).
func pickable(st app.ProposalState) bool { return st.Placeable && !st.Applying }

// closeProposals goes back to the conversation's screen.
func (m *Model) closeProposals() {
	m.closeOverlay(overlayProposals)
	m.proposals = proposalsScreen{}
	if m.askView.phase == askAnswered && m.overlay == overlayNone {
		m.openOverlay(overlayAsk)
	}
}

func (m *Model) handleProposalsKey(key string) (tea.Model, tea.Cmd) {
	v := &m.proposals
	if m.verbs() {
		return m, m.handleProposalVerbs(key)
	}
	if v.applying {
		return m, nil
	}
	if v.confirm {
		v.confirm = false
		if key == "y" {
			return m, m.applyProposals(m.pickedProposals())
		}
		return m, nil
	}
	if v.full {
		switch key {
		case "esc", "q", "v":
			v.full, v.fullOffset = false, 0
		case "j", "down":
			v.fullOffset++
		case "k", "up":
			v.fullOffset = max(0, v.fullOffset-1)
		case "g", "home":
			v.fullOffset = 0
		case "space", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
			d, _ := pageDelta(key, 10, m.overlayHeight())
			if key == "space" {
				d = 10
			}
			v.fullOffset = max(0, v.fullOffset+d)
		}
		return m, nil
	}
	items := v.tp.Items
	switch key {
	case "esc", "q":
		m.closeProposals()
	case "j", "down":
		v.cursor = min(v.cursor+1, max(0, len(items)-1))
	case "k", "up":
		v.cursor = max(0, v.cursor-1)
	case "g", "home":
		v.cursor = 0
	case "G", "end":
		v.cursor = max(0, len(items)-1)
	case "space":
		if v.cursor < len(items) {
			st := items[v.cursor]
			if !pickable(st) {
				m.status = tPropsCannotPick.F(m.lang, m.proposalWhyNot(st))
				return m, nil
			}
			v.picked[st.N] = !v.picked[st.N]
		}
	case "A":
		all := true // every one that may be picked is: A takes them all off
		for _, st := range items {
			if pickable(st) && !v.picked[st.N] {
				all = false
			}
		}
		for _, st := range items {
			if pickable(st) {
				v.picked[st.N] = !all
			}
		}
	case "e":
		if v.cursor < len(items) && pickable(items[v.cursor]) {
			st := items[v.cursor]
			m.openPrompt(promptProposalName)
			m.prompt.proposalN = st.N
			m.prompt.input.SetValue(m.proposalName(st))
			return m, m.prompt.input.Focus()
		}
	case "v":
		if v.cursor < len(items) {
			v.full, v.fullOffset = true, 0
		}
	case "enter":
		if len(m.pickedProposals()) > 0 {
			v.confirm = true
		}
	}
	return m, nil
}

// renameProposal is e's prompt written: proposal n's name (cleaned as Apply cleans it: a
// subtask's as the block's, a memo's first line on one line, not cut). One left as it was
// is not kept (Apply makes the proposal as the answer wrote it).
func (m *Model) renameProposal(n int, name string) {
	v := &m.proposals
	if !m.showing(overlayProposals) || v.names == nil {
		return
	}
	for _, st := range v.tp.Items {
		if st.N != n {
			continue
		}
		if st.Kind == agentchat.KindMemo {
			name = strings.TrimSpace(desk.OneLine(agentchat.Clean(name)))
		} else {
			name = agentchat.Name(name)
		}
		delete(v.names, n)
		if name != "" && name != m.proposalName(st) {
			v.names[n] = name
		}
	}
}

// proposalName is st's name as it will be made: a subtask's name, a memo's first line,
// or the one written again with e.
func (m *Model) proposalName(st app.ProposalState) string {
	if s, ok := m.proposals.bodies[st.N]; ok && st.Kind == agentchat.KindMemo {
		first, _, _ := strings.Cut(s, "\n")
		return desk.OneLine(first)
	}
	if s, ok := m.proposals.names[st.N]; ok {
		return s
	}
	if st.Kind == agentchat.KindMemo {
		first, _, _ := strings.Cut(st.Text, "\n")
		return desk.OneLine(first)
	}
	return desk.OneLine(st.Name)
}

// pickedProposals are the proposals picked, in their order.
func (m *Model) pickedProposals() []app.ProposalState {
	var out []app.ProposalState
	for _, st := range m.proposals.tp.Items {
		if m.proposals.picked[st.N] && pickable(st) {
			out = append(out, st)
		}
	}
	return out
}

// proposalWhyNot is why st cannot be picked.
func (m *Model) proposalWhyNot(st app.ProposalState) string {
	if st.Applying {
		return tPropsBeingMade.In(m.lang)
	}
	return oneline.String(st.Reason)
}

// applyProposals makes picked (once y was pressed): again those made already, as the
// question said.
func (m *Model) applyProposals(picked []app.ProposalState) tea.Cmd {
	v := &m.proposals
	if len(picked) == 0 {
		return nil
	}
	in := app.ApplyInput{Chat: v.tp.Chat.ID, Turn: v.tp.Turn, Names: maps.Clone(v.names), Bodies: maps.Clone(v.bodies)}
	for _, st := range picked {
		in.Pick = append(in.Pick, st.N)
		if len(st.Applied) > 0 {
			in.Again = true
		}
	}
	v.applying = true
	m.status = tPropsMaking.In(m.lang)
	ps := m.deps.App.Proposals(m.deps.Now, m.lang)
	ctx, seq := m.ctx, v.seq
	return func() tea.Msg {
		res, err := ps.Apply(ctx, in)
		return proposalsAppliedMsg{seq: seq, in: in, res: res, err: err}
	}
}

func (m *Model) updateProposals(msg tea.Msg) (tea.Cmd, bool) {
	if e, ok := msg.(proposalEditorMsg); ok {
		m.onProposalEditor(e)
		return nil, true
	}
	if gone, ok := msg.(chatsGoneMsg); ok {
		for _, id := range gone.chats {
			m.forgetRewritten(id)
		}
		return nil, true
	}
	done, ok := msg.(proposalsAppliedMsg)
	if !ok {
		return nil, false
	}
	if w, ok := m.rewritten[proposalTurn{chat: done.in.Chat, turn: done.in.Turn}]; ok { // (closed meanwhile too)
		for _, mk := range done.res.Made {
			w.madeWith(done.in, mk.N)
		}
	}
	if !m.showing(overlayProposals) || done.seq != m.proposals.seq || !m.proposals.applying {
		// (closed meanwhile: what was made still shows on the local screens)
		if done.seq == m.proposals.seq {
			m.proposals.applying = false // (over, for busyNow)
		}
		if done.err == nil && len(done.res.Made) > 0 {
			return m.reloadShown(), true
		}
		return nil, true
	}
	if done.err != nil {
		m.proposals.applying = false
		m.status = tPropsApplyError.F(m.lang, errText(m.lang, done.err))
		return nil, true
	}
	if m.verbs() {
		return m.proposalsMade(done.res), true
	}
	m.status = m.proposalsResult(done.res)
	m.closeProposals()
	if len(done.res.Made) == 0 {
		return nil, true
	}
	return m.reloadShown(), true
}

// proposalsResult says what was made (the gids) and what could not be (why).
func (m *Model) proposalsResult(res app.ApplyResult) string {
	l := m.lang
	var parts []string
	if n := len(res.Made); n > 0 {
		gids := make([]string, n)
		for i, mk := range res.Made {
			gids[i] = oneline.String(mk.GID)
		}
		parts = append(parts, tPropsMadeStatus.N(l, n, n, strings.Join(gids, ", ")))
	}
	if n := len(res.NotMade); n > 0 {
		why := make([]string, n)
		for i, nm := range res.NotMade {
			why[i] = tPropsNotMadeItem.F(l, nm.N, oneline.String(nm.Reason))
		}
		parts = append(parts, tPropsNotMade.N(l, n, n, strings.Join(why, ", ")))
	}
	return strings.Join(parts, tPropsSep.In(l))
}

// proposalsConfirm is the question of enter: what is made, and that nothing goes to Asana.
func (m *Model) proposalsConfirm() string {
	what, note := m.proposalsWhat(m.pickedProposals())
	return tPropsConfirm.F(m.lang, what, note)
}

// proposalsWhat says how many of each kind list has, and how many were made already.
func (m *Model) proposalsWhat(list []app.ProposalState) (kinds, note string) {
	l := m.lang
	subs, memos, again := 0, 0, 0
	for _, st := range list {
		if st.Kind == agentchat.KindMemo {
			memos++
		} else {
			subs++
		}
		if len(st.Applied) > 0 {
			again++
		}
	}
	var what []string
	if subs > 0 {
		what = append(what, tPropsConfirmSubtasks.N(l, subs, subs))
	}
	if memos > 0 {
		what = append(what, tPropsConfirmMemos.N(l, memos, memos))
	}
	if again > 0 {
		note = tPropsConfirmAgain.N(l, again, again)
	}
	return strings.Join(what, tPropsConfirmAnd.In(l)), note
}

// proposalsFooter are the keys of the proposals' screen for the footer.
func (m *Model) proposalsFooter() [][2]string {
	l, v := m.lang, &m.proposals
	switch {
	case m.verbs():
		return m.proposalVerbsFooter()
	case v.applying:
		return nil
	case v.confirm:
		return [][2]string{{"y", tFootMake.In(l)}, {"n", tFootBack.In(l)}}
	case v.full:
		return [][2]string{{"j/k", tFootMove.In(l)}, {"esc", tFootBack.In(l)}}
	}
	out := [][2]string{{"j/k", tFootMove.In(l)}, {"space", tFootChoose.In(l)}, {"A", tFootPickAll.In(l)}}
	if v.cursor < len(v.tp.Items) && pickable(v.tp.Items[v.cursor]) {
		out = append(out, [2]string{"e", tFootRename.In(l)})
	}
	out = append(out, [2]string{"v", tFootFull.In(l)})
	if len(m.pickedProposals()) > 0 {
		out = append(out, [2]string{"enter", tFootMake.In(l)})
	}
	return append(out, [2]string{"esc", tFootBack.In(l)})
}

// proposalKind is the word of st's kind.
func (m *Model) proposalKind(st app.ProposalState) string {
	if st.Kind == agentchat.KindMemo {
		return tPropsKindMemo.In(m.lang)
	}
	return tPropsKindSubtask.In(m.lang)
}

// proposalPlace is where st goes, as its second line says it.
func (m *Model) proposalPlace(st app.ProposalState) string {
	l := m.lang
	name := desk.OneLine(st.PlaceName)
	if name == "" {
		name = oneline.String(st.PlaceGID)
	}
	if app.LocalOnly(st.PlaceGID) && !st.PlaceSection {
		name = markLocal + " " + name
	}
	project := m.proposals.tp.Chat.Scope == string(app.AskScopeProject)
	switch {
	case st.Kind == agentchat.KindMemo && project && st.Place == "":
		return tPropsToMemoTask.F(l, name)
	case st.Kind == agentchat.KindMemo:
		return tPropsToThread.F(l, name)
	}
	return tPropsTo.F(l, name)
}

// proposalText is st's text as it will be made (a subtask's notes, a memo's text with its
// first line written again with e).
func (m *Model) proposalText(st app.ProposalState) string {
	text := st.Text
	if s, ok := m.proposals.bodies[st.N]; ok {
		return termsafe.String(s)
	}
	if s, ok := m.proposals.names[st.N]; ok && st.Kind == agentchat.KindMemo {
		if _, rest, more := strings.Cut(text, "\n"); more {
			s += "\n" + rest
		}
		text = agentchat.Text(s)
	}
	return termsafe.String(text)
}

func (m *Model) renderProposals(w, h int) string {
	if m.verbs() {
		return m.renderProposalVerbs(w, h)
	}
	inner, l, v := max(10, w-4), m.lang, &m.proposals
	items := v.tp.Items
	v.cursor = clamp(v.cursor, 0, max(0, len(items)-1))
	if v.full && v.cursor < len(items) {
		return m.renderProposalFull(items[v.cursor], w, h)
	}
	title := tPropsTitle.F(l, v.tp.Turn, len(items))
	if v.tp.Source == agentchat.SourceList {
		title = tPropsTitleList.F(l, v.tp.Turn, len(items))
	}
	var head []string
	if v.confirm {
		for _, s := range wrapLines(m.proposalsConfirm(), inner) {
			head = append(head, m.st.today.Render(s))
		}
		head = append(head, "")
	}
	if v.tp.MaterialErr != "" {
		head = append(head, m.st.errorText.Render(ansi.Truncate(oneline.String(v.tp.MaterialErr), inner, "…")))
	}
	if n := v.tp.BadLines + v.tp.UnknownKinds + v.tp.Skipped + v.tp.Over; n > 0 {
		head = append(head, m.st.dim.Render(tPropsSkipped.F(l, n)))
	}
	var body []string
	if v.cursor < len(items) {
		body = m.proposalBody(items[v.cursor], inner)
	}
	rows := max(1, (overlayRows(h)-len(head)-len(body))/2) // (two lines a proposal)
	if v.cursor < v.top {
		v.top = v.cursor
	} else if v.cursor >= v.top+rows {
		v.top = v.cursor - rows + 1
	}
	v.top = clamp(v.top, 0, max(0, len(items)-1))
	var list []string
	for i := v.top; i < len(items) && i < v.top+rows; i++ {
		list = append(list, m.proposalRows(items[i], i == v.cursor, inner)...)
	}
	lines := append(append(head, list...), body...)
	return m.pane(title, lines, w, h, true)
}

// proposalRows are st's two lines: picked or not (✗: it cannot be), its number, kind,
// name, 済 when made already; then where it goes, or why it cannot be picked.
func (m *Model) proposalRows(st app.ProposalState, cursor bool, inner int) []string {
	l := m.lang
	box := "[ ]"
	switch {
	case !pickable(st):
		box = " ✗ "
	case m.proposals.picked[st.N]:
		box = "[x]"
	}
	kindW := max(ansi.StringWidth(tPropsKindSubtask.In(l)), ansi.StringWidth(tPropsKindMemo.In(l)))
	first := fmt.Sprintf("%s %d %s  %s", box, st.N, padRight(m.proposalKind(st), kindW), m.proposalName(st))
	if len(st.Applied) > 0 {
		first += "  " + tPropsMade.In(l)
	}
	indent := strings.Repeat(" ", ansi.StringWidth(fmt.Sprintf("%s %d %s  ", box, st.N, padRight("", kindW))))
	second := indent + m.proposalPlace(st)
	if !pickable(st) {
		second = indent + m.proposalWhyNot(st)
	}
	first, second = ansi.Truncate(first, inner, "…"), ansi.Truncate(second, inner, "…")
	if cursor {
		fill := func(s string) string {
			return m.st.selected.Render(s + strings.Repeat(" ", max(0, inner-ansi.StringWidth(s))))
		}
		return []string{fill(first), fill(second)}
	}
	if !pickable(st) {
		return []string{m.st.dim.Render(first), m.st.errorText.Render(second)}
	}
	return []string{first, m.st.dim.Render(second)}
}

// proposalBody is the part below the list: the head of the text of st (the proposal
// under the cursor), at most proposalsBodyLines lines, and how much more there is.
func (m *Model) proposalBody(st app.ProposalState, inner int) []string {
	l := m.lang
	out := []string{"", m.st.dim.Render(ansi.Truncate("── "+tPropsBody.F(l, st.N)+" "+strings.Repeat("─", inner), inner, ""))}
	text := m.proposalText(st)
	if strings.TrimSpace(text) == "" {
		return append(out, m.st.dim.Render(tPropsNoText.In(l)))
	}
	var wrapped []string
	for _, s := range strings.Split(text, "\n") {
		wrapped = append(wrapped, wrapLines(s, inner)...)
	}
	shown := wrapped[:min(len(wrapped), proposalsBodyLines)]
	out = append(out, shown...)
	rest := utf8.RuneCountInString(strings.ReplaceAll(text, "\n", ""))
	for _, s := range shown {
		rest -= utf8.RuneCountInString(s)
	}
	return append(out, m.st.dim.Render(tPropsRest.F(l, max(0, rest))))
}

// renderProposalFull is v: st in full (its name, then its text as Markdown).
func (m *Model) renderProposalFull(st app.ProposalState, w, h int) string {
	v := &m.proposals
	md := m.proposalText(st)
	if st.Kind != agentchat.KindMemo {
		md = "# " + m.proposalName(st) + "\n\n" + md
	}
	lines := strings.Split(m.markdown(md, max(10, w-6)), "\n")
	v.fullOffset = clamp(v.fullOffset, 0, max(0, len(lines)-overlayRows(h)))
	return m.pane(tPropsFullTitle.F(m.lang, st.N), lines[v.fullOffset:], w, h, true)
}
