package approval

import (
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The check of an entry of an approval right before it is sent (design-send.md 1.1, 1〜5):
// the same for every place (Asana's push, GitHub's). What the place itself has now (6) is
// the push's own.

// Problem is why an entry of an approval is not sent (Check.Entry).
type Problem int

const (
	ProblemNone Problem = iota
	// ProblemNotSending: the approval is not being sent (not approved, held, done...).
	ProblemNotSending
	// ProblemNoKey: the key cannot be used (its detail says why).
	ProblemNoKey
	// ProblemRevoked: the approval or the entry is revoked (done, discarded, or sent).
	ProblemRevoked
	// ProblemTooOld: approved longer than MaxAge ago.
	ProblemTooOld
	// ProblemAccount: not the account it was approved for.
	ProblemAccount
	// ProblemIncomplete: an entry of the approval is gone (the approval fails, not held).
	ProblemIncomplete
	// ProblemFingerprint: the approval's entries are not those approved.
	ProblemFingerprint
	// ProblemSignature: the entry's signature is not the key's.
	ProblemSignature
	// ProblemEntryChanged: the entry is not its copy approved.
	ProblemEntryChanged
)

// Record is an approval as the check reads it: its entries (Ops, in their order) with
// their copies and signatures.
type Record struct {
	ID          string
	State       string
	Account     string
	Fingerprint string
	ApprovedBy  string
	ApprovedAt  time.Time
	OpCount     int
	Ops         []outbox.Op
}

// Verifier is the key that signed the approvals, and the list of the revoked ones.
type Verifier interface {
	Verify(msg []byte, sig string) (bool, error)
	Revoked(id string) (bool, error)
}

// Check is what an entry is checked with.
type Check struct {
	Key Verifier // nil: no key (nothing is sent)
	Now time.Time
	// Me is the account the store syncs ("" when it is not known, or the place has its own
	// check of the account: not compared).
	Me string
	// Unmarshal decodes the copies (termsafe.Unmarshal).
	Unmarshal func([]byte, any) error
	// Real gives what a placeholder an entry named became, once the push made it ("" when
	// it did not): SameAsApproved.
	Real func(string) string
	// Ignore gives the keys of entry op's payload the push itself writes as it sends it
	// (nil: none): they are left out of both the payload and its copy when they are compared
	// (design-send.md 1.1 の 5, a GitHub create's time and where it looked for it).
	Ignore func(op outbox.Op) []string
}

// withoutKeys is m without keys (m itself when there is none to drop).
func withoutKeys(m map[string]any, keys []string) map[string]any {
	if len(keys) == 0 || m == nil {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// PlaceOf is an entry's place as its approval's fingerprint and signature have it (the
// outbox's place column: Asana's is "asana").
func PlaceOf(op outbox.Op) string {
	if op.Place == "" {
		return "asana"
	}
	return op.Place
}

// Entry checks entry op of approval rec (design-send.md 1.1, 1〜5): ProblemNone when it may
// be sent as approved; else the problem, and its detail (ProblemNoKey's error).
func (c Check) Entry(rec Record, op outbox.Op) (Problem, string) {
	if rec.State != StateSending {
		return ProblemNotSending, ""
	}
	if c.Key == nil {
		return ProblemNoKey, "-"
	}
	if revoked, err := c.Key.Revoked(op.ApprovalID); err != nil {
		return ProblemNoKey, err.Error()
	} else if revoked {
		return ProblemRevoked, ""
	}
	if rec.ApprovedAt.IsZero() || c.Now.Sub(rec.ApprovedAt) > MaxAge {
		return ProblemTooOld, ""
	}
	if c.Me != "" && rec.Account != c.Me {
		return ProblemAccount, ""
	}
	if len(rec.Ops) < rec.OpCount {
		return ProblemIncomplete, ""
	}
	// every entry of the approval, as approved, makes the fingerprint approved
	copies := make([]CopyRow, 0, len(rec.Ops))
	for _, o := range rec.Ops {
		cp, err := ParseApproved(o.Approved, c.Unmarshal)
		if err != nil {
			return ProblemFingerprint, ""
		}
		copies = append(copies, CopyRow{Seq: o.ApprovalSeq, Kind: string(o.Kind), Place: PlaceOf(o), Copy: cp})
	}
	if fp, err := Fingerprint(rec.Account, FPRows(copies)); err != nil || fp != rec.Fingerprint || len(rec.Ops) != rec.OpCount {
		return ProblemFingerprint, ""
	}
	if revoked, err := c.Key.Revoked(EntryID(op.ApprovalID, op.ApprovalSeq)); err != nil {
		return ProblemNoKey, err.Error()
	} else if revoked {
		return ProblemRevoked, ""
	}
	ok, err := c.Key.Verify(SignedMessage(Signed{ApprovalID: op.ApprovalID, Seq: op.ApprovalSeq, OutboxID: op.ID,
		Kind: string(op.Kind), Place: PlaceOf(op), Approved: op.Approved, Fingerprint: rec.Fingerprint,
		ApprovedBy: rec.ApprovedBy, ApprovedAt: rec.ApprovedAt}), op.Signature)
	if err != nil {
		return ProblemNoKey, err.Error()
	}
	if !ok || !ApprovedBy(rec.ApprovedBy).Valid() {
		return ProblemSignature, ""
	}
	cp, err := ParseApproved(op.Approved, c.Unmarshal)
	if err != nil {
		return ProblemEntryChanged, ""
	}
	approvedPayload, payload := cp.Payload, op.Payload
	if c.Ignore != nil {
		ignored := c.Ignore(op)
		approvedPayload, payload = withoutKeys(approvedPayload, ignored), withoutKeys(payload, ignored)
	}
	if !sameEntry(cp.TaskGID, approvedPayload, cp.Base, op.TaskGID, payload, op.Base, c.Real) {
		return ProblemEntryChanged, ""
	}
	return ProblemNone, ""
}
