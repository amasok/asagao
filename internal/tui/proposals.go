package tui

import (
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Picking the proposals of a turn and making them locally (Issue #262,
// openspec/changes/archive/2026-12-15-agent-chat design-tui.md 3 章, design-proposals.md): the
// conversation's screen opens the open turn's proposals, none picked. One marked ✗ (where
// it goes is not in the conversation's material) cannot be picked. Those picked are made
// through app.Proposals.Apply (as tui), and the gids made are said. Nothing is sent to
// Asana. The keys and the drawing are in proposalverbs.go.

// proposalsScreen is the state of the proposals' screen (overlayProposals).
type proposalsScreen struct {
	// seq is the question's screen's seq when opened (a result for another is dropped).
	seq        int
	tp         app.TurnProposals
	picked     map[int]bool   // by the proposal's number
	names      map[int]string // the names written again (e), by number
	bodies     map[int]string // the texts written again, whole (app.ApplyInput.Bodies)
	dropped    map[int]bool   // those taken off this screen
	settledAt  time.Time      // a and d are not taken for confirmSettle from here
	cursor     int
	top        int
	applying   bool // being made: told how it went, then back to the conversation
	full       bool // enter: the proposal under the cursor in full
	fullOffset int
}

// proposalsAppliedMsg is what Apply did with in for the screen opened at seq.
type proposalsAppliedMsg struct {
	seq int
	in  app.ApplyInput
	res app.ApplyResult
	err error
}

// turnProposals is how many proposals turn tn's answer has.
func turnProposals(tn *askTurn) int {
	if tn == nil || tn.err != nil {
		return 0
	}
	return len(agentchat.Parse(tn.answer).Proposals)
}

// askCanPick: p opens the proposals of the open turn (it has some, and it is kept).
func (m *Model) askCanPick() bool {
	v := &m.askView
	tn := v.openTurn()
	return turnProposals(tn) > 0 && v.chatID != "" && tn.notKept == nil
}

// openProposals is p: the open turn's proposals, read and checked again now.
func (m *Model) openProposals() tea.Cmd {
	v := &m.askView
	tn := v.openTurn()
	if tn == nil || tn.err != nil {
		return nil
	}
	if turnProposals(tn) == 0 {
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
	w := m.rewrittenOf(v.chatID, tn.seq)
	m.proposals = proposalsScreen{seq: v.seq, tp: tp, picked: map[int]bool{}, names: w.names, bodies: w.bodies,
		dropped: map[int]bool{}}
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

// rewrittenOf is what was written again for turn of chat. It stays until asagao closes:
// leaving the screen does not throw away what the user wrote.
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

// applyProposals makes picked (once it was confirmed): again those made already, as the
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
	return m.proposalsMade(done.res), true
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

// renderProposalFull is enter: st in full (its name, then its text as Markdown).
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
