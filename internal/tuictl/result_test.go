package tuictl

import (
	"testing"
	"time"
)

// MCP's open_in_tui answers asagao open --json's shape, with the refusals under refused and
// what they were in detail (design.md 4 章).
func TestMCPResult(t *testing.T) {
	r := Running{Path: "/tmp/x.sock", Info: Info{PID: 42, PPID: 41, Name: "prj", StartedAt: time.Unix(0, 0), LastInputAt: time.Unix(0, 0)}}
	for _, c := range []struct {
		out                   Outcome
		name                  string
		delivered             bool
		state, reason, detail string
	}{
		{Outcome{Kind: KindHeld, TUI: &r}, "prj", true, "held", "", ""},
		{Outcome{Kind: KindQueued, TUI: &r}, "", true, "queued", "", ""},
		{Outcome{Kind: KindNotRunning}, "", false, "", ReasonNotRunning, ""},
		{Outcome{Kind: KindNotRunning, Reason: ReasonNotRunning}, "prj", false, "", ReasonNotRunning, ""},
		{Outcome{Kind: KindNotRunning, Reason: ReasonOtherStore}, "prj", false, "", ReasonNotRunning, ReasonOtherStore},
		{Outcome{Kind: KindNotAnswering}, "prj", false, "", ReasonNotAnswering, ""},
		{Outcome{Kind: KindOff, TUI: &r}, "", false, "", ReasonRefused, "off"},
		{Outcome{Kind: KindTooMany, TUI: &r}, "", false, "", ReasonRefused, "too_many"},
		{Outcome{Kind: KindBadTarget, TUI: &r}, "", false, "", ReasonRefused, "bad_target"},
		{Outcome{Kind: KindAmbiguousLane}, "prj", false, "", ReasonRefused, "ambiguous_lane"},
		{Outcome{Kind: KindRefused, TUI: &r}, "", false, "", ReasonRefused, ""},
	} {
		j := MCPResult(c.out, c.name, ChosenByLane, 1)
		if j.V != 1 || j.Delivered != c.delivered || j.State != c.state || j.Reason != c.reason || j.Detail != c.detail {
			t.Errorf("%+v: %+v", c.out, j)
		}
		if c.out.TUI != nil && (j.TUI == nil || j.PID != 42 || j.Lane != "prj" || j.TUI.Lane != "prj") {
			t.Errorf("%+v: the TUI: %+v", c.out, j)
		}
		if !c.delivered && j.ChosenBy != "" {
			t.Errorf("%+v: chosen_by %q when not delivered", c.out, j.ChosenBy)
		}
	}
	// asagao open --json keeps the kind (and a name's reason) as the reason, no detail
	if j := MakeResult(Outcome{Kind: KindOff}, "", "", 1); j.Reason != "off" || j.Detail != "" {
		t.Errorf("open --json: %+v", j)
	}
	if j := MakeResult(Outcome{Kind: KindNotRunning, Reason: ReasonOtherStore}, "prj", "", 0); j.Reason != ReasonOtherStore {
		t.Errorf("open --json: %+v", j)
	}
}
