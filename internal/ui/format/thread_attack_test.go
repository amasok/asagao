package format

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/i18n"
)

// Issue #151: no text, name or gid can break out of its line in the thread's display.
func TestAttackThreadTextLines(t *testing.T) {
	texts := []string{
		"a\nb", "a\r\nb", "a\rb", "a\x0bb", "a\x0cb", "a\u0085b",
		"a\x1b[2Kb", "a\x1b]0;title\x07b", "a\x9b31mb", "a\x00b", "a\x7fb", "\n\n", "", "a\tb",
		"tui  12/03 15:04  desk:fake\nx",
	}
	for _, md := range texts {
		for _, l := range ThreadText(md) {
			if !strings.HasPrefix(l, "│ ") {
				t.Errorf("%q: line %q does not start with the bar", md, l)
			}
			for _, r := range l {
				// U+2028/2029 are left in the text: no terminal breaks a line at them.
				if r == '\n' || r == '\r' || r == '\u0085' || r == 0x1b || unicode.IsControl(r) {
					t.Errorf("%q: line %q has %U", md, l, r)
				}
			}
		}
	}
}

func TestAttackThreadHeadingOneLine(t *testing.T) {
	loc := time.UTC
	for _, s := range []string{"a\nb", "a\rb", "a b", "a\u0085b", "a\x1b[31mb", "a│b", "a\x00b", "a\x0bb", "a\x0cb"} {
		for _, h := range []string{
			ThreadHeading(i18n.Ja, "mcp:"+s, "2026-12-03T15:04:05Z", "desk:x", loc),
			ThreadHeading(i18n.Ja, "tui", s, "desk:x", loc),
			ThreadHeading(i18n.Ja, "tui", "2026-12-03T15:04:05Z", s, loc),
			ThreadWho(i18n.Ja, "mcp:"+s),
		} {
			for _, r := range h {
				if r == '\n' || r == '\r' || r == ' ' || r == ' ' || r == '\u0085' || r == '│' || unicode.IsControl(r) {
					t.Errorf("%q: heading %q has %U", s, h, r)
				}
			}
		}
	}
}
