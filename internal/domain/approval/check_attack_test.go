package approval

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #246 段 4: the check Asana's push and GitHub's both make (Check.Entry): its bounds
// stay as Asana's own check had them (MaxAge exactly, no key, a revoked approval or entry).

type fakeKey struct {
	revoked   map[string]bool
	verifyErr error
	revokeErr error
	badSig    bool
}

func (k *fakeKey) Verify(msg []byte, sig string) (bool, error) {
	if k.verifyErr != nil {
		return false, k.verifyErr
	}
	return !k.badSig && sig == string(msg), nil
}

func (k *fakeKey) Revoked(id string) (bool, error) {
	if k.revokeErr != nil {
		return false, k.revokeErr
	}
	return k.revoked[id], nil
}

var checkNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

const checkID = "apv_abcdefghijklmnopqrst"

// checkEnv is an approved record of two entries, the second a GitHub one.
func checkEnv(t *testing.T) (Record, *fakeKey) {
	t.Helper()
	at := checkNow.Add(-time.Hour)
	copies := []Approved{
		{TaskGID: "t1", Payload: map[string]any{"due_on": "2026-12-24"}, Base: map[string]any{"due_on": "2026-12-20"}},
		{TaskGID: "gh:PVTI_1", Payload: map[string]any{"value": "O_D"}, Base: map[string]any{"value": "O_T"}},
	}
	places := []string{"", "github"}
	kinds := []outbox.Kind{outbox.KindUpdateTask, outbox.KindGitHubSetField}
	rec := Record{ID: checkID, State: StateSending, Account: "me", ApprovedBy: string(ByTUI), ApprovedAt: at, OpCount: 2}
	var rows []CopyRow
	for i, c := range copies {
		js, err := c.JSON()
		if err != nil {
			t.Fatal(err)
		}
		op := outbox.Op{ID: int64(10 + i), ApprovalID: checkID, ApprovalSeq: i + 1, Kind: kinds[i], Place: places[i],
			TaskGID: c.TaskGID, Payload: c.Payload, Base: c.Base, Approved: js}
		rec.Ops = append(rec.Ops, op)
		rows = append(rows, CopyRow{Seq: i + 1, Kind: string(op.Kind), Place: PlaceOf(op), Copy: c})
	}
	fp, err := Fingerprint("me", FPRows(rows))
	if err != nil {
		t.Fatal(err)
	}
	rec.Fingerprint = fp
	for i := range rec.Ops {
		op := rec.Ops[i]
		rec.Ops[i].Signature = string(SignedMessage(Signed{ApprovalID: checkID, Seq: op.ApprovalSeq, OutboxID: op.ID,
			Kind: string(op.Kind), Place: PlaceOf(op), Approved: op.Approved, Fingerprint: fp, ApprovedBy: rec.ApprovedBy, ApprovedAt: at}))
	}
	return rec, &fakeKey{revoked: map[string]bool{}}
}

func (e Check) entry(rec Record, i int) Problem {
	p, _ := e.Entry(rec, rec.Ops[i])
	return p
}

func newCheck(k Verifier) Check {
	return Check{Key: k, Now: checkNow, Me: "me", Unmarshal: json.Unmarshal}
}

func TestCheckEntryAcceptsApproved(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	for i := range rec.Ops {
		if p := c.entry(rec, i); p != ProblemNone {
			t.Fatalf("entry %d: problem %d", i, p)
		}
	}
}

// Approved exactly MaxAge ago is still sent; a nanosecond more is too old. (Asana's own
// check was `> MaxAge`.)
func TestCheckEntryMaxAgeBoundary(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	rec.ApprovedAt = checkNow.Add(-MaxAge)
	resign(t, &rec)
	if p := c.entry(rec, 0); p != ProblemNone {
		t.Fatalf("exactly MaxAge: problem %d", p)
	}
	rec.ApprovedAt = checkNow.Add(-MaxAge - time.Nanosecond)
	resign(t, &rec)
	if p := c.entry(rec, 0); p != ProblemTooOld {
		t.Fatalf("MaxAge+1ns: problem %d", p)
	}
	rec.ApprovedAt = time.Time{}
	if p := c.entry(rec, 0); p != ProblemTooOld {
		t.Fatalf("no approval time: problem %d", p)
	}
	// an approval dated in the future (a clock set back) is not "too old"
	rec.ApprovedAt = checkNow.Add(time.Hour)
	resign(t, &rec)
	if p := c.entry(rec, 0); p != ProblemNone {
		t.Fatalf("future: problem %d", p)
	}
}

// resign signs the entries of rec again as they are (after the test changed its time).
func resign(t *testing.T, rec *Record) {
	t.Helper()
	for i := range rec.Ops {
		op := rec.Ops[i]
		rec.Ops[i].Signature = string(SignedMessage(Signed{ApprovalID: checkID, Seq: op.ApprovalSeq, OutboxID: op.ID,
			Kind: string(op.Kind), Place: PlaceOf(op), Approved: op.Approved, Fingerprint: rec.Fingerprint, ApprovedBy: rec.ApprovedBy, ApprovedAt: rec.ApprovedAt}))
	}
}

func TestCheckEntryNoKeyAndKeyErrors(t *testing.T) {
	rec, k := checkEnv(t)
	if p, _ := (Check{Now: checkNow, Unmarshal: json.Unmarshal}).Entry(rec, rec.Ops[0]); p != ProblemNoKey {
		t.Fatalf("no key: problem %d", p)
	}
	k.verifyErr = errors.New("key file is group writable")
	p, detail := newCheck(k).Entry(rec, rec.Ops[0])
	if p != ProblemNoKey || detail == "" {
		t.Fatalf("verify error: %d %q", p, detail)
	}
	k.verifyErr = nil
	k.revokeErr = errors.New("unreadable list")
	if p, detail := newCheck(k).Entry(rec, rec.Ops[0]); p != ProblemNoKey || detail == "" {
		t.Fatalf("revocation list unreadable: %d %q", p, detail)
	}
}

func TestCheckEntryRevoked(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	k.revoked[EntryID(checkID, 1)] = true
	if p := c.entry(rec, 0); p != ProblemRevoked {
		t.Fatalf("revoked entry 1: %d", p)
	}
	if p := c.entry(rec, 1); p != ProblemNone {
		t.Fatalf("entry 2 is not revoked with entry 1: %d", p)
	}
	k.revoked = map[string]bool{checkID: true}
	for i := range rec.Ops {
		if p := c.entry(rec, i); p != ProblemRevoked {
			t.Fatalf("revoked approval, entry %d: %d", i, p)
		}
	}
}

func TestCheckEntryStateAccountAndGone(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	for _, s := range []string{StateAwaiting, StateHeld, StateDone, StateFailed, ""} {
		r := rec
		r.State = s
		if p := c.entry(r, 0); p != ProblemNotSending {
			t.Errorf("state %q: %d", s, p)
		}
	}
	other := c
	other.Me = "someone"
	if p := other.entry(rec, 0); p != ProblemAccount {
		t.Errorf("other account: %d", p)
	}
	other.Me = "" // (GitHub's check of the account is its own)
	if p := other.entry(rec, 0); p != ProblemNone {
		t.Errorf("account not compared: %d", p)
	}
	gone := rec
	gone.Ops = rec.Ops[:1]
	if p := c.entry(gone, 0); p != ProblemIncomplete {
		t.Errorf("an entry gone: %d", p)
	}
}

func TestCheckEntryTamper(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	cases := map[string]struct {
		mutate func(r *Record)
		want   Problem
	}{
		"a row added": {func(r *Record) {
			r.Ops = append(r.Ops, r.Ops[0])
			r.OpCount = 3
		}, ProblemFingerprint},
		"an extra row, count kept": {func(r *Record) { r.Ops = append(r.Ops, r.Ops[0]) }, ProblemFingerprint},
		"fingerprint changed":      {func(r *Record) { r.Fingerprint = strings.Repeat("0", 64) }, ProblemFingerprint},
		"copy removed":             {func(r *Record) { r.Ops[1].Approved = "" }, ProblemFingerprint},
		"signature":                {func(r *Record) { r.Ops[1].Signature = "x" }, ProblemSignature},
		"approver not human":       {func(r *Record) { r.ApprovedBy = "mcp:x" }, ProblemSignature},
		"payload rewritten": {func(r *Record) {
			r.Ops[1].Payload = map[string]any{"value": "O_T"}
		}, ProblemEntryChanged},
		"base rewritten": {func(r *Record) {
			r.Ops[1].Base = map[string]any{"value": "O_X"}
		}, ProblemEntryChanged},
		"target rewritten": {func(r *Record) { r.Ops[1].TaskGID = "gh:PVTI_2" }, ProblemEntryChanged},
	}
	for name, tc := range cases {
		r := rec
		r.Ops = append([]outbox.Op(nil), rec.Ops...)
		tc.mutate(&r)
		// the signature of a changed approver is made over the changed text: sign it again
		if name == "approver not human" {
			resign(t, &r)
		}
		if p := c.entry(r, 1); p != tc.want {
			t.Errorf("%s: problem %d, want %d", name, p, tc.want)
		}
	}
	// the same entry on the other place is not the one signed
	r := rec
	r.Ops = append([]outbox.Op(nil), rec.Ops...)
	r.Ops[1].Place = ""
	if p := c.entry(r, 1); p == ProblemNone {
		t.Error("an entry moved to Asana's place was accepted")
	}
}

// A placeholder re-pointed to the real item by the push is still the approved entry.
func TestCheckEntryRealOfPlaceholder(t *testing.T) {
	rec, k := checkEnv(t)
	c := newCheck(k)
	rec.Ops[1].TaskGID = "gh:PVTI_REAL"
	if p := c.entry(rec, 1); p != ProblemEntryChanged {
		t.Fatalf("a rewritten target without Real: %d", p)
	}
	c.Real = func(g string) string {
		if g == "gh:PVTI_1" {
			return "gh:PVTI_REAL"
		}
		return ""
	}
	if p := c.entry(rec, 1); p != ProblemNone {
		t.Fatalf("a target the push re-pointed: %d", p)
	}
	rec.Ops[1].TaskGID = "gh:PVTI_OTHER"
	if p := c.entry(rec, 1); p != ProblemEntryChanged {
		t.Fatalf("another target: %d", p)
	}
}
