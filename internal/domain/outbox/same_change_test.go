package outbox

import "testing"

// SameChange sees a change of anything an entry would send or be compared with, and none of
// what a push records of it (Issue #385).
func TestSameChange(t *testing.T) {
	entry := func() Op {
		return Op{ID: 1, Kind: KindUpdateTask, TaskGID: "t1", State: StatePending,
			Payload: map[string]any{"name": "B"}, Base: map[string]any{"name": "A"}}
	}
	for name, c := range map[string]struct {
		change func(op *Op)
		same   bool
	}{
		"nothing": {func(*Op) {}, true},
		"sending": {func(op *Op) { op.State, op.SentAt, op.Attempts, op.LastError = StateSending, "x", 1, "x" }, true},
		"kind":    {func(op *Op) { op.Kind = KindAddComment }, false},
		"target":  {func(op *Op) { op.TaskGID = "t2" }, false},
		"payload": {func(op *Op) { op.Payload["name"] = "C" }, false},
		"base":    {func(op *Op) { op.Base["name"] = "C" }, false},
	} {
		op := entry()
		c.change(&op)
		if got := SameChange(entry(), op); got != c.same {
			t.Errorf("%s: %v, want %v", name, got, c.same)
		}
	}
}
