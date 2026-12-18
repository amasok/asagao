package approval

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// The batches of an agent's writes and their reason (Issue #294, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-batch.md): write_batch and `asagao batch run` give up to
// MaxBatch writes in one call, which wait for approval as one approval, with a reason the
// agent wrote (its rationale).

// MaxBatch is how many writes one batch may give.
const MaxBatch = 50

// StateAbandoned is an approval whose batch was taken back before it was finished (a
// write of it was refused, or it was left being built): its entries are gone, its row is
// kept so that its ID is never made again (design-batch.md 3 章).
const StateAbandoned = "abandoned"

// StateBuildFailed is how the lists show an approval whose batch could not be taken back
// by itself (Build = BuildFailed): it cannot be approved, only discarded. It is never the
// state column.
const StateBuildFailed = "build_failed"

// The values of the building column of an approval.
const (
	BuildDone     = 0 // built (any approval not of a batch)
	BuildBuilding = 1 // its batch is still writing it
	BuildFailed   = 2 // its batch failed and what it wrote touches what is not its own
)

var tBatchLeft = i18n.New("まとめは承認できない状態で残りました。TUI で捨ててください",
	"the batch is left, never to be approved: discard it in the TUI")

// ErrBatchLeft: a batch found failed to be built (BuildFailed: the sweep found it stale
// and could not take it back) when it was to be finished: it is left, never to be
// approved, for the user to discard.
var ErrBatchLeft = i18n.Errorf(tBatchLeft)

var refPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,15}$`)

// ValidRef reports whether s may name a task a batch creates (create_task's ref, used as
// $<ref> by the writes after it).
func ValidRef(s string) bool { return refPattern.MatchString(s) }

var tOutsideChanged = i18n.New("捨てると一緒に消えるものが、確かめたあとに変わりました。もう一度確かめてください",
	"what discarding takes with it changed after it was shown; check it again")

// ErrOutsideChanged: a discard found more going with it (not the approvals' own) than the
// person was shown before saying yes (Issue #294): nothing was discarded.
var ErrOutsideChanged = i18n.Errorf(tOutsideChanged)

// Shown is what a person was shown before discarding the approvals IDs: the keys
// (readmodel.ApprovalOutside.Key) of what is not theirs and goes with them.
type Shown struct {
	IDs  []string
	Keys map[string]bool
}

type shownKey struct{}

// WithShown returns ctx carrying what the person was shown: discarding then refuses when
// more would go with it.
func WithShown(ctx context.Context, s Shown) context.Context {
	return context.WithValue(ctx, shownKey{}, s)
}

// ShownFrom returns what ctx says the person was shown, if anything.
func ShownFrom(ctx context.Context) (Shown, bool) {
	s, ok := ctx.Value(shownKey{}).(Shown)
	return s, ok
}

var groupPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// ValidGroup reports whether s may name a group of a batch's writes (Issue #294): 1 to 64
// ASCII letters, digits, '-', '_' and '.'. A group means something within its batch only:
// a person who takes one of its entries out of the approval takes all of them out.
func ValidGroup(s string) bool { return groupPattern.MatchString(s) }

// The bounds of a reason (design-batch.md 5 章).
const (
	MaxRationaleRunes = 500
	MaxRationaleLines = 20
)

var (
	tRationaleUTF8  = i18n.New("理由が正しい UTF-8 ではありません", "the reason is not valid UTF-8")
	tRationaleLong  = i18n.New("理由が長すぎます (%d 文字。%d 文字まで)", "the reason is too long (%d characters; up to %d)")
	tRationaleLines = i18n.New("理由の行が多すぎます (%d 行。%d 行まで)", "the reason has too many lines (%d; up to %d)")
	tRationaleChar  = i18n.New("理由の %d 文字目に使えない文字 (U+%04X) があります", "the reason has a character it may not have (U+%04[2]X) at character %[1]d")
)

// RationaleError is a reason refused for a character it may not have: At is which
// character (from 1), Rune what it is.
type RationaleError struct {
	At   int
	Rune rune
}

func (e *RationaleError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *RationaleError) Localize(l i18n.Lang) string { return tRationaleChar.F(l, e.At, e.Rune) }

// CheckRationale reads a batch's reason: s without the spaces around it ("" for none),
// or why it is refused. It is never cut: up to MaxRationaleRunes characters and
// MaxRationaleLines lines (\n, U+2028 and U+2029 each start a line), valid UTF-8, without
// the control characters of C0 (but \n and \t), DEL and C1. The characters that change how
// text reads (bidi, invisible, tag characters, variation selectors) are kept: they are
// shown visible where the reason is shown.
func CheckRationale(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) > 4*MaxRationaleRunes { // too long whatever it holds: refused before it is read
		return "", i18n.Errorf(tRationaleLong, utf8.RuneCountInString(s), MaxRationaleRunes)
	}
	if !utf8.ValidString(s) {
		return "", i18n.Errorf(tRationaleUTF8)
	}
	if s == "" {
		return "", nil
	}
	n, lines := 0, 1
	for _, r := range s {
		n++
		switch {
		case r == '\n' || r == ' ' || r == ' ':
			lines++
		case r == '\t':
		case r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f:
			return "", &RationaleError{At: n, Rune: r}
		}
	}
	if n > MaxRationaleRunes {
		return "", i18n.Errorf(tRationaleLong, n, MaxRationaleRunes)
	}
	if lines > MaxRationaleLines {
		return "", i18n.Errorf(tRationaleLines, lines, MaxRationaleLines)
	}
	return s, nil
}

// RationaleLines are the lines of reason s as it is shown (design-batch.md 6 章): \n,
// U+2028 and U+2029 each start a line (none for "").
func RationaleLines(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i, r := range s {
		if r == '\n' || r == 0x2028 || r == 0x2029 {
			out = append(out, s[start:i])
			start = i + utf8.RuneLen(r)
		}
	}
	return append(out, s[start:])
}

var tSummaryOthers = i18n.New("%s ほか %d 件", "%s and %d more")

// SummaryOf is Summary of an approval whose entries change others more targets than the
// first (named name): "<name> ほか N 件: <changes>".
func SummaryOf(name string, others int, changes []string) string {
	if others > 0 {
		name = tSummaryOthers.F(i18n.Default(), oneline.String(name), others)
	}
	return Summary(name, changes)
}
