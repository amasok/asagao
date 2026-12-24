package approval

import (
	"context"
	"testing"
)

// The strings of the states are those of the database and the JSON: they never change.
func TestStates(t *testing.T) {
	for _, tc := range []struct {
		s                  State
		text               string
		approvable, listed bool
	}{
		{StateAwaiting, "awaiting_approval", true, true},
		{StateHeld, "held", true, true},
		{StateFailed, "failed", true, true},
		{StateSending, "sending", false, true},
		{StateBuildFailed, "build_failed", false, true},
		{StateDone, "done", false, false},
		{StateDiscarded, "discarded", false, false},
		{StateAbandoned, "abandoned", false, false},
		{"", "", false, false},
		{"Held", "Held", false, false},
	} {
		if string(tc.s) != tc.text {
			t.Errorf("%q is written %q", tc.text, string(tc.s))
		}
		if got := tc.s.Approvable(); got != tc.approvable {
			t.Errorf("%q approvable = %v", tc.s, got)
		}
		if got := tc.s.Listed(); got != tc.listed {
			t.Errorf("%q listed = %v", tc.s, got)
		}
		if got := Choosable(tc.s, true); got != tc.approvable {
			t.Errorf("%q, sealed: choosable = %v", tc.s, got)
		}
		if Choosable(tc.s, false) {
			t.Errorf("%q, its call not ended: choosable", tc.s)
		}
	}
}

// Only Off lets the writes through as before; the zero Decision is neither Off nor Queue.
func TestDecisionIsMadeByItsFunctions(t *testing.T) {
	q := Queue("apv_x", "mcp:x", "write_batch").WithLane("l").ForBatch("why")
	if q.IsOff() || q.ID() != "apv_x" || q.By() != "mcp:x" || q.Tool() != "write_batch" || q.Lane() != "l" || !q.Building() || q.Rationale() != "why" {
		t.Errorf("queue = %+v", q)
	}
	if !Off().IsOff() || (Decision{}).IsOff() {
		t.Error("Off is not off, or the zero Decision is")
	}
	for name, tc := range map[string]struct {
		d      Decision
		queued bool
	}{"queue": {q, true}, "no ID": {Queue("", "mcp:x", "t"), false}, "off": {Off(), false}, "zero": {Decision{}, false}} {
		ctx := WithDecision(context.Background(), tc.d)
		if _, ok := QueueFrom(ctx); ok != tc.queued {
			t.Errorf("%s: queued = %v", name, ok)
		}
		if _, ok := DecisionFrom(ctx); !ok { // (no human entry point: it approves nothing)
			t.Errorf("%s: no decision", name)
		}
	}
}
