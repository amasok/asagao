// Package oneline puts a text that did not come from the app itself (a task's name, a
// GitHub title, a link's text) on one line, without the characters that could drive the
// terminal or change how the text around it looks (Issue #209). It is the one place for
// it: domain code cannot import internal/termsafe, so the characters it drops are a
// superset of termsafe's: C0 controls, DEL, C1 controls (U+0080–U+009F), the bidi marks,
// embeddings, overrides and isolates (U+200E, U+200F, U+061C, U+202A–U+202E,
// U+2066–U+2069) and the tag characters (U+E0000–U+E007F). Invalid UTF-8 becomes U+FFFD.
// Line breaks and tabs (breaks) become spaces, never dropped; the other spaces (U+3000,
// U+00A0…) are kept by Fold and made ASCII spaces only by String.
package oneline

import (
	"strings"
	"unicode/utf8"
)

// String is s on one line for a screen or a heading: the characters of the package doc
// dropped, each run of spaces (line breaks and tabs among them) made one space, and the
// ends trimmed.
func String(s string) string {
	return strings.Join(strings.Fields(Fold(s)), " ")
}

// Fold is s on one line keeping its spacing: each break (isBreak: a line break, a tab)
// becomes one space, the other spaces (U+3000, U+00A0…) stay as they are, the characters
// of the package doc are dropped, and nothing is trimmed. It is for a text whose spaces
// matter: a value put back in an input, a title sent to GitHub and read back, a line of a
// review whose indent is a code block's.
func Fold(s string) string {
	if isPlain(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		switch {
		case r == utf8.RuneError && invalidAt(s, i):
			b.WriteRune(utf8.RuneError)
		case isBreak(r):
			b.WriteByte(' ')
		case Dropped(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Dropped reports whether r is one of the characters of the package doc, that no text
// shown or sent keeps (spaces are not: they are folded, see Fold).
func Dropped(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	case r == 0x200e || r == 0x200f || r == 0x061c: // bidi marks
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // bidi embeddings, overrides, isolates
		return true
	case r >= 0xe0000 && r <= 0xe007f: // tag characters
		return true
	}
	return false
}

// isPlain reports whether Fold would leave s as it is: only printable ASCII, or valid
// UTF-8 with nothing to fold or drop.
func isPlain(s string) bool {
	for i, r := range s {
		if r == ' ' {
			continue
		}
		if isBreak(r) || Dropped(r) || r == utf8.RuneError && invalidAt(s, i) {
			return false
		}
	}
	return true
}

// isBreak reports whether r breaks a line or moves to a tab stop: \t \n \v \f \r, U+0085,
// U+2028 and U+2029.
func isBreak(r rune) bool {
	return r >= '\t' && r <= '\r' || r == 0x85 || r == 0x2028 || r == 0x2029
}

func invalidAt(s string, i int) bool {
	_, w := utf8.DecodeRuneInString(s[i:])
	return w == 1
}
