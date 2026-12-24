package ghsync

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/github"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// lostAnswer is a client whose SetFields reaches GitHub (the value is set) but the answer
// never comes back, for the first n requests.
type lostAnswer struct {
	*fakeClient
	mu2 sync.Mutex
	n   int
}

func (l *lostAnswer) SetFields(ctx context.Context, sets []ghmodel.FieldSet) ([]error, error) {
	errs, err := l.fakeClient.SetFields(ctx, sets)
	l.mu2.Lock()
	defer l.mu2.Unlock()
	if l.n > 0 {
		l.n--
		return nil, errors.New("502 bad gateway")
	}
	return errs, err
}

// The answer is lost after GitHub took the change: the next send reads it, finds it set,
// and does not send a second mutation.
func TestAttackLostAnswerAfterApplied(t *testing.T) {
	e := newPushEnv(t, 1)
	e.p.c = &lostAnswer{fakeClient: e.f, n: 1}
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	if _, err := e.p.Push(context.Background()); err == nil {
		t.Fatal("no error for the lost answer")
	}
	if ops := e.ops(t); len(ops) != 1 || ops[0].State != outbox.StatePending {
		t.Fatalf("entry %+v", ops)
	}
	res := e.push(t)
	if res.Sent != 1 || len(e.f.sets) != 1 || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v, %d mutations, ops %v", res, len(e.f.sets), e.ops(t))
	}
}

// One request with three entries: NOT_FOUND for one drops that one only, the others are sent.
func TestAttackPartialNotFound(t *testing.T) {
	e := newPushEnv(t, 3)
	for i := range 3 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	e.f.setFail[itemN(1)] = gqlErr{"NOT_FOUND", "Could not resolve to a node with the global id of '" + itemN(1) + "'"}
	res := e.push(t)
	if res.Sent != 2 || len(res.Discarded) != 1 || res.Discarded[0].Reason != ReasonItemGone || res.Failed != 0 || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v ops %v", res, e.ops(t))
	}
	if e.fakeStatus("PVT_1", itemN(0)) != "o_done" || e.fakeStatus("PVT_1", itemN(2)) != "o_done" {
		t.Error("the others were not set")
	}
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 2 {
		t.Errorf("items kept %v (the one not found goes)", ids)
	}
}

// NOT_FOUND tells what was not found only by its text (Issue #139): the project goes with
// the item; a field or an option drops the change as github_option_gone, the item kept;
// anything else fails the change, the item kept.
func TestAttackNotFoundOfWhat(t *testing.T) {
	cases := []struct {
		name, msg   string
		reason      string // the discard's, "" for none
		failed      int
		itemsLeft   int
		stateLeft   outbox.State // the entry's state when it stays
		discardWant int
	}{
		{"project", "Could not resolve to a node with the global id of 'PVT_1'", ReasonItemGone, 0, 1, "", 1},
		{"field", "Could not resolve to a node with the global id of 'F_status'", ReasonOptionGone, 0, 2, "", 1},
		{"option", "The single select option Id does not belong to the field: o_done", ReasonOptionGone, 0, 2, "", 1},
		{"field of project", "Could not find field F_status in project PVT_1", ReasonOptionGone, 0, 2, "", 1},
		{"unknown", "Could not resolve to a node", "", 1, 2, outbox.StateFailed, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPushEnv(t, 2)
			e.queue(t, "PVT_1", item0, "o_done", "U_me")
			e.f.setFail[item0] = gqlErr{"NOT_FOUND", c.msg}
			res := e.push(t)
			if len(res.Discarded) != c.discardWant || res.Failed != c.failed {
				t.Fatalf("result %+v", res)
			}
			if c.reason != "" && res.Discarded[0].Reason != c.reason {
				t.Errorf("reason %q, want %q", res.Discarded[0].Reason, c.reason)
			}
			if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != c.itemsLeft {
				t.Errorf("items kept %v, want %d", ids, c.itemsLeft)
			}
			ops := e.ops(t)
			if c.stateLeft == "" && len(ops) != 0 || c.stateLeft != "" && (len(ops) != 1 || ops[0].State != c.stateLeft) {
				t.Errorf("ops %+v", ops)
			}
		})
	}
}

// One entry with a validation error fails alone; the others count as sent, the failed one
// keeps GitHub's (clipped, safe) reason and is not sent again by itself.
func TestAttackPartialValidationError(t *testing.T) {
	e := newPushEnv(t, 3)
	for i := range 3 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	e.f.setFail[itemN(1)] = gqlErr{"UNPROCESSABLE", "bad \x1b[31m value\nsecond line " + strings.Repeat("あ", 500)}
	res := e.push(t)
	if res.Sent != 2 || res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	ops := e.ops(t)
	if len(ops) != 1 || ops[0].State != outbox.StateFailed {
		t.Fatalf("ops %+v", ops)
	}
	if strings.ContainsAny(ops[0].LastError, "\x1b\n") || len([]rune(ops[0].LastError)) > MaxMessage+60 {
		t.Errorf("reason not safe or too long: %q", ops[0].LastError)
	}
	before := len(e.f.sets)
	e.push(t)
	if len(e.f.sets) != before {
		t.Error("a failed entry was sent again")
	}
}

// INSUFFICIENT_SCOPES for the whole request holds the sends without verify marks, and
// leaves every entry pending.
func TestAttackScopeWholeRequest(t *testing.T) {
	e := newPushEnv(t, 3)
	for i := range 3 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	e.f.setsFail = []error{&github.APIError{Status: 200, Type: "INSUFFICIENT_SCOPES", Message: "scopes"}}
	res, _ := e.p.Push(context.Background())
	if res.Held != HeldScope || res.Remaining != 3 {
		t.Fatalf("result %+v", res)
	}
	for _, op := range e.ops(t) {
		if op.State != outbox.StatePending || op.Attempts != 0 {
			t.Errorf("entry %+v", op)
		}
	}
}

// INSUFFICIENT_SCOPES in the middle of a batch: the ones after are put back, not lost.
func TestAttackScopeInMiddleOfBatch(t *testing.T) {
	e := newPushEnv(t, 3)
	for i := range 3 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	e.f.setFail[itemN(1)] = gqlErr{"INSUFFICIENT_SCOPES", "scopes"}
	res := e.push(t)
	if res.Held != HeldScope || res.Sent != 1 || res.Remaining != 2 {
		t.Fatalf("result %+v", res)
	}
	for _, op := range e.ops(t) {
		if op.State != outbox.StatePending {
			t.Errorf("entry %+v", op)
		}
	}
}

// The secondary pause doubles from 60 s and stops at 15 minutes.
func TestAttackSecondaryPauseCap(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	var waits []time.Duration
	for range 8 {
		e.f.setsFail = []error{secondaryErr{}}
		res := e.push(t)
		until, err := time.Parse(time.RFC3339, res.HeldUntil)
		if res.Held != HeldPause || err != nil {
			t.Fatalf("result %+v", res)
		}
		waits = append(waits, until.Sub(e.now).Round(time.Second))
		e.now = until
	}
	want := []time.Duration{60, 120, 240, 480, 900, 900, 900, 900}
	for i, w := range want {
		if waits[i] != w*time.Second {
			t.Fatalf("pauses %v, want %v seconds", waits, want)
		}
	}
}

// 61 changes: 60 go within a minute, the last waits for the next minute.
func TestAttackMinuteLimit(t *testing.T) {
	e := newPushEnv(t, 61)
	for i := range 61 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	res := e.push(t)
	if res.Sent != 60 || res.Remaining != 1 {
		t.Fatalf("result %+v", res)
	}
	total := 0
	for _, s := range e.f.sets {
		total += len(s)
	}
	if total != 60 {
		t.Fatalf("%d fields set in a minute", total)
	}
	e.now = e.now.Add(61 * time.Second)
	if res := e.push(t); res.Sent != 1 || res.Remaining != 0 {
		t.Fatalf("next minute %+v", res)
	}
}

// GitHub's value was cleared meanwhile: that is a change too (conflict); our clear on a
// field GitHub has none for is already done.
func TestAttackConflictWhenGitHubCleared(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.queue(t, "PVT_1", itemN(1), "", "U_me") // our clear
	e.f.mu.Lock()
	for _, id := range []string{item0, itemN(1)} {
		for j, it := range e.f.items["PVT_1"] {
			if it.ID == id {
				it.Values = map[string]ghmodel.FieldValue{}
				e.f.items["PVT_1"][j] = it
			}
		}
	}
	e.f.mu.Unlock()
	res := e.push(t)
	if res.Conflicts != 1 || res.Sent != 1 || len(e.f.sets) != 0 {
		t.Fatalf("result %+v sets %v", res, e.f.sets)
	}
}

// A message naming the option dropped from the definition drops the change as
// github_option_gone; an unrelated validation error fails it.
func TestAttackOptionGoneAndFailed(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.queue(t, "PVT_1", itemN(1), "o_done", "U_me")
	e.f.setFail[item0] = gqlErr{"UNPROCESSABLE", "The option o_done does not exist"}
	e.f.setFail[itemN(1)] = gqlErr{"UNPROCESSABLE", "Something else"}
	res := e.push(t)
	if len(res.Discarded) != 1 || res.Discarded[0].Reason != ReasonOptionGone || res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	// The item stays in the cache when only its option is gone.
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 2 {
		t.Errorf("items kept %v", ids)
	}
}

// Two sends at once: GitHub is asked for the change once.
func TestAttackConcurrentPush(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.p.Push(context.Background()); err != nil && !errors.Is(err, readmodel.ErrPushBusy) {
				t.Errorf("push: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(e.f.sets) != 1 {
		t.Fatalf("%d mutations", len(e.f.sets))
	}
}

// A pause set in the past or far in the future is bounded.
func TestAttackPauseBounds(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setsFail = []error{&ghmodel.RateLimitedError{Until: e.now.Add(100 * 24 * time.Hour)}}
	res := e.push(t)
	until, _ := time.Parse(time.RFC3339, res.HeldUntil)
	if res.Held != HeldPause || until.Sub(e.now) > MaxPause+time.Second {
		t.Fatalf("result %+v", res)
	}
}
