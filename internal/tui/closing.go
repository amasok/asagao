package tui

import (
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Ending asagao from outside (Issues #368, #369,
// openspec/changes/archive/2026-12-24-tui-quit design-state.md 2 and 3 章): Closing is the program's model. It has the Model inside, counts the commands
// under way, and ends as q does when another process asks and nothing would be lost.
//
// Every command counts, from when it is returned until its result was handled by Update (a
// write that failed puts back what was typed there). Only those that lose nothing when they
// are cut short are taken out, with background. One forgotten makes asagao busy a little
// longer than need be, never lose something.

// Why asagao does not end now (QuitAsk.Answer).
const (
	QuitWriting     = "writing"      // something would be lost (unsaved)
	QuitBusy        = "busy"         // something is being written or sent
	QuitRecentInput = "recent_input" // a key was pressed a moment ago
)

// What the TUI is doing (Closing.Activity).
const (
	ActivityIdle    = "idle"
	ActivityWriting = "writing"
	ActivityBusy    = "busy"
)

// QuitAsk is one request to end asagao.
type QuitAsk interface {
	// Claim reports whether it may still end: the asker did not give up meanwhile. After
	// true, asagao ends. It is called with the count of the work locked: it must not wait,
	// nor call the Closing.
	Claim() bool
	// Answer is told why asagao does not end (Quit*).
	Answer(reason string)
}

type quitAskedMsg struct{ ask QuitAsk }

// QuitAsked is the message the CLI sends the TUI's program with a request to end it.
func QuitAsked(ask QuitAsk) tea.Msg { return quitAskedMsg{ask: ask} }

// Closing is the TUI's program: m, counting the commands under way, and ending on request.
type Closing struct {
	m       *Model
	work    *work
	leaving bool // it ends: nothing that comes is handled any more
}

// NewClosing is the program of m, which is not to be used by itself after.
func NewClosing(m *Model) *Closing {
	w := &work{}
	m.work = w
	return &Closing{m: m, work: w}
}

// Init starts the Model.
func (c *Closing) Init() tea.Cmd { return c.work.count(c.m.Init()) }

// View draws the Model.
func (c *Closing) View() tea.View { return c.m.View() }

// Update hands msg to the Model, or decides on a request to end. Messages are handled one
// at a time: no key nor result comes between looking and deciding.
func (c *Closing) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c.leaving {
		return c, nil // (a key pressed, a result: nothing starts any more)
	}
	if q, ok := msg.(quitAskedMsg); ok {
		why, claimed := c.decide(q.ask)
		if why != "" {
			q.ask.Answer(why)
		}
		if !claimed {
			return c, nil // (the Model has not seen it: nothing changes)
		}
		c.leaving = true
		return c, tea.Quit
	}
	done, counted := msg.(doneMsg)
	if counted {
		msg = done.msg
	}
	_, cmd := c.m.Update(msg)
	cmd = c.work.count(cmd) // (before msg's own is taken off: never 0 between a command and what follows it)
	c.work.publish(c.m)
	if counted {
		c.work.add(-1)
	}
	return c, cmd
}

// decide decides on ask: why asagao does not end, or claimed: it does. Once claimed, the
// gate is shut (work.beginSend): a sync under way sends nothing any more.
func (c *Closing) decide(ask QuitAsk) (why string, claimed bool) {
	w := c.work
	w.mu.Lock()
	defer w.mu.Unlock()
	if why := c.m.whyNot(w.n > 0); why != "" {
		return why, false
	}
	if !ask.Claim() {
		return "", false
	}
	w.shut = true
	return "", true
}

// whyNot is why asagao does not end now ("": it may); working: commands are under way.
func (m *Model) whyNot(working bool) string {
	now := m.deps.Now()
	recent := func(at time.Time) bool { return !at.IsZero() && now.Sub(at) < arriveTyping }
	switch {
	case m.unsaved():
		return QuitWriting
	case working || m.busyNow():
		return QuitBusy
	case m.arrive.imagesOpen || recent(m.arrive.lastInput) || recent(m.arrive.backAt):
		return QuitRecentInput
	}
	return ""
}

// Activity is what the TUI is doing (Activity*), from any goroutine: as of the last message
// handled, and the commands under way now. "" before the first message.
func (c *Closing) Activity() string {
	switch said := c.work.said.Load(); {
	case said == nil:
		return ""
	case *said == ActivityIdle && c.work.busy():
		return ActivityBusy
	default:
		return *said
	}
}

// EndedFromOutside reports whether the program ended because another process asked. For
// after it ended.
func (c *Closing) EndedFromOutside() bool { return c.leaving }

// busyNow reports whether something is under way that the count alone may not tell: what
// waits for another thing before it goes on, or goes on with its screen closed.
func (m *Model) busyNow() bool {
	if v := &m.askView; v.phase == askWaiting && v.req.ID == "" || v.placing { // (a request made is kept, and goes on without asagao)
		return true
	}
	if m.asks != nil && m.asks.running.Load() > 0 {
		return true
	}
	if v := m.apv.screen; v != nil && (v.approving || v.busy) {
		return true
	}
	for _, v := range m.apv.previews {
		if v.approving || v.busy {
			return true
		}
	}
	switch s := &m.outboxView.send; {
	case m.proposals.applying, m.githubPush.running, s.running, len(s.nextIDs) > 0,
		anyOn(m.fieldSaving), len(m.fieldQueued) > 0, m.cardFieldsSaving != nil, m.cardFieldsQueued != nil,
		m.waiting.edit != nil && m.waiting.edit.busy, m.wk != nil && m.wk.busy:
		return true
	}
	return false
}

// --- the count ---

// work counts the commands under way, and is the gate of what the background sync sends.
// mu decides between them: either a sending began (n is not 0) or asagao ends (shut).
type work struct {
	mu   sync.Mutex
	n    int
	shut bool
	said atomic.Pointer[string] // the activity as of the last Update, but for n
}

type (
	// doneMsg is the result of a command counted: it counts until Update handled it.
	doneMsg struct{ msg tea.Msg }
	// quietMsg asks work.run to run cmd without counting it meanwhile (background).
	quietMsg struct{ cmd tea.Cmd }
)

func (w *work) add(d int) {
	w.mu.Lock()
	w.n += d
	w.mu.Unlock()
}

func (w *work) busy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n > 0
}

func (w *work) publish(m *Model) {
	said := ActivityIdle
	switch {
	case m.unsaved():
		said = ActivityWriting
	case m.busyNow():
		said = ActivityBusy
	}
	w.said.Store(&said)
}

// beginSend is SyncOptions.BeginSend: what is sent counts, though the sync does not.
func (w *work) beginSend() (end func(), ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.shut {
		return nil, false
	}
	w.n++
	return sync.OnceFunc(func() { w.add(-1) }), true
}

// count is cmd counted from now on.
func (w *work) count(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	w.add(1)
	return func() tea.Msg { return w.run(cmd) }
}

// run runs cmd, counted already, and gives its result still counted (doneMsg). What
// Update does not get is taken off here: no result, the commands of a batch (each counted
// by itself first) and Bubble Tea's own messages (the screen's, a child process, the end).
func (w *work) run(cmd tea.Cmd) tea.Msg {
	msg, quiet := cmd(), false
	for {
		q, ok := msg.(quietMsg)
		if !ok {
			break
		}
		msg, quiet = w.runQuiet(q.cmd), true // (one inside another is taken off once)
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		out := make(tea.BatchMsg, 0, len(batch))
		for _, c := range batch {
			if c != nil && quiet {
				c = quietly(c)
			}
			if c != nil {
				out = append(out, w.count(c))
			}
		}
		w.add(-1)
		return out
	}
	if msg == nil || teaOwn(msg) {
		w.add(-1)
		return msg
	}
	return doneMsg{msg: msg}
}

func (w *work) runQuiet(cmd tea.Cmd) tea.Msg {
	w.add(-1)
	defer w.add(1)
	return cmd()
}

func quietly(cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg { return quietMsg{cmd: cmd} }
}

var teaPackage = reflect.TypeFor[tea.QuitMsg]().PkgPath()

// teaOwn reports whether msg is one of Bubble Tea's own types, which it handles itself.
func teaOwn(msg tea.Msg) bool { return reflect.TypeOf(msg).PkgPath() == teaPackage }

// background marks cmd as one that loses nothing when asagao ends while it runs: it only
// reads, waits, or puts in the cache what it fetched. The commands of a batch it gives are
// marked too. The tests list every use of it, with the reason.
func (m *Model) background(cmd tea.Cmd) tea.Cmd {
	if m.work == nil || cmd == nil {
		return cmd
	}
	return quietly(cmd)
}

// beginSend is the gate of what a sync sends (nil: none, the Model is used by itself).
func (m *Model) beginSend() func() (end func(), ok bool) {
	if m.work == nil {
		return nil
	}
	return m.work.beginSend
}
