package termsafe

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

// refRe matches a character reference as HTML reads one in text: the ; may be missing.
var refRe = regexp.MustCompile(`&(?:#[xX][0-9a-fA-F]+|#[0-9]+|[A-Za-z][A-Za-z0-9]*);?`)

// Refs returns s, HTML or Markdown that will be decoded after termsafe has seen it, with
// each character reference (&#27;, &#x202e;) to what String would drop replaced by U+FFFD.
// It is replaced, not dropped: what is around a dropped one could make another.
//
// It looks at s as it is decoded once. &amp;#27; is the text "&#27;" and stays.
func Refs(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return refRe.ReplaceAllStringFunc(s, func(ref string) string {
		if Safe(html.UnescapeString(ref)) {
			return ref
		}
		return string(utf8.RuneError)
	})
}

// Replace returns s with each character String would drop replaced by U+FFFD.
func Replace(s string) string {
	if Safe(s) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return utf8.RuneError
		}
		return r
	}, s)
}
