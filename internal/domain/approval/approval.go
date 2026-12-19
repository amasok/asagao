// Package approval holds the rules of the approvals of the agents' writes (Issue #246,
// openspec/changes/agent-write-approval): with [write] approval = "required", what an
// agent (MCP, the CLI) writes is queued awaiting the user's approval instead of being sent.
// One call of an entry point is one approval: its outbox entries carry its ID (apv_…) and
// their number in it (seq). It has the states of an approval, its ID, the decision an entry
// point puts in the context of each call (Decision), the fingerprint of what it holds
// (Fingerprint) and its one-line summary (Summary).
//
// The approvers are the human entry points (ApprovedBy): the TUI now, asagao web (Issue
// #247, user:web) later, on the same entries, fingerprint and signature.
package approval

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
)

// States of an approval (the approvals state column). An outbox entry of an approval is
// outbox.StateAwaitingApproval until it is approved. An approved one is sending until
// all of its entries are sent (done), or a check stops it (held) or Asana refuses it
// (failed).
const (
	StateAwaiting  = "awaiting_approval"
	StateSending   = "sending"
	StateHeld      = "held"
	StateFailed    = "failed"
	StateDone      = "done"
	StateDiscarded = "discarded"
)

// ApprovedBy is who approved: a human entry point. The store checks it is one of these
// (Valid) and keeps no CHECK on the column, so that #247 adds user:web without a new table.
type ApprovedBy string

const (
	ByTUI ApprovedBy = "user:tui"
	ByWeb ApprovedBy = "user:web"
)

// Valid reports whether b is a human entry point that may approve.
func (b ApprovedBy) Valid() bool { return b == ByTUI || b == ByWeb }

// IDPrefix starts every approval ID.
const IDPrefix = "apv_"

// idLen is the number of base32 characters after IDPrefix (100 bits).
const idLen = 20

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewID returns a new approval ID read from rand (crypto/rand.Reader in the entry points:
// the domain does not read the random source itself).
func NewID(rand io.Reader) (string, error) {
	b := make([]byte, 13)
	if _, err := io.ReadFull(rand, b); err != nil {
		return "", fmt.Errorf("approval id: %w", err)
	}
	return IDPrefix + idEncoding.EncodeToString(b)[:idLen], nil
}

// ValidID reports whether s is an approval ID (apv_ and 20 lower-case base32 characters),
// or one of its entries (the ID, # and its seq, a positive number without leading zeros).
func ValidID(s string) bool {
	id, seq, hasSeq := strings.Cut(s, "#")
	if hasSeq {
		n, err := strconv.Atoi(seq)
		if err != nil || n <= 0 || strconv.Itoa(n) != seq {
			return false
		}
	}
	rest, ok := strings.CutPrefix(id, IDPrefix)
	if !ok || len(rest) != idLen {
		return false
	}
	for _, r := range rest {
		if !(r >= 'a' && r <= 'z' || r >= '2' && r <= '7') {
			return false
		}
	}
	return true
}

// WebPath is the page of approval id in asagao web (/a/<id>, Issue #247 design.md 5 章)
// when it is in a state the web may approve (awaiting it, held or failed), "" otherwise
// or when id is not an approval's ID (an entry's ID with # included).
func WebPath(id, state string) string {
	if !ValidID(id) || strings.Contains(id, "#") {
		return ""
	}
	switch state {
	case StateAwaiting, StateHeld, StateFailed:
		return "/a/" + id
	}
	return ""
}

// Decision is what an entry point decided for one call: Off (the writes go to the outbox
// as before) or Queue (they wait for approval ID, written by By with Tool).
//
// Building marks the approval of a batch (Issue #294, design-batch.md 3 章): made being
// built (building = 1), so that it cannot be approved until the batch finished it
// (FinishBatch). Rationale is the batch's reason, written with the approval's row (it
// never changes after).
type Decision struct {
	Queue     bool
	ID        string
	By        string
	Tool      string
	Building  bool
	Rationale string
	// Lane is the approval's lane (lane.go): "" or ValidLane. Only a filter: it is not
	// in the fingerprint nor the signature.
	Lane string
}

// Off is the decision of a call whose writes are not held for approval.
func Off() Decision { return Decision{} }

// Queue is the decision of a call whose writes wait for approval id.
func Queue(id, by, tool string) Decision { return Decision{Queue: true, ID: id, By: by, Tool: tool} }

type decisionKey struct{}
type managingKey struct{}

// WithDecision returns ctx carrying d.
func WithDecision(ctx context.Context, d Decision) context.Context {
	return context.WithValue(ctx, decisionKey{}, d)
}

// DecisionFrom returns the decision ctx carries, if any.
func DecisionFrom(ctx context.Context) (Decision, bool) {
	d, ok := ctx.Value(decisionKey{}).(Decision)
	return d, ok
}

// QueueFrom returns the Queue decision ctx carries (false when it carries none, or Off).
func QueueFrom(ctx context.Context) (Decision, bool) {
	d, ok := DecisionFrom(ctx)
	return d, ok && d.Queue && d.ID != ""
}

// Managing returns ctx marked as the approvals' own (approve, discard, settle): it may
// change the entries of an approval.
func Managing(ctx context.Context) context.Context {
	return context.WithValue(ctx, managingKey{}, true)
}

// IsManaging reports whether ctx is marked by Managing.
func IsManaging(ctx context.Context) bool {
	b, _ := ctx.Value(managingKey{}).(bool)
	return b
}

type webVerifiedKey struct{}

// WithWebVerified returns ctx marked as asagao web's change of an approval whose passkey
// was checked (Issue #294, design-web-edit.md 2 章): the store lets asagao web change an
// approval's entries (edit, take out, add) only with it. Only app.Approvals.EditVerified
// marks a context so (archtest).
func WithWebVerified(ctx context.Context) context.Context {
	return context.WithValue(ctx, webVerifiedKey{}, true)
}

// WebVerified reports whether ctx is marked by WithWebVerified.
func WebVerified(ctx context.Context) bool {
	b, _ := ctx.Value(webVerifiedKey{}).(bool)
	return b
}

// FPRow is one entry in the fingerprint: its number in the approval, kind, place
// ("asana" or "github"), target (the task_gid column), what it changes from (before, the
// cached values) and what it sends (after: its payload as it is).
type FPRow struct {
	Seq    int            `json:"seq"`
	Kind   string         `json:"kind"`
	Place  string         `json:"place"`
	Target string         `json:"target"`
	Before map[string]any `json:"before"`
	After  map[string]any `json:"after"`
}

// fpVersion starts the text the fingerprint is made from.
const fpVersion = "asagao-approval-fp-v1"

// Fingerprint is the SHA-256 (64 hex digits) of the JSON ["asagao-approval-fp-v1",
// account, rows]: the same rows give the same text (json.Marshal orders the keys of maps).
// account is the user the entries are sent as (Asana's gid, GitHub's login).
func Fingerprint(account string, rows []FPRow) (string, error) {
	if rows == nil {
		rows = []FPRow{}
	}
	for i := range rows {
		if rows[i].Before == nil {
			rows[i].Before = map[string]any{}
		}
		if rows[i].After == nil {
			rows[i].After = map[string]any{}
		}
	}
	b, err := json.Marshal([]any{fpVersion, account, rows})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ShortFingerprint is the first 12 digits of fp, as the answers and screens show it.
func ShortFingerprint(fp string) string {
	if len(fp) > 12 {
		return fp[:12]
	}
	return fp
}

// SummaryLen is how many characters a summary keeps.
const SummaryLen = 60

// Summary is the one line of an approval in a list: the name of what it changes and what
// it changes ("name: a, b"), on one line (oneline.String: no control characters, breaks
// and tabs made spaces) and cut to SummaryLen characters. It is only shown, never part of
// the fingerprint.
func Summary(name string, changes []string) string {
	var parts []string
	for _, c := range changes {
		if c = oneline.String(c); c != "" {
			parts = append(parts, c)
		}
	}
	s := oneline.String(name)
	if len(parts) > 0 {
		if s != "" {
			s += ": "
		}
		s += strings.Join(parts, ", ")
	}
	if utf8.RuneCountInString(s) <= SummaryLen {
		return s
	}
	return string([]rune(s)[:SummaryLen-1]) + "…"
}
