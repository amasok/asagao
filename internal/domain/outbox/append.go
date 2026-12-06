package outbox

import (
	"strings"
	"unicode"
	"unicode/utf8"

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
	for _, r := range s { // before trimming: a trailing newline is refused too
		if badAppendRune(r) {
			return "", i18n.Errorf(tAppendBadRune, r)
		}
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

// HasAppended reports whether value already has add, separated: it is add, starts with add
// and the separator, ends with the separator and add, or has add between separators.
func HasAppended(value, add string) bool {
	sep := AppendSeparator
	return value == add || strings.HasPrefix(value, add+sep) || strings.HasSuffix(value, sep+add) ||
		strings.Contains(value, sep+add+sep)
}

// AppendText returns value with add appended (add alone when value is empty), and whether
// that changed it: a value that already has add (HasAppended) is returned as it is.
func AppendText(value, add string) (string, bool) {
	if HasAppended(value, add) {
		return value, false
	}
	if value == "" {
		return add, true
	}
	return value + AppendSeparator + add, true
}

// AppendAll appends adds to value one after another (AppendText), and reports whether any
// of them changed it.
func AppendAll(value string, adds []string) (string, bool) {
	changed := false
	for _, a := range adds {
		var did bool
		value, did = AppendText(value, a)
		changed = changed || did
	}
	return value, changed
}

// CheckTextFieldSize refuses a text value longer than Asana takes (MaxTextFieldRunes).
func CheckTextFieldSize(name, value string) error {
	if utf8.RuneCountInString(value) > MaxTextFieldRunes {
		return i18n.Errorf(tAppendFieldLong, name, MaxTextFieldRunes)
	}
	return nil
}
