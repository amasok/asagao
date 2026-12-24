package tui

import (
	"errors"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// What the user would lose, in one table (Issues #368, #369,
// openspec/changes/archive/2026-12-24-tui-quit design-state.md 1 章): asagao open asks whether moving to another place loses something
// (composing), asagao quit whether ending does (unsaved). A field added to Model must be
// sorted into it, or said not to matter: TestHoldsSortEveryField fails until it is.

// hold is something the user would lose, or have cut short: moving to another place
// (asagao open) loses it (move), ending asagao loses it (end).
type hold struct {
	what      string // for the tests; never shown nor sent
	move, end bool
	on        func(*Model) bool
}

// The names of the rows of holds (the tests say which field each of them sees).
const (
	holdLayer          = "a prompt, a chooser or a window"
	holdSearch         = "the search being typed"
	holdBulk           = "the question of a bulk change"
	holdMoving         = "a section or a task being moved"
	holdSendAfter      = "a local task edited before it is sent"
	holdAskMove        = "the question whether to move"
	holdEditor         = "the editor"
	holdPasskeys       = "the passkeys' screen"
	holdMenuTyping     = "a name typed in the space window"
	holdChatList       = "the conversations' search and question"
	holdLocalSpace     = "the space window of what is local"
	holdMarks          = "the marks of the tasks and the notifications"
	holdDiscard        = "the question to discard approvals"
	holdUnsentShown    = "a change not sent, on the screen"
	holdUnsent         = "a change not sent being rewritten or asked about"
	holdUnsentMarks    = "the marks of the changes not sent"
	holdUnsentMarksOff = "the marks of the changes not sent, under the help"
	holdApprovalMarks  = "the marks of the approvals"
	holdApproval       = "an approval being changed"
	holdApprovalOff    = "an approval being changed, under the help"
	holdApprovalSend   = "an approval being sent or written"
	holdAskShown       = "the conversation's screen"
	holdKeysNotice     = "the notice of the keys"
	holdProposals      = "the proposals' screen"
	holdProposalMarks  = "what was chosen among the proposals"
	holdRewritten      = "proposals written again and not made"
	holdConversation   = "a question or an answer not kept"
	holdQueue          = "the approvals still to show, and a draft's file"
	holdLeftSaid       = "what only the bottom line says was left"
	holdArrived        = "a place to open held"
)

// holds are all of them.
var holds = []hold{
	{holdLayer, true, true, func(m *Model) bool {
		return m.prompt.mode != promptNone || m.picker != nil || m.act != nil || m.askWin != nil
	}},
	{holdSearch, true, true, func(m *Model) bool { return m.search.active }},
	{holdBulk, true, true, func(m *Model) bool { return m.bulkAsk != nil }},
	{holdMoving, true, true, func(m *Model) bool { return m.secMove != nil || m.taskMove != nil }},
	{holdSendAfter, true, true, func(m *Model) bool { return m.sendAfterEdit != nil }},
	{holdAskMove, true, true, func(m *Model) bool { return m.arrive.askFor != nil }},
	{holdEditor, true, true, func(m *Model) bool { return m.editorOpen }},
	{holdPasskeys, true, true, func(m *Model) bool { return m.wk != nil }},
	{holdMenuTyping, true, true, func(m *Model) bool { return m.showing(overlayMenu) && m.win.search.typing }},
	{holdChatList, true, true, func(m *Model) bool {
		return m.showing(overlayChatList) && (m.chatList.confirm || m.waiting.ask != nil || m.chatList.finding)
	}},
	{holdLocalSpace, true, true, func(m *Model) bool { return m.localShown() && m.anchorView.space }},
	{holdMarks, true, true, func(m *Model) bool { return m.markCount() > 0 }},
	{holdDiscard, true, true, func(m *Model) bool { return m.apv.ask != nil || m.apv.asking }},
	{holdUnsentShown, true, true, func(m *Model) bool {
		return m.showing(overlayWaiting) && (m.waiting.ask != nil || m.waiting.edit != nil)
	}},
	{holdUnsent, false, true, func(m *Model) bool { return m.waiting.ask != nil || m.waiting.edit != nil }},
	{holdUnsentMarks, true, true, func(m *Model) bool { return m.showing(overlayWaiting) && len(m.waiting.picked) > 0 }},
	// (elsewhere they are not seen, and opening the screen again drops them: resetWaiting)
	{holdUnsentMarksOff, false, true, func(m *Model) bool { return m.waitingUnderHelp() && len(m.waiting.picked) > 0 }},
	{holdApprovalMarks, true, true, func(m *Model) bool { return len(m.apv.picked) > 0 }}, // (kept off the screen)
	{holdApproval, true, true, func(m *Model) bool { return m.showing(overlayWaiting) && m.apv.screen.changing() }},
	{holdApprovalOff, false, true, func(m *Model) bool { return m.waitingUnderHelp() && m.apv.screen.changing() }},
	{holdApprovalSend, true, false, func(m *Model) bool { // (ending: busyNow)
		v := m.apv.screen
		return m.showing(overlayWaiting) && v != nil && (v.approving || v.busy)
	}},
	{holdAskShown, true, false, func(m *Model) bool { // (closing it stops the question and drops its answer)
		return m.showing(overlayAsk) || m.showing(overlayHelp) && m.helpFrom == overlayAsk
	}},
	{holdKeysNotice, true, false, func(m *Model) bool { return m.keysWin }}, // (nothing written, but it is read first)
	{holdProposals, true, false, func(m *Model) bool {
		return m.showing(overlayProposals) && (m.proposals.confirm || m.verbs()) ||
			m.showing(overlayHelp) && m.helpFrom == overlayProposals
	}},
	{holdProposalMarks, false, true, func(m *Model) bool {
		v := &m.proposals
		return (m.showing(overlayProposals) || m.showing(overlayHelp) && m.helpFrom == overlayProposals) &&
			(v.confirm || anyOn(v.picked) || anyOn(v.dropped) || !m.verbs() && len(v.names) > 0) // (verbs: holdRewritten)
	}},
	{holdRewritten, false, true, func(m *Model) bool {
		for _, w := range m.rewritten {
			if w.unmade() {
				return true
			}
		}
		return false
	}},
	{holdConversation, false, true, func(m *Model) bool { return m.askView.unkept() }},
	{holdQueue, false, true, func(m *Model) bool {
		return (m.showing(overlayWaiting) || m.waitingUnderHelp()) &&
			(len(m.apv.queue) > 0 || m.apv.screen != nil && m.apv.screen.leftAt != "")
	}},
	{holdLeftSaid, false, true, func(m *Model) bool { return m.leftSaid }},
	{holdArrived, false, true, func(m *Model) bool { // (forgotten by itself: arriveAfter)
		a := m.arrive.held
		return a != nil && m.deps.Now().Sub(a.at) <= arriveKeep
	}},
}

// composing reports whether something is being written or decided that moving to another
// place would throw away or stop (openspec tui-open design.md 2.2): a place that arrives
// then is only held, and asked about once it closes. An input opened empty counts (moving
// closes it).
func (m *Model) composing() bool {
	for i := range holds {
		if holds[i].move && holds[i].on(m) {
			return true
		}
	}
	return false
}

// unsaved reports whether ending asagao now would lose something the user wrote, chose or
// was told only here.
func (m *Model) unsaved() bool {
	for i := range holds {
		if holds[i].end && holds[i].on(m) {
			return true
		}
	}
	return false
}

// waitingUnderHelp: the help is open over what waits, which closing it goes back to.
func (m *Model) waitingUnderHelp() bool { return m.showing(overlayHelp) && m.waiting.helpBack }

// changing reports whether something of the approval is being changed or asked about: an
// entry's number, its draft, what x takes out (Issue #294).
func (v *approvalView) changing() bool {
	return v != nil && (v.ask != "" || v.edit != nil || v.exclude != nil || v.excludeAll)
}

// unkept reports whether the conversation has something only the screen has: a question not
// asked, an answer not kept, the question whether to put a cut answer; or the screen it was
// asked from has.
func (v *askScreen) unkept() bool {
	if v.draft != "" || v.confirmCut {
		return true
	}
	for i := range v.turns {
		if v.turns[i].err != nil || v.turns[i].notKept != nil {
			return true
		}
	}
	return v.back != nil && v.back.unkept()
}

func anyOn[K comparable](set map[K]bool) bool {
	for _, on := range set {
		if on {
			return true
		}
	}
	return false
}

// --- what only the bottom line says ---

// sayLeft says s, which names what the user wrote and could not be saved, or the file it
// was left in: nothing else shows it, so ending asagao waits until a key was pressed
// (handleKey). Everything that says such a thing goes through here (or sayErr). Only from
// Update: a command marks its message instead (leftError, writeDoneMsg.left).
func (m *Model) sayLeft(s string) { m.status, m.leftSaid = s, true }

// sayErr says s, which tells err: as sayLeft when err names a file left.
func (m *Model) sayErr(s string, err error) {
	if leaves(err) {
		m.sayLeft(s)
		return
	}
	m.status = s
}

// leftError marks err as naming the file in which what the user wrote was left.
type leftError struct{ err error }

func (e *leftError) Error() string { return e.err.Error() }
func (e *leftError) Unwrap() error { return e.err }

// Localize is the error in l, as the error it marks says it (i18n.Message).
func (e *leftError) Localize(l i18n.Lang) string { return i18n.Message(l, e.err) }

// leaves reports whether err names a file in which what the user wrote was left.
func leaves(err error) bool {
	var left *leftError
	var ns *app.DeskNotSavedError
	return errors.As(err, &left) || errors.As(err, &ns) && ns.Path != ""
}
