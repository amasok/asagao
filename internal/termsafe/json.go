package termsafe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
)

// JSON returns the JSON document b indented with indent, made safe for a terminal without
// changing its values: the characters String would drop, of a value or of the document, are
// written as \uXXXX escapes (JSON allows DEL and the C1 controls raw inside strings), and
// invalid UTF-8 as the escape of U+FFFD. The result is still valid JSON, for a pipe to jq as
// well. ok is false when b is not valid JSON (the caller then shows it through String).
func JSON(b []byte, indent string) (out []byte, ok bool) {
	b = bytes.TrimSpace(b)
	if !json.Valid(b) {
		return nil, false
	}
	var ind bytes.Buffer
	if err := json.Indent(&ind, b, "", indent); err != nil {
		return nil, false
	}
	src := ind.String()
	if strings.ContainsFunc(src, oneline.Placed) {
		src = escapePlaced(src)
	}
	// Outside strings a valid, indented document has only ASCII tokens, spaces and \n:
	// whatever needs escaping is inside a string, where an escape keeps it valid.
	var buf bytes.Buffer
	buf.Grow(len(src))
	oneline.Walk(src, unsafeRune, true, func(i, size int, r rune, keep bool) bool {
		if !keep || r == utf8.RuneError && size == 1 {
			escape(&buf, r)
		} else {
			buf.WriteString(src[i : i+size])
		}
		return true
	})
	return buf.Bytes(), true
}

// escape writes r as JSON's escape (two of them above U+FFFF).
func escape(buf *bytes.Buffer, r rune) {
	if r1, r2 := utf16.EncodeRune(r); r1 != utf8.RuneError {
		fmt.Fprintf(buf, `\u%04x\u%04x`, r1, r2)
		return
	}
	fmt.Fprintf(buf, `\u%04x`, r)
}

// escapePlaced is the valid JSON document src with the joiners and variation selectors that
// String drops of its strings, once decoded, written as escapes.
func escapePlaced(src string) string {
	var buf bytes.Buffer
	buf.Grow(len(src))
	in := false // in a string
	var around oneline.Invisible
	for i := 0; i < len(src); {
		if !in || src[i] == '"' {
			if src[i] == '"' {
				in, around = !in, oneline.Invisible{}
			}
			buf.WriteByte(src[i])
			i++
			continue
		}
		r, size := jsonChar(src[i:])
		keep := unsafeRune(r) || around.Keep(r, func() rune { return nextInJSON(src[i+size:]) })
		if !keep && src[i] != '\\' {
			escape(&buf, r)
		} else {
			buf.WriteString(src[i : i+size])
		}
		i += size
	}
	return buf.String()
}

// nextInJSON is oneline.After for s, the rest of a string of a JSON document.
func nextInJSON(s string) rune {
	for s != "" && s[0] != '"' {
		r, size := jsonChar(s)
		if !unsafeRune(r) && !oneline.Placed(r) {
			return r
		}
		s = s[size:]
	}
	return 0
}

// jsonChar is the character that s, in a string of a valid JSON document, starts with, and
// how long it is written.
func jsonChar(s string) (rune, int) {
	if s[0] != '\\' {
		return utf8.DecodeRuneInString(s)
	}
	switch s[1] {
	case 'u':
		r := hex4(s[2:])
		if utf16.IsSurrogate(r) {
			if len(s) >= 12 && s[6] == '\\' && s[7] == 'u' {
				if both := utf16.DecodeRune(r, hex4(s[8:])); both != utf8.RuneError {
					return both, 12
				}
			}
			return utf8.RuneError, 6
		}
		return r, 6
	case 'n':
		return '\n', 2
	case 't':
		return '\t', 2
	case 'r', 'b', 'f':
		return '\r', 2 // (all dropped)
	}
	return rune(s[1]), 2
}

// hex4 is the number the four hex digits s starts with write.
func hex4(s string) rune {
	n, _ := strconv.ParseUint(s[:4], 16, 32)
	return rune(n)
}
