package termsafe

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/oneline"
)

// refRe matches a character reference as HTML reads one in text: the ; may be missing.
var refRe = regexp.MustCompile(`&(?:#[xX][0-9a-fA-F]+|#[0-9]+|[A-Za-z][A-Za-z0-9]*);?`)

// Refs returns s, HTML that will be decoded after termsafe has seen it, with each character
// reference (&#27;, &#x202e;) to what String would drop replaced by U+FFFD. It is replaced,
// not dropped: what is around a dropped one could make another.
//
// The joiners and variation selectors, written as they are or as a reference, are looked at
// in the text that is read: a tag is not part of it, and nothing joins over one. One written
// as it is that is out of its place there is dropped.
//
// It looks at s as it is decoded once. &amp;#27; is the text "&#27;" and stays.
func Refs(s string) string {
	refs := refRe.FindAllStringIndex(s, -1)
	if refs == nil && !strings.ContainsFunc(s, oneline.Placed) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	h := htmlText{s: s, refs: refs}
	var around oneline.Invisible
	open := false // the reference before has no ;, so what follows could become part of it
	for {
		c, ok := h.next()
		if !ok {
			return b.String()
		}
		written := s[c.from:h.at]
		if c.edge {
			around.Break()
			b.WriteString(written)
			open = false
			continue
		}
		keep := true
		for i, r := range c.text {
			rest := c.text[i+utf8.RuneLen(r):]
			keep = keep && !unsafeRune(r) && around.Keep(r, func() rune {
				if n := oneline.After(rest, unsafeRune, true); n != 0 {
					return n
				}
				return h.after()
			})
		}
		switch {
		case keep:
			b.WriteString(written)
			open = c.ref && !strings.HasSuffix(written, ";")
			continue
		case c.ref || open:
			b.WriteRune(utf8.RuneError)
			around.Keep(utf8.RuneError, nil)
		}
		open = false
	}
}

// htmlText reads the characters of the text of s, HTML.
type htmlText struct {
	s     string
	at    int
	refs  [][]int // the references from at on
	inTag bool
}

// htmlChar is a character of HTML's text, or what a reference stands for (ref; it may be
// several). edge: it is markup, or the quote of an attribute, and no text.
type htmlChar struct {
	from      int
	text      string
	ref, edge bool
}

func (h *htmlText) next() (htmlChar, bool) {
	if h.at >= len(h.s) {
		return htmlChar{}, false
	}
	c := htmlChar{from: h.at}
	if len(h.refs) > 0 && h.refs[0][0] == h.at {
		h.at, h.refs, c.ref = h.refs[0][1], h.refs[1:], true
		c.text = html.UnescapeString(h.s[c.from:h.at])
		return c, true
	}
	r, size := utf8.DecodeRuneInString(h.s[h.at:])
	h.at += size
	c.text = string(r)
	switch {
	case r == '<':
		c.edge, h.inTag = true, true
	case r == '>':
		c.edge, h.inTag = true, false
	case h.inTag && (r == '"' || r == '\''):
		c.edge = true
	}
	return c, true
}

// after is the next character of the text, as oneline.Invisible's Keep asks for it: 0 at
// an edge or the end, U+FFFD for a reference that will be replaced.
func (h htmlText) after() rune {
	for {
		c, ok := h.next()
		if !ok || c.edge {
			return 0
		}
		if r := oneline.After(c.text, unsafeRune, c.ref); r != 0 {
			return r
		}
	}
}

// Replace returns s with each character String would drop replaced by U+FFFD.
func Replace(s string) string {
	if Safe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	oneline.Walk(s, unsafeRune, true, func(_, _ int, r rune, keep bool) bool {
		if !keep {
			r = utf8.RuneError
		}
		b.WriteRune(r)
		return true
	})
	return b.String()
}

// ReplacePart is Replace for a part of a text that termsafe has seen whole: a joiner or a
// variation selector at its ends belongs with what is beside the part, and stays.
func ReplacePart(s string) string {
	beside := string(rune(0x6f22)) // (a kanji: any of them may follow it)
	s = Replace(beside + s + beside)
	return s[len(beside) : len(s)-len(beside)]
}
