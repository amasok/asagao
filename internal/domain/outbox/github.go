package outbox

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
)

// GitHub's entries (Issue #106, design 4 章): kept in the same outbox as Asana's, told apart
// by the place column (Op.Place "github"), sent by GitHub's provider only.

// KindGitHubSetField sets (or clears) one field of an item of a GitHub project. task_gid
// holds the item ("gh:PVTI_…"); payload: GitHubSetField; base: value, display (the cached
// value when it was queued: what GitHub must still hold for it to be sent).
const KindGitHubSetField Kind = "github.set_field"

// PlaceGitHub is the place column's value of GitHub's entries (Op.Place).
const PlaceGitHub = "github"

// The types of a project's fields that can be set (Projects 設計 2 章's names).
const (
	FieldSingleSelect = "single_select"
	FieldIteration    = "iteration"
	FieldDate         = "date"
	FieldNumber       = "number"
	FieldText         = "text"
)

// MaxGitHubText is the most bytes of a text field's value asagao sends.
const MaxGitHubText = 1024

// GitHubSetField is the payload of github.set_field. Value is nil (clear the field), the
// option's or the iteration's node id, a date ("YYYY-MM-DD"), a number (float64) or a text.
type GitHubSetField struct {
	Project   string `json:"project"` // "gh:PVT_…"
	Field     string `json:"field"`   // the field's node id
	FieldName string `json:"field_name"`
	Type      string `json:"type"`
	Value     any    `json:"value"`
	Display   string `json:"display"`
	// ItemName is what the item is called ("asagao#142 タイトル"), for the outbox list.
	ItemName string `json:"item_name"`
	// By is who queued it (tui, cli, cli:agent, mcp:<name>), set by the entry point.
	By string `json:"by"`
	// Viewer is GitHub's account (its node id) when it was queued: another account's
	// change is not sent ("" when none was known: taken for the current one).
	Viewer string `json:"viewer"`
}

func init() {
	payloadType[GitHubSetField](KindGitHubSetField)
}

// SentTo returns the place op is sent to (its place column).
func (op Op) SentTo() gid.Place {
	if op.Place == "" {
		return gid.PlaceAsana
	}
	p, ok := gid.ParsePlace(op.Place)
	if !ok {
		return gid.PlaceUnknown
	}
	return p
}

// ErrNotGitHubInOutbox reports a GitHub entry that names something not of GitHub's form,
// or an entry whose place is not its kind's: it is never queued.
var ErrNotGitHubInOutbox = errors.New("only GitHub's ids and values are sent to GitHub")

// ValidNodeID reports whether s is a GitHub node id asagao sends (without "gh:"): 1-100
// ASCII letters, digits, '_', '=' and '-'.
func ValidNodeID(s string) bool { return gid.IsGitHub(gid.GitHubPrefix + s) }

// CheckPlace returns an error when op's place column is not its kind's (an Asana kind in
// GitHub's queue, or the other way): every entry is checked so when it is queued.
func CheckPlace(op Op) error {
	if !op.Kind.Known() {
		return nil // a newer version's entry: its place column is taken as it is
	}
	if want := PlaceOfKind(op.Kind); want != op.SentTo() {
		return fmt.Errorf("%w: %s is sent to %s, not %s", ErrNotGitHubInOutbox, op.Kind, want, op.SentTo())
	}
	return nil
}

// CheckGitHubOnly returns ErrNotGitHubInOutbox when the GitHub entry op names an id that is
// not GitHub's, or holds a value not of its field's type (design 4 章「積む前の確かめ」).
func CheckGitHubOnly(op Op) error {
	bad := func(what string) error {
		return fmt.Errorf("%w: %s %s", ErrNotGitHubInOutbox, op.Kind, what)
	}
	if op.SentTo() != gid.PlaceGitHub || PlaceOfKind(op.Kind) != gid.PlaceGitHub {
		return bad("is not a GitHub entry")
	}
	// An item's id, or (an entry on an item, SubjectGitHubItem) the placeholder of one being
	// made: a field set on it waits for it.
	if !gid.IsGitHub(op.TaskGID) && !(SubjectOf(op.Kind) == SubjectGitHubItem && gid.IsGitHubNew(op.TaskGID)) {
		return bad("task_gid " + strconv.Quote(op.TaskGID))
	}
	switch op.Kind {
	case KindGitHubCreateDraft, KindGitHubCreateIssue, KindGitHubAddToProject:
		return checkGitHubSend(op, bad)
	case KindGitHubAddComment:
		return checkGitHubComment(op, bad)
	case KindGitHubSetField:
		p, err := PayloadOf[GitHubSetField](op)
		if err != nil {
			return bad(err.Error())
		}
		if !gid.IsGitHub(p.Project) {
			return bad("project " + strconv.Quote(p.Project))
		}
		if !ValidNodeID(p.Field) {
			return bad("field " + strconv.Quote(p.Field))
		}
		if err := CheckGitHubValue(p.Type, p.Value); err != nil {
			return bad(err.Error())
		}
		if v, ok := op.Base["value"]; ok {
			if err := CheckGitHubValue(p.Type, v); err != nil {
				return bad("base: " + err.Error())
			}
		}
	}
	return nil
}

// CheckGitHubValue checks a value of a field of type typ (nil clears the field).
func CheckGitHubValue(typ string, v any) error {
	if v == nil {
		switch typ {
		case FieldSingleSelect, FieldIteration, FieldDate, FieldNumber, FieldText:
			return nil
		}
		return fmt.Errorf("type %q", typ)
	}
	switch typ {
	case FieldSingleSelect, FieldIteration:
		if s, ok := v.(string); ok && ValidNodeID(s) {
			return nil
		}
	case FieldDate:
		if s, ok := v.(string); ok && validDate(s) {
			return nil
		}
	case FieldNumber:
		if f, ok := v.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return nil
		}
	case FieldText:
		if s, ok := v.(string); ok {
			return CheckGitHubText(s)
		}
	default:
		return fmt.Errorf("type %q", typ)
	}
	return fmt.Errorf("a %s value %v", typ, v)
}

func validDate(s string) bool {
	if len(s) != len("2006-01-02") {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// ErrGitHubText is a text field's value that cannot be sent: a line of at most 1 KiB of
// valid UTF-8, without control characters.
var ErrGitHubText = errors.New("a text field's value is one line of at most 1 KiB, without control characters")

// CheckGitHubText checks the value of a text field (ErrGitHubText).
func CheckGitHubText(s string) error {
	if len(s) > MaxGitHubText || !utf8.ValidString(s) {
		return ErrGitHubText
	}
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }) {
		return ErrGitHubText
	}
	// What GitHub's values are read back as drops these (oneline.Fold, Issue #209): a value
	// holding one would never read back the same, and look like a conflict.
	if strings.ContainsFunc(s, oneline.Dropped) {
		return ErrGitHubText
	}
	return nil
}

// GitHubBaseMaybe is the key of a github.set_field's base listing the values it asked
// before, that may have reached GitHub (it was sent without an answer, then changed).
const GitHubBaseMaybe = "maybe"

// GitHubBaseAny is the key of a github.set_field's base (true) set on an item asagao makes
// (a desk task sent): whatever GitHub's value is (a project's workflow may set one when the
// item is added), the change is sent, not taken as GitHub's own change.
const GitHubBaseAny = "any"

// GitHubBaseHas reports whether cur, GitHub's value of the field, is one the change was
// made over: its base, or a value it asked before that may have reached GitHub. Then the
// change is sent; another value is GitHub's own change (a conflict).
func GitHubBaseHas(base map[string]any, cur any) bool {
	if whatever, _ := base[GitHubBaseAny].(bool); whatever {
		return true
	}
	if SameGitHubValue(cur, base["value"]) {
		return true
	}
	maybe, _ := base[GitHubBaseMaybe].([]any)
	for _, v := range maybe {
		if SameGitHubValue(cur, v) {
			return true
		}
	}
	return false
}

// SameGitHubValue reports whether two values of a field are the same (nil is no value;
// numbers compare as numbers).
func SameGitHubValue(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	}
	return false
}
