package task

import (
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

// The longest name (of a task, project, section or tag, the title of a status update or a
// brief) and text (a description, a comment, the body of a status update or a brief) that
// can be written, in characters (#115, #383, #393). A text is counted as the Markdown it is
// written in. An agent steered by what it read could otherwise fill the store and the
// backup files without end. The limits are about Asana's, so that what is written can be
// sent there. They are the same for what stays on this computer (domain/desk), one write,
// write_batch and the change of an approval: all of them check with the functions here.
const (
	MaxNameLen = 1024
	MaxTextLen = 65000
)

// ErrTooLong is wrapped by the errors for a name or text over its limit: nothing was
// saved, and an entry point that removed what was typed (the editor's file) keeps it.
var ErrTooLong = i18n.Errorf(tTooLong)

// CheckNameLen reports a name that is too long, and nothing else.
func CheckNameLen(name string) error { return checkLen(tNameLong, name, MaxNameLen) }

// CheckTitleLen reports the title of a status update or a brief that is too long.
func CheckTitleLen(title string) error { return checkLen(tTitleLong, title, MaxNameLen) }

// CheckNotesLen reports a description (Markdown) that is too long.
func CheckNotesLen(md string) error { return checkLen(tNotesLong, md, MaxTextLen) }

// CheckCommentLen reports a comment (Markdown) that is too long.
func CheckCommentLen(md string) error { return checkLen(tCommentLong, md, MaxTextLen) }

// CheckBodyLen reports the body (Markdown) of a status update or a brief that is too long.
func CheckBodyLen(md string) error { return checkLen(tBodyLong, md, MaxTextLen) }

// checkLen: s is at most limit characters. t says what s is, with %w for ErrTooLong.
func checkLen(t i18n.Text, s string, limit int) error {
	if len(s) > limit && utf8.RuneCountInString(s) > limit { // len counts bytes, never fewer
		return i18n.Errorf(t, ErrTooLong, limit, utf8.RuneCountInString(s))
	}
	return nil
}

// CopyName is the name, in l, that a copy of what is named name is given when none is
// chosen ("… のコピー"). A name that would make it too long is cut, with "…" where it is.
func CopyName(l i18n.Lang, name string) string {
	if s := tCopyName.F(l, name); CheckNameLen(s) == nil {
		return s
	}
	return tCopyName.F(l, CutText(name, MaxNameLen-utf8.RuneCountInString(tCopyName.F(l, "…")))+"…")
}

// maxCutBack is how many characters CutText goes back at most for a place to cut at: more
// than any real sequence has (a family of emoji, a letter with its marks).
const maxCutBack = 64

// CutText is the start of s, of at most limit characters (as the limits count them). It is
// not cut inside what is read as one character: an emoji of several, a letter and its
// marks, a flag, a Hangul syllable. The domain has no table of those (uax29 is
// internal/textdiff's, whose test compares the two), so where it is not sure it goes back a
// little further.
func CutText(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	end, n := len(s), 0
	for i := range s {
		if n == limit {
			end = i
			break
		}
		n++
	}
	if end == len(s) {
		return s
	}
	for at, back := end, 0; back <= maxCutBack; back++ {
		if at == 0 || canCut(s, at) {
			return s[:at]
		}
		_, w := utf8.DecodeLastRuneInString(s[:at])
		at -= w
	}
	return s[:end]
}

// canCut reports whether the characters before and after byte at of s are surely not read
// as one.
func canCut(s string, at int) bool {
	a, _ := utf8.DecodeLastRuneInString(s[:at])
	b, _ := utf8.DecodeRuneInString(s[at:])
	switch {
	case a == '\r' && b == '\n':
		return false
	case extends(b), a == zwj, prepends(a), afterLinker(s[:at]):
		return false
	case isFlagLetter(a) && isFlagLetter(b): // flags are pairs
		n := 0
		for i := at; i > 0; n++ {
			r, w := utf8.DecodeLastRuneInString(s[:i])
			if !isFlagLetter(r) {
				break
			}
			i -= w
		}
		return n%2 == 0
	case isJamo(b), isLeadingJamo(a) && b >= 0xac00 && b <= 0xd7a3:
		return false
	}
	return true
}

const zwj = '\u200d'

// extends reports whether r belongs to the character before it: a mark, a joiner, a skin
// tone, a tag of a flag, a halfwidth voiced sound mark, the Thai and Lao "am".
func extends(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || r == zwj || r == 0x200c || r == 0x0e33 || r == 0x0eb3 ||
		r >= 0x1f3fb && r <= 0x1f3ff || r >= 0xe0020 && r <= 0xe007f || r == 0xff9e || r == 0xff9f
}

// prepends reports whether r belongs to the character after it (the signs before Arabic
// and Syriac numbers, a few letters of Indic scripts).
func prepends(r rune) bool {
	switch r {
	case 0x0d4e, 0x111c2, 0x111c3, 0x1193f, 0x11941, 0x11a3a, 0x11d46, 0x11f02:
		return true
	}
	return unicode.Is(unicode.Prepended_Concatenation_Mark, r) || r >= 0x11a84 && r <= 0x11a89
}

// afterLinker reports whether s ends with an Indic consonant sign that joins the next
// letter (a virama), or with one and other marks.
func afterLinker(s string) bool {
	for range 8 {
		r, w := utf8.DecodeLastRuneInString(s)
		if w == 0 || !extends(r) {
			return false
		}
		switch r {
		case 0x094d, 0x09cd, 0x0acd, 0x0b4d, 0x0c4d, 0x0d4d, 0x1039, 0x17d2, 0x1a60, 0xa9c0:
			return true
		}
		s = s[:len(s)-w]
	}
	return false
}

func isFlagLetter(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

func isLeadingJamo(r rune) bool { return r >= 0x1100 && r <= 0x115f || r >= 0xa960 && r <= 0xa97c }

func isJamo(r rune) bool {
	return r >= 0x1100 && r <= 0x11ff || r >= 0xa960 && r <= 0xa97c || r >= 0xd7b0 && r <= 0xd7fb
}
