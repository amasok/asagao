package agentwatch

import (
	"cmp"
	"slices"
	"time"
)

// Asking is what a question is about, and what the TUI that asks it knows, to choose whom
// it goes to (design-ask.md 6 章).
type Asking struct {
	// Lane is the TUI's ("": none, every lane fits), Projects those of what is asked about.
	Lane     string
	Projects []string
	// Previous is the id of the watcher that answered the conversation's last turn
	// (PreviousOf; ""), Last that of the last watcher this TUI asked ("").
	Previous, Last string
	// HasAgent: there is a command of [agent].
	HasAgent bool
}

// Fit is whether a question goes to a watcher unless the user says otherwise.
type Fit int

const (
	Fits Fit = iota
	// OtherLane, OtherProject and LongBusy (its last wait ended more than Linger ago): the
	// user may still choose it.
	OtherLane
	OtherProject
	LongBusy
	// NoTakes and IsGone: it cannot be given a request.
	NoTakes
	IsGone
)

// FitOf is whether w fits a.
func FitOf(w Watcher, a Asking, now time.Time) Fit {
	st := StateOf(w, now)
	switch {
	case st == Gone:
		return IsGone
	case !w.Takes:
		return NoTakes
	case a.Lane != "" && w.Lane != a.Lane:
		return OtherLane
	case len(w.Projects) > 0 && !slices.ContainsFunc(a.Projects, func(p string) bool { return slices.Contains(w.Projects, p) }):
		return OtherProject
	case st != Watching && !Lingers(w, now):
		return LongBusy
	}
	return Fits
}

// Candidates are the watchers of ws that fit a, the best first: the one this TUI asked
// last, then those that wait before those that are busy, then the newest.
func Candidates(ws []Watcher, a Asking, now time.Time) []Watcher {
	var out []Watcher
	for _, w := range ws {
		if FitOf(w, a, now) == Fits {
			out = append(out, w)
		}
	}
	rank := func(w Watcher) int {
		switch {
		case a.Last != "" && w.ID == a.Last:
			return 0
		case StateOf(w, now) == Watching:
			return 1
		}
		return 2
	}
	slices.SortFunc(out, func(x, y Watcher) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), y.Since.Compare(x.Since), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// To is whom a question goes to.
type To int

const (
	// ToNobody: there is no one to ask.
	ToNobody To = iota
	// ToWatcher: the watcher Default gives.
	ToWatcher
	// ToAgent: the command of [agent].
	ToAgent
	// ToChoose: there are only watchers that do not fit; the user must choose.
	ToChoose
)

// Default is whom a question goes to unless the user says otherwise (design-ask.md 6 章):
// the watcher that answered the conversation's last turn while it is there, the best of the
// Candidates, the command of [agent], or no one until the user chooses. The watcher is that
// of ToWatcher.
func Default(ws []Watcher, a Asking, now time.Time) (To, Watcher) {
	// (the lane and the projects are not asked of the one the user already talks with)
	if i := slices.IndexFunc(ws, func(w Watcher) bool {
		return a.Previous != "" && w.ID == a.Previous && FitOf(w, Asking{Projects: w.Projects}, now) == Fits
	}); i >= 0 {
		return ToWatcher, ws[i]
	}
	if c := Candidates(ws, a, now); len(c) > 0 {
		return ToWatcher, c[0]
	}
	switch {
	case a.HasAgent:
		return ToAgent, Watcher{}
	case slices.ContainsFunc(ws, func(w Watcher) bool { return StateOf(w, now) != Gone }):
		return ToChoose, Watcher{}
	}
	return ToNobody, Watcher{}
}

// PreviousOf is the id of the watcher that answered turn seq of conversation chat, by the
// requests kept ("" for none: the command of [agent] did, or the request is gone).
func PreviousOf(rs []Request, chat string, seq int) string {
	for _, r := range rs {
		if chat != "" && r.State == Answered && r.ChatID == chat && r.TurnSeq == seq {
			return r.Watcher
		}
	}
	return ""
}
