package tuictl

import (
	"regexp"
	"slices"
	"sync"
	"time"
)

// Reading what a running TUI is doing, and asking it to end when nothing would be lost
// (Issues #368, #369, openspec/changes/archive/2026-12-24-tui-quit design.md): the requests
// status and quit.
// The requests info and open, and their answers, are as before them: a TUI and a caller of
// different versions still reach each other.

var (
	// QuitFuture is how far ahead a quit's Until may be.
	QuitFuture = 5 * time.Second
	// QuitGrace is how long after Until the caller still waits for the answer.
	QuitGrace = 500 * time.Millisecond
	// CloseWait is how long the caller waits for a TUI that answered closing to end.
	CloseWait = 10 * time.Second
	// QuitBurst is how many quits a TUI is handed one right after the other; from then on it
	// is handed one every QuitEvery. Nobody is refused for it: the callers wait for the next
	// one, together, so that one that asks without end does not keep out the others. asagao
	// quit asks a TUI that is busy some 10 times in a second.
	QuitBurst = 20
	QuitEvery = 500 * time.Millisecond
	// StatusEvery is how often a TUI is looked at for status: in between, the last answer is
	// given again.
	StatusEvery = 100 * time.Millisecond
)

// How asking a TUI to end ended (QuitOutcome.State, asagao quit --json's state). A TUI
// answers StateKept or StateClosing.
const (
	StateClosed     = "closed"      // its process ended
	StateKept       = "kept"        // it does not end (Reason says why), nor later
	StateClosing    = "closing"     // it said it ends, but still runs
	StateNotRunning = "not_running" // there is none to ask
)

// Why a TUI was kept (ReasonNotAnswering is one too).
const (
	ReasonWriting     = "writing"      // something would be lost
	ReasonBusy        = "busy"         // something is being written or sent
	ReasonRecentInput = "recent_input" // a key was pressed a moment ago
	ReasonOff         = "off"          // [ui] remote_open = false
	ReasonUnsupported = "unsupported"  // a TUI of an earlier version, which knows no quit
	ReasonAmbiguous   = "ambiguous"    // more than one it could be: none was asked
)

// What a TUI is doing (Status.Activity).
const (
	ActivityIdle    = "idle"
	ActivityWriting = "writing"
	ActivityBusy    = "busy"
)

// Status is a TUI's answer to status: its version (asagao --version's number) and what it
// is doing. Unknown fields are skipped when it is read.
type Status struct {
	Version  string `json:"version,omitempty"`
	Activity string `json:"activity,omitempty"`
}

var versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)

// checked is s when both its values are of their form, else nothing of it.
func (s Status) checked() Status {
	switch s.Activity {
	case ActivityIdle, ActivityWriting, ActivityBusy:
		if versionRE.MatchString(s.Version) {
			return s
		}
	}
	return Status{}
}

// Listed is a running TUI as asagao open --list shows it. Status is empty when the TUI did
// not say it (one of an earlier version).
type Listed struct {
	Running
	Status Status
}

// QuitAnswer is a TUI's answer to quit: StateClosing, or StateKept with the Reason; or an
// Error. Unknown fields are skipped when it is read.
type QuitAnswer struct {
	State  string `json:"state,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// outcome is a as the caller takes it: closing, or kept with a reason it knows.
func (a QuitAnswer) outcome() (state, reason string) {
	switch {
	case a.Error == ErrBadRequest: // (the request is well formed: the TUI does not know it)
		return StateKept, ReasonUnsupported
	case a.Error != "":
		return StateKept, ReasonNotAnswering
	case a.State == StateClosing:
		return StateClosing, ""
	case a.State == StateKept && slices.Contains([]string{ReasonWriting, ReasonBusy, ReasonRecentInput, ReasonOff}, a.Reason):
		return StateKept, a.Reason
	}
	return StateKept, ReasonNotAnswering
}

// QuitOutcome is how asking a TUI to end ended. TUI is the one chosen (nil when there was
// none; only its pid is known when it does not answer).
type QuitOutcome struct {
	State  string
	Reason string // of StateKept
	TUI    *Running
}

// The states of a QuitAsk: it leaves askWaiting once.
const (
	askWaiting = iota
	askTaken
	askKept
	askGivenUp
)

// QuitAsk is a request to end, handed to the TUI (Options.Quit): the TUI calls Claim once it
// decided to end, and ends only when it is true; else it calls Answer with why it does not.
// The callers that ask while it is under way wait for the same one (join).
type QuitAsk struct {
	over chan struct{} // closed when state leaves askWaiting

	mu      sync.Mutex // (held for a moment only)
	until   time.Time  // the last of its callers', by the wall clock: it goes on while the computer sleeps
	waiting int        // the callers that wait
	state   int
	why     string // of askKept
}

// newQuitAsk is a request with one caller, which waits until until.
func newQuitAsk(until time.Time) *QuitAsk {
	return &QuitAsk{over: make(chan struct{}), until: until, waiting: 1}
}

// settle leaves askWaiting for state (mu held).
func (q *QuitAsk) settle(state int) {
	q.state = state
	close(q.over)
}

// Claim reports whether the TUI may still end: a caller waits for it. It is true once at
// most. It does not wait.
func (q *QuitAsk) Claim() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.state != askWaiting {
		return false
	}
	if !time.Now().Before(q.until) {
		q.settle(askGivenUp)
		return false
	}
	q.settle(askTaken)
	return true
}

// Answer says why the TUI does not end (Reason*). It does not wait; only the first counts.
func (q *QuitAsk) Answer(reason string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.state == askWaiting {
		q.why = reason
		q.settle(askKept)
	}
}

// join adds a caller that waits until until. false when the TUI has decided, or nobody waits
// any more: it is to be asked anew.
func (q *QuitAsk) join(until time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.state != askWaiting || !time.Now().Before(q.until) {
		return false
	}
	q.waiting++
	if until.After(q.until) {
		q.until = until
	}
	return true
}

// giveUp ends the wait of one caller: after the last one's, Claim is false. false when it
// was claimed already.
func (q *QuitAsk) giveUp() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.waiting--; q.waiting <= 0 && q.state == askWaiting {
		q.settle(askGivenUp)
	}
	return q.state != askTaken
}

// result is how it went so far: its state, and why the TUI does not end (of askKept).
func (q *QuitAsk) result() (state int, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.state, q.why
}

// silentLane stands, among the pids of the TUIs that do not answer, for one with a lane: its
// socket's name does not tell its pid.
const silentLane = -1

// ChooseQuit picks the TUI to ask to end (design.md 2.1) from those ListQuit read: list
// answered; silent are the pids of those that run, or may, but did not (0: not known;
// silentLane). to is --to's pid (0 for none).
//
//   - to: the TUI with that pid; else, as Choose, the one whose parent has it, but only when
//     no TUI is silent: that one's parent, or pid, may be to as well (ReasonNotAnswering).
//   - otherwise the only TUI without a lane. Unlike an open it is never guessed by folder or
//     by the last input: ending the wrong one cannot be undone. With more than one, counting
//     those that take nothing from outside and the silent ones, none is (ReasonAmbiguous).
//
// out.State is "" when a TUI was chosen.
func ChooseQuit(list []Running, silent []int, to int) (r Running, out QuitOutcome) {
	kept := func(reason string, r *Running) (Running, QuitOutcome) {
		return Running{}, QuitOutcome{State: StateKept, Reason: reason, TUI: r}
	}
	notAnswering := func(pid int) (Running, QuitOutcome) {
		if pid <= 0 {
			return kept(ReasonNotAnswering, nil)
		}
		return kept(ReasonNotAnswering, &Running{Info: Info{PID: pid}})
	}
	if to > 0 {
		if slices.Contains(silent, to) {
			return notAnswering(to)
		}
		if len(silent) > 0 && !slices.ContainsFunc(list, func(x Running) bool { return x.Info.PID == to }) {
			return kept(ReasonNotAnswering, nil)
		}
		switch r, _, kind := Choose(list, "", to); kind {
		case "":
			return r, QuitOutcome{}
		case KindOff:
			return kept(ReasonOff, &r)
		}
		return Running{}, QuitOutcome{State: StateNotRunning}
	}
	silent = slices.DeleteFunc(slices.Clone(silent), func(pid int) bool { return pid == silentLane })
	var unnamed []Running
	for _, x := range list {
		if x.Info.Name == "" {
			unnamed = append(unnamed, x)
		}
	}
	switch n := len(unnamed) + len(silent); {
	case n == 0:
		return Running{}, QuitOutcome{State: StateNotRunning}
	case n > 1:
		return kept(ReasonAmbiguous, nil)
	case len(silent) == 1:
		return notAnswering(silent[0])
	case !unnamed[0].Info.Accepts:
		return kept(ReasonOff, &unnamed[0])
	}
	return unnamed[0], QuitOutcome{}
}
