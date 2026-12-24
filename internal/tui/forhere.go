package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
)

// A chooser whose choices are read first opens when they come, which may be after the user
// went elsewhere (Issue #386). So what it reads is asked with forHere: it carries the number
// of the asking, and is dropped unless that is still the last one, on the screen where it
// was asked. Every command that reads for a chooser goes through it.

// hereState is the last asking.
type hereState struct {
	seq   int
	at    place
	fresh bool // asked, and at is not settled yet
}

// place is where the user is: what is open, and what the cursor is on. The windows of the
// verbs count their openings and the rows chosen in them.
type place struct {
	scope, saved, query  string
	task                 string // what the cursor is on; "" where that does not matter
	focus                pane
	zoom, searching      bool
	overlay              overlayKind
	act, step            int
	picker               pickerKind
	pickerOf             string  // the task or the project of the chooser open
	remade               string  // what it is of, when it may be made again in its place
	chooser              *picker // else the chooser itself, when its kind says nothing (pickActs)
	picking              bool
	prompt               promptKind
	bulkAsk, askWin, out bool
}

// here is where the user is now.
func (m *Model) here() place {
	p := place{
		scope: m.scopeKey(), query: m.search.query, searching: m.search.active,
		focus: m.focus, zoom: m.zoom, overlay: m.overlay, prompt: m.prompt.mode,
		bulkAsk: m.bulkAsk != nil, askWin: m.askWin != nil, out: m.editorOpen,
	}
	if m.list.saved != nil {
		p.saved = m.list.saved.Name
	}
	if m.act != nil {
		p.act, p.step = m.act.seq, m.act.step
	}
	if k := m.picker; k != nil {
		p.picking, p.picker, p.pickerOf, p.remade = true, k.kind, k.task.GID+k.project, k.remade
		if k.kind == pickActs && k.remade == "" {
			p.chooser = k
		}
	}
	switch {
	case m.act != nil || m.picker != nil: // (about what they were opened on, whatever the cursor is on)
	case m.inSidebar() && !m.inDetail():
	default:
		if t := m.actionTask(); t != nil {
			p.task = t.GID
		} else if i := m.list.cursor; !m.showing(overlayWaiting) && i >= 0 && i < len(m.list.rows) {
			p.task = m.list.rows[i].id()
		}
	}
	return p
}

// hereMsg is what a command of forHere read.
type hereMsg struct {
	seq int
	msg tea.Msg
}

// leftBehind is a message that is not dropped when the user left the screen it was asked
// on: whenLeft is what is still taken of it, which opens nothing.
type leftBehind interface{ whenLeft() tea.Msg }

// forHere is cmd, whose message is taken only on the screen the user is on once this
// Update is done, and only when nothing else was asked since.
func (m *Model) forHere(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	m.asked.seq++
	m.asked.fresh = true
	return markHere(cmd, m.asked.seq)
}

func markHere(cmd tea.Cmd, seq int) tea.Cmd {
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case nil:
			return nil
		case tea.BatchMsg:
			var out tea.BatchMsg
			for _, c := range msg {
				if c != nil {
					out = append(out, markHere(c, seq))
				}
			}
			return out
		case quietMsg: // (out of the count: run by work.run, closing.go)
			return quietMsg{cmd: markHere(msg.cmd, seq)}
		case hereMsg: // (a row of a window asked for what its action asks: one asking)
			return hereMsg{seq: seq, msg: msg.msg}
		default:
			if teaOwn(msg) {
				return msg
			}
			return hereMsg{seq: seq, msg: msg}
		}
	}
}

// settleHere keeps where the last asking was made: the screen as the Update that asked
// leaves it (the chooser or the window it was asked from may close after asking).
func (m *Model) settleHere() {
	if m.asked.fresh {
		m.asked.fresh, m.asked.at = false, m.here()
	}
}

// takeHere is what is taken of msg, if anything.
func (m *Model) takeHere(msg hereMsg) (tea.Msg, bool) {
	if msg.seq == m.asked.seq && m.here() == m.asked.at {
		return msg.msg, true
	}
	if l, ok := msg.msg.(leftBehind); ok {
		left := l.whenLeft()
		return left, left != nil
	}
	return nil, false
}

// followHere keeps the asking when what the cursor is on changed by itself (a reload, not
// a key nor a click): the user did not leave.
func (m *Model) followHere(msg tea.Msg, before place) {
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		return
	}
	if before != m.asked.at {
		return
	}
	now := m.here()
	if before.task = now.task; before == now {
		m.asked.at = now
	}
}

// choosingFor reports whether the chooser of kind for t is still open: only then is it shown
// again once a value of it was put on or off.
func (m *Model) choosingFor(kind pickerKind, t readmodel.TaskSummary) bool {
	return m.picker != nil && m.picker.kind == kind && m.picker.task.GID == t.GID
}

// What was written is told, and what was typed is kept, wherever the user is.

func (d writeDoneMsg) whenLeft() tea.Msg   { return d }
func (d projectDoneMsg) whenLeft() tea.Msg { return d }
func (w timeWrittenMsg) whenLeft() tea.Msg { return w.done }
func (c commentSendAskMsg) whenLeft() tea.Msg {
	if c.wrote == nil {
		return nil // (only read)
	}
	return *c.wrote
}

// The project's name was typed: the choice of its team comes back rather than lose it.
func (t teamChoiceMsg) whenLeft() tea.Msg { return t }

// The templates fetched are kept for the next time.

func (t taskTemplatesMsg) whenLeft() tea.Msg    { t.open = false; return t }
func (p projectTemplatesMsg) whenLeft() tea.Msg { p.open = false; return p }
