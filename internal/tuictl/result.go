package tuictl

import "time"

// The answer of handing a place to open, as asagao open --json and MCP's open_in_tui give
// it (openspec/changes/archive/2026-12-19-tui-open design.md 1.2・4 章). A TUI's name is
// called its lane (asagao --lane, Issue #303 design.md 9 章の 6).

// TUIJSON is a running TUI in the answer.
type TUIJSON struct {
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid"`
	Lane        string `json:"lane"`
	StartedAt   string `json:"started_at"`
	Folder      string `json:"folder"`
	LastInputAt string `json:"last_input_at"`
}

// JSON is r as the answer says it.
func (r Running) JSON() *TUIJSON {
	in := r.Info
	return &TUIJSON{PID: in.PID, PPID: in.PPID, Lane: in.Name, StartedAt: in.StartedAt.Format(time.RFC3339),
		Folder: in.Folder, LastInputAt: in.LastInputAt.Format(time.RFC3339)}
}

// ListedJSON is a running TUI in asagao open --list --json: TUIJSON's fields, and the
// version and the activity of a TUI that says them (Issue #369).
type ListedJSON struct {
	*TUIJSON
	Version  string `json:"version,omitempty"`
	Activity string `json:"activity,omitempty"`
}

// JSON is l as asagao open --list --json says it.
func (l Listed) JSON() ListedJSON {
	return ListedJSON{TUIJSON: l.Running.JSON(), Version: l.Status.Version, Activity: l.Status.Activity}
}

// QuitResult is asagao quit --json (v 1, Issue #368). Lane is the TUI's, or the one asked
// for; "" for a TUI without one and when none was chosen.
type QuitResult struct {
	V      int    `json:"v"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	PID    int    `json:"pid,omitempty"`
	Lane   string `json:"lane"`
}

// JSON is out as asagao quit --json says it; lane is --lane's.
func (out QuitOutcome) JSON(lane string) QuitResult {
	j := QuitResult{V: 1, State: out.State, Reason: out.Reason, Lane: lane}
	if out.TUI != nil {
		j.PID, j.Lane = out.TUI.Info.PID, out.TUI.Info.Name
	}
	return j
}

// Result is the answer (v 1). Detail is MCP's only: what a refusal was (design.md 4 章).
type Result struct {
	V          int      `json:"v"`
	Delivered  bool     `json:"delivered"`
	State      string   `json:"state,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Detail     string   `json:"detail,omitempty"`
	PID        int      `json:"pid,omitempty"`
	Lane       string   `json:"lane"`
	ChosenBy   string   `json:"chosen_by,omitempty"`
	Candidates int      `json:"candidates"`
	TUI        *TUIJSON `json:"tui,omitempty"`
}

// MakeResult is how handing it ended, as asagao open --json says it: lane is the TUI's lane
// it was asked for ("" for none), by how the TUI was chosen, n the candidates. A refusal's
// reason is its kind; a TUI of the lane not found says why (Outcome.Reason).
func MakeResult(out Outcome, lane, by string, n int) Result {
	j := Result{V: 1, Delivered: out.Kind.Delivered(), Lane: lane, Candidates: n}
	if out.TUI != nil {
		j.PID, j.Lane, j.TUI = out.TUI.Info.PID, out.TUI.Info.Name, out.TUI.JSON()
	}
	if j.Delivered {
		j.State, j.ChosenBy = string(out.Kind), by
		return j
	}
	j.Reason = string(out.Kind)
	if out.Kind == KindNotRunning && out.Reason != "" && lane != "" {
		j.Reason = out.Reason
	}
	return j
}

// MCP's reasons for what was not delivered (design.md 4 章).
const (
	ReasonRefused      = "refused"
	ReasonNotAnswering = "not_answering"
)

// MCPResult is the answer of MCP's open_in_tui: asagao open --json's, with the reason one
// of not_running (no TUI, or none of the lane: Detail says why when it is not simply
// that), refused (Detail: off, too_many, bad_target, ambiguous_lane, or none) and
// not_answering.
func MCPResult(out Outcome, lane, by string, n int) Result {
	j := MakeResult(out, lane, by, n)
	if j.Delivered {
		return j
	}
	switch out.Kind {
	case KindNotRunning:
		j.Reason = ReasonNotRunning
		if out.Reason != "" && out.Reason != ReasonNotRunning && lane != "" {
			j.Detail = out.Reason
		}
	case KindNotAnswering:
		j.Reason = ReasonNotAnswering
	case KindRefused:
		j.Reason = ReasonRefused
	default:
		j.Reason, j.Detail = ReasonRefused, string(out.Kind)
	}
	return j
}
