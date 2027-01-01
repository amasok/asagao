package format

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/termsafe"
)

// Visible is text that came from an agent or Asana as it can be shown and judged on an
// approval's screen (the TUI's and asagao web's, Issue #246・#247): the characters that
// change the direction of text, the invisible ones and the controls are shown as
// ⟨U+202E⟩ (not dropped, not obeyed), a tab as spaces, invalid UTF-8 as U+FFFD. What is
// left goes through termsafe all the same. A text it leaves as it is can be changed in an
// input.
func Visible(s string) string { return visible(s, false) }

// VisibleEnds is Visible for a text that is only read: the wide and the no-break space
// (U+3000, U+00A0) at the ends of a line, where nobody sees them, are shown as their code
// too. (Between words, and as the indent of a paragraph in an input, they are ordinary.)
func VisibleEnds(s string) string { return visible(s, true) }

func visible(s string, ends bool) string {
	var b strings.Builder
	prev := rune(-1)
	base := rune(-1)          // the last character that is not a variation selector shown as itself
	from, to := shownOf(s, 0) // the text of the line, without the spaces at its ends
	// what of s is kept, or its code is put in its place (a tab is spaces, a joiner and a
	// variation selector are Walk's to say)
	coded := func(r rune) bool { return r != '\n' && r != '\t' && hiddenRune(r) && !oneline.Placed(r) }
	oneline.Walk(s, coded, true, func(i, size int, r rune, keep bool) bool {
		styled := keep && emojiStyle(prev, r)
		switch {
		case r == '\n':
			b.WriteRune(r)
			from, to = shownOf(s, i+1)
		case r == '\t':
			b.WriteString("    ")
		case styled, // ❤️: the one selector right after a symbol
			keep && r == 0x200d && isEmoji(base) && isEmoji(firstRune(s[i+size:])): // 👨‍👩‍👧: joined emoji
			b.WriteRune(r)
		case hiddenRune(r),
			ends && (r == 0x3000 || r == 0xa0) && (i < from || i >= to):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		default:
			b.WriteRune(r)
		}
		prev = r
		if !styled {
			base = r
		}
		return true
	})
	return termsafe.String(b.String())
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// isEmoji reports whether r is in the blocks of the characters that emoji are joined of
// (people, skin tones, ❤, ⚕, ⬛, ↔): never one that words and addresses are written in.
func isEmoji(r rune) bool {
	return r >= 0x2190 && r <= 0x21ff || r >= 0x2600 && r <= 0x27bf || r >= 0x2b00 && r <= 0x2bff || r >= 0x1f300 && r <= 0x1faff
}

// shownOf is where the line of s at start begins and ends without the spaces at its ends
// (one of spaces only: nowhere).
func shownOf(s string, start int) (from, to int) {
	line, _, _ := strings.Cut(s[start:], "\n")
	left := strings.TrimLeftFunc(line, unicode.IsSpace)
	from = start + len(line) - len(left)
	return from, from + len(strings.TrimRightFunc(left, unicode.IsSpace))
}

// emojiStyle reports whether r is the text or emoji presentation selector (U+FE0E, U+FE0F)
// right after a symbol (not after another selector, nor after plain ASCII): the one
// variation selector shown as itself.
func emojiStyle(prev, r rune) bool {
	return (r == 0xfe0e || r == 0xfe0f) && prev >= 0x2000 && !unicode.Is(unicode.Variation_Selector, prev) && !hiddenRune(prev)
}

// hiddenRune reports whether r is shown as its code: a control, a format character (those
// that change the direction of text, the invisible ones, the tags), a variation selector
// (a run of them can hide bytes), a joiner (in a word it is not seen) or a filler that is
// drawn as nothing. Visible leaves the joiner of emoji.
func hiddenRune(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		return true
	case r == 0x2028 || r == 0x2029: // the line and paragraph separators
		return true
	case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Variation_Selector, r):
		return true
	case r == 0x034f, r == 0x115f, r == 0x1160, r == 0x2800, r == 0x3164, r == 0xffa0, r >= 0x180b && r <= 0x180f:
		return true
	case r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return false
}
