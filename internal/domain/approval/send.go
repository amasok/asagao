package approval

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"time"
)

// What the user approves and what is checked before an entry of an approval is sent
// (design.md 6.2, design-send.md 1.1).

// MaxAge is how long an approval may wait to be sent: one approved longer ago is held
// ("approve it again"), so the IDs dropped from the list of the revoked ones (after this
// long) are never sent again.
const MaxAge = 90 * 24 * time.Hour

// SealAfter is how long an approval may stay unsealed: a call that ended without sealing
// it (the process stopped) counts as ended once it is this old. The paths that write seal
// it then (the store's SealStaleApprovals); the read paths only see it as sealed (Stale).
const SealAfter = 10 * time.Minute

// Sealed reports whether an approval with sealedAt (its sealed_at column, "" unsealed)
// made at createdAt (RFC 3339) is sealed at now, or is to be (Stale).
func Sealed(sealedAt, createdAt string, now time.Time) bool {
	return sealedAt != "" || Stale(createdAt, now)
}

// Stale reports whether an approval made at createdAt (RFC 3339) and not sealed is old
// enough at now to count as ended (SealAfter).
func Stale(createdAt string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339Nano, createdAt)
	return err == nil && t.Before(now.Add(-SealAfter))
}

// Approved is the copy of an entry as the user approved it: what it changes (TaskGID),
// what it sends (Payload) and the values it changes from (Base, the before shown). Its
// JSON is the outbox's approved column, signed with the entry.
type Approved struct {
	TaskGID string         `json:"task_gid"`
	Payload map[string]any `json:"payload"`
	Base    map[string]any `json:"base"`
}

// JSON is the copy as the outbox keeps it (json.Marshal orders the keys of the maps, so
// the same copy is the same text).
func (a Approved) JSON() (string, error) {
	b, err := json.Marshal(struct {
		TaskGID string         `json:"task_gid"`
		Payload map[string]any `json:"payload"`
		Base    map[string]any `json:"base"`
	}{a.TaskGID, nonNilMap(a.Payload), nonNilMap(a.Base)})
	return string(b), err
}

// ParseApproved reads a copy (the outbox's approved column).
//
// unmarshal decodes it: termsafe.Unmarshal, the decoding of what the store keeps (its
// strings may hold control characters, from Asana or an agent).
func ParseApproved(s string, unmarshal func([]byte, any) error) (Approved, error) {
	var a Approved
	if s == "" {
		return a, fmt.Errorf("no approved copy")
	}
	err := unmarshal([]byte(s), &a)
	return a, err
}

// Signed is what the signature of an entry of an approval covers (SignedMessage).
type Signed struct {
	ApprovalID  string
	Seq         int
	OutboxID    int64
	Kind        string
	Place       string
	Approved    string // the copy's JSON (Approved.JSON)
	Fingerprint string // the approval's
	ApprovedBy  string
	ApprovedAt  time.Time
}

// signVersion starts the text an entry's signature is made from.
const signVersion = "asagao-approval-v1"

// SignedMessage is the text the signature of an entry is made from: ["asagao-approval-v1",
// approval_id, approval_seq, outbox_id, kind, place, approved, fingerprint, approved_by,
// approved_at (UnixNano)]. The entry's state, attempts, verify and result are not in it.
func SignedMessage(r Signed) []byte {
	b, _ := json.Marshal([]any{signVersion, r.ApprovalID, r.Seq, r.OutboxID, r.Kind, r.Place, r.Approved,
		r.Fingerprint, r.ApprovedBy, strconv.FormatInt(r.ApprovedAt.UnixNano(), 10)})
	return b
}

// EntryID is the ID of entry seq of approval id, as the list of the revoked ones has it
// (apv_…#seq).
func EntryID(id string, seq int) string { return id + "#" + strconv.Itoa(seq) }

// FPRows are the rows of the fingerprint of an approval's entries as their copies say
// (Approved: the before approved, what they send), in their order.
func FPRows(rows []CopyRow) []FPRow {
	out := make([]FPRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, FPRow{Seq: r.Seq, Kind: r.Kind, Place: r.Place, Target: r.Copy.TaskGID,
			Before: r.Copy.Base, After: r.Copy.Payload})
	}
	return out
}

// CopyRow is an entry of an approval with its copy (FPRows).
type CopyRow struct {
	Seq   int
	Kind  string
	Place string
	Copy  Approved
}

// SameAsApproved reports whether an entry now (task gid, payload, base) is the copy a it
// was approved as. The push replaces the local gids an entry names with Asana's once
// what it names is created (an earlier entry of the approval): real gives the gid a local
// one became ("" when it did not), and such a value counts as the local one.
func SameAsApproved(a Approved, taskGID string, payload, base map[string]any, real func(string) string) bool {
	return sameEntry(a.TaskGID, a.Payload, a.Base, taskGID, payload, base, real)
}

// sameEntry is SameAsApproved with the copy's parts given one by one (approvedPayload may
// be the copy's payload without the keys the check leaves out).
func sameEntry(approvedTask string, approvedPayload, approvedBase map[string]any, taskGID string, payload, base map[string]any, real func(string) string) bool {
	norm := func(v any) any { // as the copy was read: JSON's types
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		var out any
		if json.Unmarshal(b, &out) != nil {
			return nil
		}
		return out
	}
	return sameValue(approvedTask, taskGID, real) &&
		sameValue(norm(nonNilMap(approvedPayload)), norm(nonNilMap(payload)), real) &&
		sameValue(norm(nonNilMap(approvedBase)), norm(nonNilMap(base)), real)
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// sameValue compares the approved value a with the value now b (both of JSON's types).
func sameValue(a, b any, real func(string) string) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		if !ok {
			return false
		}
		if av == bv {
			return true
		}
		return real != nil && av != "" && real(av) != "" && real(av) == bv
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, x := range av {
			y, ok := bv[k]
			if !ok || !sameValue(x, y, real) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !sameValue(av[i], bv[i], real) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}
