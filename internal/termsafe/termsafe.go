// Package termsafe removes terminal control characters from text that did not come from the
// app itself (task names, notes, comments, notifications from Asana or the local store), so
// that such text cannot drive the terminal: no OSC 52 clipboard writes, fake OSC 8 links,
// screen rewrites, or kitty graphics commands (APC).
//
// It drops C0 controls except \n and \t, DEL, and C1 controls (U+0080–U+009F), and replaces
// invalid UTF-8 with U+FFFD. Dropping ESC and the C1 introducers is enough: what is left of an
// escape sequence is plain, visible text.
//
// It also drops the characters that change the direction of text (the bidi embeddings and
// overrides U+202A–U+202E, the isolates U+2066–U+2069), which can show a name or a date
// backwards, and the tag characters (U+E0000–U+E007F), which are invisible: text hidden in
// them would reach an agent through MCP without anyone seeing it on the screen. The line
// and paragraph separators (U+2028, U+2029) go too: a terminal does not break the line at
// them, but other readers (an agent, a JSON viewer) do, so a line could look like two. The
// zero width joiner (U+200D) stays: emoji need it.
package termsafe

import (
	"io"
	"strings"
	"unicode/utf8"
)

func unsafeRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // bidi embeddings, overrides, isolates
		return true
	case r == 0x2028 || r == 0x2029: // the line and paragraph separators: a line break not seen as one
		return true
	case r >= 0xe0000 && r <= 0xe007f: // tag characters
		return true
	}
	return false
}

// Safe reports whether s has nothing String would change.
func Safe(s string) bool {
	for i, r := range s {
		if unsafeRune(r) {
			return false
		}
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				return false
			}
		}
	}
	return true
}

// String returns s without terminal control characters (see the package doc).
func String(s string) string {
	if Safe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
		}
		if !unsafeRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Writer returns a writer that passes everything written to it through String. A multibyte
// character split across two writes is kept whole.
func Writer(w io.Writer) io.Writer { return &writer{w: w} }

type writer struct {
	w       io.Writer
	pending []byte // the start of a multibyte character whose rest has not been written yet
}

func (t *writer) Write(p []byte) (int, error) {
	buf := append(t.pending, p...)
	cut := incompleteTail(buf)
	t.pending = append([]byte(nil), buf[cut:]...)
	if _, err := io.WriteString(t.w, String(string(buf[:cut]))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// incompleteTail is where an unfinished UTF-8 sequence at the end of b starts (len(b) if none).
func incompleteTail(b []byte) int {
	for i := len(b) - 1; i >= 0 && i > len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return i
			}
			break
		}
	}
	return len(b)
}
