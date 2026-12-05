package sync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for sending confirmed changes and appends (Issue #165, design 3.2).

func TestAttackConfirmedAsanaClearedIsDropped(t *testing.T) {
	a, s, st := newConfirmPush(t, "o2", "")
	ctx := context.Background()
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"})
	a.set("", "") // cleared in Asana
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.putCount() != 0 || len(res.Discarded) != 1 || !res.Discarded[0].BeforeChanged {
		t.Fatalf("puts %d, result %+v", a.putCount(), res)
	}
	if !strings.Contains(res.Discarded[0].Reason, "（空）") {
		t.Fatalf("reason = %q", res.Discarded[0].Reason)
	}
	if f := cachedField(t, st, "cf1"); f.Value != nil {
		t.Fatalf("cache = %+v, want empty", f)
	}
}

func TestAttackConfirmedFromEmptyAsanaFilledMeanwhile(t *testing.T) {
	a, s, st := newConfirmPush(t, "", "")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: nil})
	a.set("o3", "")
	res, err := s.Push(context.Background())
	if err != nil || a.putCount() != 0 || len(res.Discarded) != 1 {
		t.Fatalf("puts %d, result %+v, %v", a.putCount(), res, err)
	}
}

func TestAttackPlainSetStillConflicts(t *testing.T) {
	a, s, st := newConfirmPush(t, "o2", "")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o1"})
	a.set("o3", "")
	res, err := s.Push(context.Background())
	if err != nil || res.Conflicts != 1 || a.putCount() != 0 || len(res.Discarded) != 0 {
		t.Fatalf("puts %d, result %+v, %v", a.putCount(), res, err)
	}
}

func TestAttackConfirmedAppendDroppedNotAppendedAgain(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "A"})
	a.set("o1", "A C")
	res, err := s.Push(context.Background())
	if err != nil || a.putCount() != 0 || len(res.Discarded) != 1 || !res.Discarded[0].BeforeChanged {
		t.Fatalf("puts %d, result %+v, %v", a.putCount(), res, err)
	}
	if f := cachedField(t, st, "cf4"); f.Value != "A C" {
		t.Fatalf("cache = %+v", f)
	}
}

func TestAttackAppendToClearedAsana(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	a.set("o1", "")
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 || a.pr != "B" {
		t.Fatalf("result %+v, %v, Asana %q", res, err, a.pr)
	}
}

func TestAttackAppendUnchangedAsanaSendsOnce(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 || a.pr != "A B" || a.putCount() != 1 {
		t.Fatalf("result %+v, %v, Asana %q, %d PUT", res, err, a.pr, a.putCount())
	}
	// A second push has nothing to send.
	if _, err := s.Push(context.Background()); err != nil || a.putCount() != 1 {
		t.Fatalf("%d PUT after a second push, %v", a.putCount(), err)
	}
}

func TestAttackAppendPushTimeOverTheLimit(t *testing.T) {
	// Asana's text grew meanwhile: the texts appended again would pass 1024 characters.
	a, s, st := newConfirmPush(t, "o1", "A")
	ctx := context.Background()
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "BBBB"})
	a.set("o1", strings.Repeat("x", 1022))
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if a.putCount() != 0 || len(a.pr) > 1024 {
		t.Fatalf("sent a text over the limit: %d PUT, %d bytes", a.putCount(), len(a.pr))
	}
	// It must not stay pending for ever without a word: it has to be failed, dropped or conflicted.
	ops, _ := st.ListOps(ctx)
	t.Logf("result %+v, ops %+v", res, ops)
	if res.Failed == 0 && len(res.Discarded) == 0 && res.Conflicts == 0 {
		t.Fatalf("over the limit at push time is silent: %+v", res)
	}
}

func TestAttackAppendAtPushTimeExactlyTheLimit(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "BB"})
	a.set("o1", strings.Repeat("x", 1021)) // + " BB" = 1024
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 || len([]rune(a.pr)) != 1024 {
		t.Fatalf("result %+v, %v, %d runes", res, err, len([]rune(a.pr)))
	}
}

func TestAttackDroppedDoesNotTouchOtherFieldsOp(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st,
		readmodel.FieldWrite{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"},
		readmodel.FieldWrite{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "A"})
	a.set("o3", "A") // only the priority changed
	res, err := s.Push(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Discarded) != 1 || res.Sent != 1 || a.pr != "A B" || a.priority != "o3" {
		t.Fatalf("result %+v, Asana %q/%q", res, a.priority, a.pr)
	}
	if f := cachedField(t, st, "cf1"); f.Value != "o3" {
		t.Fatalf("priority cache = %+v", f)
	}
}

func TestAttackDropReasonIsTerminalSafe(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Value: "X", Confirmed: true, Expect: "A"})
	a.set("o1", "evil\x1b[2Jtext‮\u0085")
	res, err := s.Push(context.Background())
	if err != nil || len(res.Discarded) != 1 {
		t.Fatalf("result %+v, %v", res, err)
	}
	for _, r := range res.Discarded[0].Reason {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			t.Fatalf("control character %U in reason %q", r, res.Discarded[0].Reason)
		}
	}
	pending, _ := st.PendingDiscards(context.Background())
	if len(pending) != 1 || strings.ContainsRune(pending[0].Reason, 0x1b) {
		t.Fatalf("pending = %+v", pending)
	}
}

func TestAttackPartialWaitsWithoutCountingAttempts(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	ctx := context.Background()
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	a.mu.Lock()
	a.partial = true
	a.mu.Unlock()
	for i := 0; i < 3; i++ { // waits, however many times
		res, err := s.Push(ctx)
		if err != nil || res.Remaining != 1 || res.Failed != 0 || a.putCount() != 0 {
			t.Fatalf("push %d: %+v, %v", i, res, err)
		}
	}
	// (The client remembers a plan without custom fields until it is made again, so the
	// op is sent on a later run: here it only has to stay untouched.)
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 || ops[0].Attempts != 0 || a.pr != "A" {
		t.Fatalf("ops %+v, Asana %q", ops, a.pr)
	}
}

func TestAttackPartialPlainSetStillSends(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf1", Value: "o2"})
	a.mu.Lock()
	a.partial = true
	a.mu.Unlock()
	res, err := s.Push(context.Background())
	if err != nil || res.Sent != 1 || a.priority != "o2" {
		t.Fatalf("result %+v, %v, Asana %q", res, err, a.priority)
	}
}
