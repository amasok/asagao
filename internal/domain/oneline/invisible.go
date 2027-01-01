package oneline

import (
	"unicode"
	"unicode/utf8"
)

// The characters without a width of their own. Text can be hidden in them: nobody sees it
// on a screen, and an agent reads it. Some always go (Hidden). The others are part of how
// a text is written, each in one place only, and go anywhere else (Invisible):
//
//   - a variation selector chooses the form of the character before it: U+FE00–U+FE0F of
//     any that is seen (❤️), U+E0100–U+E01EF of a kanji (葛󠄀). Only one, right after it;
//   - a joiner (U+200C, U+200D) stands between two that are seen (a family emoji, a word
//     in Persian). Only one, and not beside a space or the end of a line.
//
// What is left is the same when it is looked at again, and when spaces at its ends go.

// Hidden reports whether r has no width and no use in the texts here: the zero width space
// (U+200B), the word joiner and the invisible operators (U+2060–U+2064) and U+FEFF.
func Hidden(r rune) bool {
	return r == 0x200b || r >= 0x2060 && r <= 0x2064 || r == 0xfeff
}

func isJoiner(r rune) bool { return r == 0x200c || r == 0x200d }

func isSelector(r rune) bool {
	return r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef
}

// Placed reports whether r is a joiner or a variation selector: whether it stays depends
// on what is around it (Invisible).
func Placed(r rune) bool { return r >= 0x200c && (isJoiner(r) || isSelector(r)) }

// Invisible looks at the characters of a text in their order, and says which joiners and
// variation selectors stay. The zero value is at the start of a text.
type Invisible struct {
	prev rune // the last character that stayed (0: none that one may follow)
}

// Keep reports whether r stays. It is given every character that stays for another reason
// too (and returns true), none that is dropped, and U+FFFD for one replaced. next gives the
// character after r that will be there, leaving out those dropped whatever is around them
// and the joiners and selectors; 0 when there is none. It is called for a joiner only.
func (v *Invisible) Keep(r rune, next func() rune) bool {
	switch {
	case !Placed(r):
		v.prev = r
		return true
	case isSelector(r):
		if isSelector(v.prev) || !seen(v.prev) || r >= 0xe0100 && !unicode.Is(unicode.Han, v.prev) {
			return false
		}
	case !isSelector(v.prev) && !seen(v.prev):
		return false
	case !seen(next()):
		v.prev = 0 // (nor does one after it: next is not asked again)
		return false
	}
	v.prev = r
	return true
}

// Break is a place nothing joins over, such as a tag of HTML.
func (v *Invisible) Break() { v.prev = 0 }

// seen reports whether r is drawn as something: not a space, a control, a format character
// or one drawn as nothing.
func seen(r rune) bool {
	switch {
	case r <= ' ':
		return false
	case r < 0x7f:
		return true
	case Placed(r), r == 0x034f, r == 0x115f, r == 0x1160, r == 0x2800, r == 0x3164, r == 0xffa0,
		r >= 0x180b && r <= 0x180f, r >= 0xe0000 && r <= 0xe0fff:
		return false
	}
	return !unicode.In(r, unicode.Cc, unicode.Cf, unicode.Z)
}

// Walk calls f for each character of s in their order (r is U+FFFD and size 1 for an
// invalid byte), with whether it stays: not when dropped says so, nor when it is a joiner
// or a variation selector out of its place. With replaced, something that is seen is put in
// the place of each that goes. It stops when f returns false.
func Walk(s string, dropped func(rune) bool, replaced bool, f func(i, size int, r rune, keep bool) bool) {
	var v Invisible
	for i, r := range s {
		size := utf8.RuneLen(r)
		if r == utf8.RuneError {
			_, size = utf8.DecodeRuneInString(s[i:])
		}
		keep := !dropped(r) && v.Keep(r, func() rune { return After(s[i+size:], dropped, replaced) })
		if !keep && replaced {
			v.Keep(utf8.RuneError, nil)
		}
		if !f(i, size, r, keep) {
			return
		}
	}
}

// After is the first character of s as Keep's next gives it (see Walk).
func After(s string, dropped func(rune) bool, replaced bool) rune {
	for _, r := range s {
		switch {
		case !dropped(r) && !Placed(r):
			return r
		case replaced:
			return utf8.RuneError
		}
	}
	return 0
}
