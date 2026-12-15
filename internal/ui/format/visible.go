package format

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/termsafe"
)

// Visible is text that came from an agent or Asana as it can be shown and judged on an
// approval's screen (the TUI's and asagao web's, Issue #246・#247): the characters that
// change the direction of text, the invisible ones and the controls are shown as
// ⟨U+202E⟩ (not dropped, not obeyed), a tab as spaces, invalid UTF-8 as U+FFFD. What is
// left goes through termsafe all the same.
func Visible(s string) string {
	var b strings.Builder
	prev := rune(-1)
	for i, r := range s {
		switch {
		case r == utf8.RuneError:
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteString("�")
				break
			}
			b.WriteRune(r)
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case emojiStyle(prev, r): // ❤️: the one selector right after a symbol
			b.WriteRune(r)
		case hiddenRune(r):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		default:
			b.WriteRune(r)
		}
		prev = r
	}
	return termsafe.String(b.String())
}

// emojiStyle reports whether r is the text or emoji presentation selector (U+FE0E, U+FE0F)
// right after a symbol (not after another selector, nor after plain ASCII): the one
// variation selector shown as itself.
func emojiStyle(prev, r rune) bool {
	return (r == 0xfe0e || r == 0xfe0f) && prev >= 0x2000 && !unicode.Is(unicode.Variation_Selector, prev) && !hiddenRune(prev)
}

// hiddenRune reports whether r is shown as its code: a control, a format character (those
// that change the direction of text, the invisible ones, the tags), a variation selector
// (a run of them can hide bytes) or a filler that is drawn as nothing. The zero width
// joiner stays: emoji need it.
func hiddenRune(r rune) bool {
	switch {
	case r == 0x200d:
		return false
	case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		return true
	case r == 0x2028 || r == 0x2029: // the line and paragraph separators
		return true
	case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Variation_Selector, r):
		return true
	case r == 0x034f, r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0, r >= 0x180b && r <= 0x180f:
		return true
	case r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return false
}
