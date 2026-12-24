// Package agentwatch holds the rules of the agents that wait for the user (watchers) and of
// what the user asks one of them with @ in the TUI (requests), Issue #361,
// openspec/changes/archive/2026-12-23-agent-watch: what may be recorded of them, what they look like at a
// time, which steps a request may take, and whom a question goes to first.
//
// A watcher's name, lane and folder are what the agent says it is: unchecked labels, for
// the screen only. Who may take and answer a request is told by the watcher's id, which is
// never shown: neither in a list, an error nor a record (design.md 4.3).
package agentwatch

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
)

// The limits (design.md 3・4.6 章, design-wait.md 5 章, design-ask.md 1 章).
const (
	// BeatEvery is how often a watcher that waits says it is there; one not heard of for
	// longer than Fresh is not taken to be waiting.
	BeatEvery = 10 * time.Second
	Fresh     = 30 * time.Second
	// Linger is how long after its last wait a watcher is taken to be busy with what it
	// got (and may be given a request), TakenBusy how long after it took a request.
	Linger    = 2 * time.Minute
	TakenBusy = 30 * time.Minute
	// WaitingFor is how long a request waits to be taken, TakenFor how long one taken may
	// be answered.
	WaitingFor = 10 * time.Minute
	TakenFor   = 24 * time.Hour
	// MaxOpen is the most requests not ended, MaxWatchers the most watchers recorded.
	MaxOpen     = 20
	MaxWatchers = 64
	// KeepRequests is how long an ended request is kept, KeepWatchers a watcher gone.
	KeepRequests = 7 * 24 * time.Hour
	KeepWatchers = 24 * time.Hour
	// MaxLabel is the most characters of a watcher's name and folder.
	MaxLabel = 64
	// MaxProjects is the most projects a watcher narrows its wait to, maxProjectBytes the
	// longest gid of one.
	MaxProjects     = 10
	maxProjectBytes = 256
	// MaxReason is the most characters of the reason a request is given back with.
	MaxReason = 500
)

// Via is the way a watcher waits: MCP's says it is there as long as its server runs, the
// CLI's only while its command waits.
type Via string

const (
	ViaMCP Via = "mcp"
	ViaCLI Via = "cli"
)

// Watcher is an agent that waits, or waited, with wait_for_activity or asagao agent wait.
type Watcher struct {
	// ID is "w:" and 32 hex digits. Whoever knows it may take and answer the watcher's
	// requests: it is left out of any JSON, and must not be shown.
	ID string `json:"-"`
	// By is desk.ByMCPClient's or desk.CLIActor's, Folder the last name of its working
	// folder: what the agent says it is.
	By, Lane, Folder string
	// Projects are the gids it narrows its wait to (none: all).
	Projects []string
	// Takes: it may be given requests (it has the tools to take and answer them, and waits
	// for them).
	Takes bool
	// ReadOnly: its server is read-only, which is why it takes none.
	ReadOnly bool
	Via      Via
	// Since is when it began to watch, SeenAt when it last said it is there, EndedAt when
	// its last wait ended (zero: none did, or it was put away since, its agent having
	// ended).
	Since, SeenAt, EndedAt time.Time
	// Waiting is how many of its calls wait now, as it last said.
	Waiting int
	// TakenAt is when it last took a request (zero: none), one that has ended since too: it
	// is not gone because it answered, or because the user cancelled what it works on.
	TakenAt time.Time
}

const watcherPrefix = "w:"

// IsWatcherID reports whether s has the form of a watcher's id.
func IsWatcherID(s string) bool { return isID(s, watcherPrefix, 32) }

func isID(s, prefix string, digits int) bool {
	rest, ok := strings.CutPrefix(s, prefix)
	return ok && len(rest) == digits && strings.Trim(rest, "0123456789abcdef") == ""
}

// Clean is w as it may be recorded: its labels on one line without the characters that
// drive a terminal, cut at MaxLabel, its folder's last name only. ErrBadWatcher when it
// has no id, its name is not of its way in (so none is "tui"), or it has too many
// projects; approval.ErrBadLane for a lane that is none.
func (w Watcher) Clean() (Watcher, error) {
	w.By = label(w.By)
	ofMCP := w.By == desk.ByMCP || strings.HasPrefix(w.By, desk.ByMCP+":")
	ofCLI := w.By == desk.ByCLI || w.By == desk.ByCLIAgent
	if !IsWatcherID(w.ID) || !(w.Via == ViaMCP && ofMCP || w.Via == ViaCLI && ofCLI) || len(w.Projects) > MaxProjects {
		return Watcher{}, ErrBadWatcher
	}
	for _, p := range w.Projects {
		if p == "" || len(p) > maxProjectBytes || !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
			return Watcher{}, ErrBadWatcher
		}
	}
	if err := approval.CheckLane(w.Lane); err != nil {
		return Watcher{}, err
	}
	folder := strings.TrimRight(w.Folder, `/\`)
	w.Folder = label(folder[strings.LastIndexAny(folder, `/\`)+1:])
	return w, nil
}

// label is s as a label of a watcher: desk.OneLine, cut at MaxLabel characters.
func label(s string) string {
	s = desk.OneLine(s)
	if utf8.RuneCountInString(s) > MaxLabel {
		s = strings.TrimSpace(string([]rune(s)[:MaxLabel]))
	}
	return s
}

// State is what a watcher looks like at a time.
type State int

const (
	// Gone: it stopped, or no longer watches.
	Gone State = iota
	// Watching: one of its calls waits.
	Watching
	// Busy: it is taken to work on what it got.
	Busy
)

// StateOf is w's state at now (design-wait.md 5.2). It is for the screens and for whether a
// request may be made, never for an approval or a send.
func StateOf(w Watcher, now time.Time) State {
	switch {
	case w.SeenAt.Sub(now) >= Fresh: // the clock went back
		return Gone
	case w.Via == ViaMCP && !fresh(w, now):
		return Gone
	case w.Via == ViaCLI && w.Waiting == 0 && w.EndedAt.IsZero():
		// put away with its agent (Issue #372), whatever it took before: one that only ended
		// its wait has when
		return Gone
	case w.Waiting > 0 && fresh(w, now):
		return Watching
	case Lingers(w, now) || within(w.TakenAt, TakenBusy, now):
		return Busy
	}
	return Gone
}

func fresh(w Watcher, now time.Time) bool { return within(w.SeenAt, Fresh, now) }

// LastEnd is when w's last wait ended: the last time it was heard of, for one that stopped
// while it waited. Read it only of a watcher that is not Watching.
func LastEnd(w Watcher) time.Time {
	if w.Waiting > 0 {
		return w.SeenAt
	}
	return w.EndedAt
}

// Lingers reports whether w's last wait ended at most Linger ago.
func Lingers(w Watcher, now time.Time) bool { return within(LastEnd(w), Linger, now) }

// Lost reports whether the user is told that w, which r was made to, is gone: no answer may
// come. w is the zero Watcher when it is not recorded any more. One of MCP that is
// connected but no longer waits is not; one of the CLI is only told of while r waits to be
// taken, as it says nothing of itself while it works (design-wait.md 5.2).
func Lost(w Watcher, r Request, now time.Time) bool {
	switch {
	case !r.State.Open():
		return false
	case w.ID == "":
		return true
	case w.Via == ViaMCP:
		return !fresh(w, now)
	}
	return r.State == Waiting && StateOf(w, now) == Gone
}

// within reports whether t is at most d before now (and not Fresh or more after it: the
// clock went back).
func within(t time.Time, d time.Duration, now time.Time) bool {
	return !t.IsZero() && now.Sub(t) <= d && t.Sub(now) < Fresh
}

// RequestState is a step of a request (design-ask.md 1 章).
type RequestState string

const (
	Waiting   RequestState = "waiting"
	Taken     RequestState = "taken"
	Answered  RequestState = "answered"
	Returned  RequestState = "returned"
	Expired   RequestState = "expired"
	Cancelled RequestState = "cancelled"
)

// Open reports whether a request in s has not ended.
func (s RequestState) Open() bool { return s == Waiting || s == Taken }

// Request is what the user asked a watcher.
type Request struct {
	// ID is "req:" and 16 hex digits.
	ID string
	// Watcher is the id of the watcher it was made to: as Watcher.ID, never shown.
	Watcher string `json:"-"`
	// WatcherBy and WatcherLane are what the watcher said it was then.
	WatcherBy, WatcherLane string
	// State is the step recorded; RequestStateOf is the one at a time.
	State RequestState
	// Scope is task, tree, project or marked; TargetGID is then
	// domain/agentchat.MarkedTarget of MarkedGIDs.
	Scope, TargetGID, TargetName string
	MarkedGIDs                   []string
	Question                     string
	// Stale: Asana could not be reached when it was asked.
	Stale bool
	// ChatID is the conversation it goes on ("": a new one); once answered, the one the
	// answer is in, as turn TurnSeq.
	ChatID  string
	TurnSeq int
	AskedBy string
	// ExpiresAt is when it expires, unless taken (while it waits) or answered before.
	AskedAt, ExpiresAt, TakenAt, ClosedAt time.Time
	// Reason is why it was given back.
	Reason string
	// SeenAt is when the user saw how it ended (zero: not yet).
	SeenAt time.Time
}

const requestPrefix = "req:"

// ParseRequestID is the request s names, false when it has not the form of one's id.
func ParseRequestID(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	return s, isID(s, requestPrefix, 16)
}

// RequestStateOf is r's step at now: one past its time is Expired, whatever is recorded.
func RequestStateOf(r Request, now time.Time) RequestState {
	if r.State.Open() && !now.Before(r.ExpiresAt) {
		return Expired
	}
	return r.State
}

// Unseen reports whether r ended without the user, who has not seen how: what the TUI and
// the Chrome extension count as answers to look at. r.State is its step now
// (RequestStateOf).
func Unseen(r Request) bool {
	return !r.State.Open() && r.State != Cancelled && r.SeenAt.IsZero()
}

// Step is what may be done to a request.
type Step int

const (
	// StepTake and StepTakeAgain are the watcher's: taking it, and getting the text of one
	// it took once more.
	StepTake Step = iota
	StepTakeAgain
	// StepEnd is the watcher's answering it or giving it back.
	StepEnd
	// StepCancel is the user's.
	StepCancel
)

// Check is nil when step may be done to r at now, by watcher (not read for StepCancel), and
// a *Refused otherwise. A request of another watcher is refused as one that is not there.
func Check(r Request, step Step, watcher string, now time.Time) error {
	if step != StepCancel && (watcher == "" || r.Watcher != watcher) {
		return &Refused{NotFound}
	}
	switch RequestStateOf(r, now) {
	case Cancelled:
		return &Refused{WasCancelled}
	case Expired:
		return &Refused{WasExpired}
	case Waiting:
		if step == StepTakeAgain || step == StepEnd {
			return &Refused{NotTaken}
		}
	case Taken:
		if step == StepTake {
			return &Refused{AlreadyTaken}
		}
	default: // Answered, Returned
		return &Refused{Closed}
	}
	return nil
}

// Reason is s as the reason a request is given back with: without the characters that drive
// a terminal, the spaces around it trimmed; refused when empty or over MaxReason.
func Reason(s string) (string, error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		lines = append(lines, oneline.Fold(l))
	}
	s = strings.TrimSpace(strings.Join(lines, "\n"))
	if s == "" {
		return "", ErrNoReason
	}
	if utf8.RuneCountInString(s) > MaxReason {
		return "", ErrLongReason
	}
	return s, nil
}
