package outbox

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// Appending to a text custom field (Issue #165, design 4 章): the text is added after the
// value, separated by AppendSeparator, unless the value already has it.

const (
	// AppendSeparator separates the value and the text appended to it.
	AppendSeparator = " "
	// MaxAppendBytes bounds one text to append (it comes from agents).
	MaxAppendBytes = 1024
	// MaxTextFieldRunes is the most characters of a text custom field Asana takes (the
	// same as desk.MaxFieldText, the limit of a local value).
	MaxTextFieldRunes = 1024
)

// ErrAppendNotText refuses appending to a custom field that is not a text one.
var ErrAppendNotText = i18n.Errorf(tAppendNotText)

// CleanAppend returns the text to append s without its surrounding spaces, or an error
// when it is empty, longer than MaxAppendBytes, not valid UTF-8, or has a control character
// (C0 with newlines and tabs, DEL, C1), a bidirectional formatting character or another
// invisible one (badAppendRune).
func CleanAppend(s string) (string, error) {
	if len(s) > maxAppendInput { // bounded before anything reads it all
		return "", i18n.Errorf(tAppendTooLong, MaxAppendBytes)
	}
	if !utf8.ValidString(s) {
		return "", i18n.Errorf(tAppendNotUTF8)
	}
	var bad error
	// before trimming: a trailing newline is refused too (and a variation selector that the
	// store's reads would drop)
	oneline.Walk(s, badAppendRune, false, func(_, _ int, r rune, keep bool) bool {
		if !keep {
			bad = i18n.Errorf(tAppendBadRune, r)
		}
		return keep
	})
	if bad != nil {
		return "", bad
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", i18n.Errorf(tAppendEmpty)
	}
	if len(s) > MaxAppendBytes {
		return "", i18n.Errorf(tAppendTooLong, MaxAppendBytes)
	}
	return s, nil
}

// maxAppendInput bounds a text to append with its surrounding spaces, which are trimmed.
const maxAppendInput = 4 * MaxAppendBytes

// badAppendRune reports a control character (C0, DEL, C1), a bidirectional formatting
// character (U+202A–U+202E, U+2066–U+2069), or another character that is not seen: a
// format one (Cf: zero-width spaces and joiners, marks, U+FEFF, tags…) or a line or
// paragraph separator (U+2028, U+2029).
func badAppendRune(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
		r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Cf, r)
}

// The separators an append can put between the value and the text (Issue #187): a
// space (AppendSeparator, the default) or a newline.
const (
	AppendSepSpace   = AppendSeparator
	AppendSepNewline = "\n"
)

// AppendSepOf is sep as an append takes it: a newline stays one, anything else ("", a
// separator a payload does not name) is a space.
func AppendSepOf(sep string) string {
	if sep == AppendSepNewline {
		return AppendSepNewline
	}
	return AppendSepSpace
}

// isAppendSep reports whether b is a separator HasAppended takes as a word boundary: a
// space or a line break (a CR too: a value from Asana may break its lines with CRLF).
func isAppendSep(b byte) bool { return b == ' ' || b == '\n' || b == '\r' }

// HasAppended reports whether value already has add as a word: add where it starts the
// value or follows a space or a newline, and ends the value or is followed by one (Issue
// #187: both separators, whichever one an append uses).
func HasAppended(value, add string) bool {
	if add == "" {
		return false
	}
	for i := 0; i+len(add) <= len(value); {
		j := strings.Index(value[i:], add)
		if j < 0 {
			return false
		}
		at, end := i+j, i+j+len(add)
		if (at == 0 || isAppendSep(value[at-1])) && (end == len(value) || isAppendSep(value[end])) {
			return true
		}
		i = at + 1
	}
	return false
}

// AppendText returns value with add appended after a space (AppendTextSep).
func AppendText(value, add string) (string, bool) { return AppendTextSep(value, add, AppendSepSpace) }

// AppendTextSep returns value with add appended after sep (AppendSepOf; add alone when
// value is empty), and whether that changed it: a value that already has add
// (HasAppended) is returned as it is.
func AppendTextSep(value, add, sep string) (string, bool) {
	if HasAppended(value, add) {
		return value, false
	}
	if value == "" {
		return add, true
	}
	return value + AppendSepOf(sep) + add, true
}

// AppendAllSeps appends adds to value one after another (AppendTextSep), each after its
// separator in seps (a space where seps has none: a payload queued before Issue #187), and
// reports whether any of them changed it.
func AppendAllSeps(value string, adds, seps []string) (string, bool) {
	changed := false
	for i, a := range adds {
		sep := AppendSepSpace
		if i < len(seps) {
			sep = seps[i]
		}
		var did bool
		value, did = AppendTextSep(value, a, sep)
		changed = changed || did
	}
	return value, changed
}

// FoldAppendSeps are the separators of a payload's texts prev (with their separators
// prevSeps, which may be fewer: a payload queued before Issue #187 has none) followed by
// one more text appended after sep. They are nil when every one is a space, so that a
// payload of spaces only stays as it was before.
func FoldAppendSeps(prev, prevSeps []string, sep string) []string {
	out := make([]string, 0, len(prev)+1)
	newline := false
	for i := range prev {
		s := AppendSepSpace
		if i < len(prevSeps) {
			s = AppendSepOf(prevSeps[i])
		}
		out = append(out, s)
		newline = newline || s == AppendSepNewline
	}
	sep = AppendSepOf(sep)
	out = append(out, sep)
	if !newline && sep != AppendSepNewline {
		return nil
	}
	return out
}

// CheckTextFieldSize refuses a text value longer than Asana takes (MaxTextFieldRunes).
func CheckTextFieldSize(name, value string) error {
	if utf8.RuneCountInString(value) > MaxTextFieldRunes {
		return i18n.Errorf(tAppendFieldLong, name, MaxTextFieldRunes)
	}
	return nil
}
