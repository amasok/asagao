package ghsync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/github"
)

// A whole request GitHub answered (200) with an error and no data is a refusal, not "no
// answer": the entry must not stay pending to be sent again at every sync.
func TestAttackAnsweredRefusalOfWholeRequest(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setsFail = []error{&github.APIError{Status: 200, Type: "UNPROCESSABLE", Message: "Field value is invalid", Refused: true}}
	e.p.Push(context.Background())
	ops := e.ops(t)
	if len(ops) != 1 || ops[0].State != outbox.StateFailed {
		t.Fatalf("an answered refusal left the entry as %+v", ops)
	}
}

// Changes queued while no account was known ("") are sent as the current one (the
// payload's documentation says so).
func TestAttackUnknownViewerSends(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "")
	if res := e.push(t); res.Sent != 1 {
		t.Fatalf("result %+v", res)
	}
}

// With the reads of a sync already spent, an entry is left for the next send: it is not
// taken for another account's (and no "account" block is recorded).
func TestAttackReadsSpent(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	res, err := e.p.push(context.Background(), false, &pushBudget{reads: PushReads})
	if err != nil {
		t.Fatal(err)
	}
	if res.Held != "" || res.Remaining != 1 || len(e.f.sets) != 0 {
		t.Fatalf("result %+v", res)
	}
	if got := state(t, e.st)[keyPushBlocked]; got != "" {
		t.Errorf("blocked %q", got)
	}
}
