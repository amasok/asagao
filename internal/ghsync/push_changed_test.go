package ghsync

import (
	"context"
	"testing"
	"time"
)

// A change queued while a send reads GitHub or waits its second is not lost: the value
// read before is not sent over it, the entry stays with the new value, and the next send
// takes that one to GitHub.
func TestPushChangeQueuedWhileSending(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.push(t) // GitHub has o_done; the last write was just now
	e.queue(t, "PVT_1", item0, "o_x", "U_me")
	changed := false
	e.p.cfg.Sleep = func(ctx context.Context, d time.Duration) error {
		if !changed { // another process changes the field while this one waits
			changed = true
			e.queue(t, "PVT_1", item0, "o_y", "U_me")
		}
		e.now = e.now.Add(d)
		return nil
	}
	e.push(t)
	if !changed {
		t.Fatal("the send did not wait")
	}
	if got := e.fakeStatus("PVT_1", item0); got == "o_x" {
		t.Errorf("GitHub got the value changed meanwhile")
	}
	if ops := e.ops(t); len(ops) != 1 || ops[0].Payload["value"] != "o_y" {
		t.Fatalf("the change queued meanwhile: %+v", ops)
	}
	e.now = e.now.Add(time.Minute)
	e.push(t)
	if got := e.fakeStatus("PVT_1", item0); got != "o_y" || len(e.ops(t)) != 0 {
		t.Errorf("GitHub %q, ops %+v", got, e.ops(t))
	}
}

// A change sent without an answer, then changed again, is sent over what it may have put
// on GitHub (no conflict of the user's own value); going back to the first value is sent
// too, not dropped.
func TestPushChangeAfterNoAnswer(t *testing.T) {
	for _, reached := range []bool{true, false} {
		e := newPushEnv(t, 1)
		id := e.queue(t, "PVT_1", item0, "o_b", "U_me")
		if err := e.st.MarkGitHubOpVerify(context.Background(), id, "no answer"); err != nil {
			t.Fatal(err)
		}
		if reached {
			e.setFake("PVT_1", item0, "o_b")
		}
		e.queue(t, "PVT_1", item0, "o_c", "U_me")
		res := e.push(t)
		if got := e.fakeStatus("PVT_1", item0); got != "o_c" || res.Conflicts != 0 || len(e.ops(t)) != 0 {
			t.Errorf("reached %v: GitHub %q, result %+v, ops %+v", reached, got, res, e.ops(t))
		}

		e = newPushEnv(t, 1)
		id = e.queue(t, "PVT_1", item0, "o_b", "U_me")
		if err := e.st.MarkGitHubOpVerify(context.Background(), id, "no answer"); err != nil {
			t.Fatal(err)
		}
		if reached {
			e.setFake("PVT_1", item0, "o_b")
		}
		e.queue(t, "PVT_1", item0, "o_todo", "U_me") // back to the base
		if ops := e.ops(t); len(ops) != 1 {
			t.Fatalf("reached %v: going back dropped the entry that may have reached GitHub", reached)
		}
		e.push(t)
		if got := e.fakeStatus("PVT_1", item0); got != "o_todo" || len(e.ops(t)) != 0 {
			t.Errorf("reached %v: back: GitHub %q, ops %+v", reached, got, e.ops(t))
		}
	}
}
