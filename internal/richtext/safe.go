package richtext

import (
	"regexp"

	"github.com/amasok/asagao/internal/termsafe"
)

// crRef matches the reference to a carriage return, as XML writes one of a line break.
var crRef = regexp.MustCompile(`&#(?:0*13|[xX]0*[dD]);\n?`)

// SafeHTML is rich text s, which went through termsafe as it is written, with nothing in it
// that the conversions below would decode to a control character: each reference to one is
// U+FFFD, and one to a carriage return a line break. Whatever shows, copies or hands on the
// Markdown of a rich text converts SafeHTML of it, but for the screens of an approval, which
// show such characters as their code (format.Visible).
func SafeHTML(s string) string {
	return termsafe.Refs(crRef.ReplaceAllString(termsafe.String(s), "\n"))
}
