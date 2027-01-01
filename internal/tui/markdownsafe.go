package tui

import (
	"bytes"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/amasok/asagao/internal/termsafe"
)

// What keeps rendered Markdown from driving the terminal. The text went through termsafe
// before, but glamour decodes character references (&#27;) as it draws, which makes control
// characters of text that had none. So:
//
//   - decodeRefs replaces the references to them in the parsed Markdown, decodes the others
//     and leaves glamour no & to decode, as it puts texts together that were apart
//     (~~&*#27;*~~). A block of code, which glamour draws as it is, keeps its references;
//   - onlyDrawn lets through, of what was drawn, only the sequences glamour writes.

// ampMarks stand for an & while Markdown is rendered (private characters one cell wide):
// the first one the text does not have is used.
var ampMarks = []string{"\uf8fa", "\uf8f9", "\uf8f8", "\uf8f7"}

// decodeRefs decodes the character references in the texts of doc, as glamour would, with
// amp for each & left. In HTML, which glamour takes the tags out of before it decodes, those
// to control characters are replaced and the others stay. The texts are added at the end of
// source, which is returned.
func decodeRefs(doc ast.Node, source []byte, amp string) []byte {
	add := func(s string) text.Segment {
		start := len(source)
		source = append(source, s...)
		return text.NewSegment(start, len(source))
	}
	inHTML := func(was *text.Segments) *text.Segments {
		now := text.NewSegments()
		now.Append(add(termsafe.Refs(string(was.Value(source)))))
		return now
	}
	decoded := func(s string) text.Segment {
		return add(strings.ReplaceAll(termsafe.ReplacePart(html.UnescapeString(s)), "&", amp))
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.HTMLBlock:
			n.SetLines(inHTML(n.Lines()))
			if n.HasClosure() { // (its last line, which may have text after the end)
				n.ClosureLine = add(termsafe.Refs(string(n.ClosureLine.Value(source))))
			}
		case *extast.Strikethrough:
			// glamour decodes all its text as one, that of a URL too: such a URL becomes a
			// link whose text is looked at as the others
			var urls []*ast.AutoLink
			_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
				if u, ok := c.(*ast.AutoLink); ok && entering && bytes.Contains(u.Label(source), []byte("&")) {
					urls = append(urls, u)
				}
				return ast.WalkContinue, nil
			})
			for _, u := range urls {
				link := ast.NewLink()
				link.Destination = u.URL(source)
				link.AppendChild(link, ast.NewTextSegment(add(string(u.Label(source)))))
				u.Parent().ReplaceChild(u.Parent(), u, link)
			}
		case *ast.RawHTML:
			n.Segments = inHTML(n.Segments)
		}
		t, ok := n.(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		s := string(t.Segment.Value(source))
		if !strings.Contains(s, "&") {
			return ast.WalkContinue, nil
		}
		t.Segment = decoded(s)
		return ast.WalkContinue, nil
	})
	return source
}

// maxNesting is how deep the quotes and lists of md, parsed as doc, are drawn in one another
// at width. glamour lays out what is in each again for every one around it, and deeper than
// the width has room for, each character is a line: a text in many of them, or a long one in
// some, would stop the screen.
func maxNesting(md string, doc ast.Node, width int) int {
	const most, drawn = 12, 10000 // (drawn: lines times depth, some 0.4 s)
	items := 0                    // (each a line of its own, also when they are on one: "- - - a")
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && n.Kind() == ast.KindListItem {
			items++
		}
		return ast.WalkContinue, nil
	})
	lines := 1 + max(strings.Count(md, "\n"), items) + len(md)/(3*max(10, width))
	return max(2, min(most, (width-10)/2, drawn/lines))
}

// flattenNesting puts what is in the quotes and lists of doc deeper than limit in the deepest
// one drawn: only bars and indentation go, a list's item keeps its marker as text. The texts
// made are added at the end of source, which is returned.
func flattenNesting(doc ast.Node, source []byte, limit int) []byte {
	nests := func(n ast.Node) bool { return n.Kind() == ast.KindBlockquote || n.Kind() == ast.KindList }
	var walk func(n ast.Node, depth int)
	walk = func(n ast.Node, depth int) {
		for ch := n.FirstChild(); ch != nil; {
			if !nests(ch) || depth < limit {
				d := depth
				if nests(ch) {
					d++
				}
				if ch.Type() != ast.TypeInline {
					walk(ch, d)
				}
				ch = ch.NextSibling()
				continue
			}
			// what is in it takes its place, and is looked at next
			var first ast.Node
			move := func(from ast.Node, marker string) {
				for c := from.FirstChild(); c != nil; {
					after := c.NextSibling()
					if marker != "" && c.Kind() != ast.KindTextBlock && c.Kind() != ast.KindParagraph {
						p := ast.NewParagraph()
						source = lead(p, source, marker, n)
						n.InsertBefore(n, ch, p)
						first, marker = cmpNode(first, p), ""
					}
					if c.Kind() == ast.KindTextBlock || c.Kind() == ast.KindParagraph {
						c = paragraphOf(c)
						source = lead(c, source, marker, n)
						marker = ""
					}
					n.InsertBefore(n, ch, c)
					first = cmpNode(first, c)
					c = after
				}
			}
			if list, ok := ch.(*ast.List); ok {
				i := list.Start
				for item := ch.FirstChild(); item != nil; item = item.NextSibling() {
					marker := "• "
					if list.IsOrdered() {
						marker = strconv.Itoa(i) + ". "
						i++
					}
					move(item, marker)
				}
			} else {
				move(ch, "")
			}
			next := ch.NextSibling()
			n.RemoveChild(n, ch)
			if next != nil && n.Kind() == ast.KindListItem && next.Kind() == ast.KindTextBlock { // (the nest ended its line)
				source = lead(next, source, "", n)
			}
			ch = cmpNode(first, next)
		}
	}
	walk(doc, 0)
	return source
}

// cmpNode is a, or b when there is no a.
func cmpNode(a, b ast.Node) ast.Node {
	if a != nil {
		return a
	}
	return b
}

// paragraphOf is the block of text b as a paragraph, which ends its line.
func paragraphOf(b ast.Node) ast.Node {
	if b.Kind() == ast.KindParagraph {
		return b
	}
	p := ast.NewParagraph()
	for c := b.FirstChild(); c != nil; {
		after := c.NextSibling()
		p.AppendChild(p, c)
		c = after
	}
	return p
}

// lead puts marker at the start of the block of text b, which goes into parent: on a line of
// its own in an item of a list, where glamour does not end one between two paragraphs. The
// box of a task, which only an item shows, is the marker when there is one.
func lead(b ast.Node, source []byte, marker string, parent ast.Node) []byte {
	at := b.FirstChild()
	if box, ok := at.(*extast.TaskCheckBox); ok && marker != "" {
		marker = "[ ] "
		if box.IsChecked {
			marker = "[✓] "
		}
	}
	add := func(s string) *ast.Text {
		t := ast.NewTextSegment(text.NewSegment(len(source), len(source)+len(s)))
		source = append(source, s...)
		b.InsertBefore(b, at, t)
		return t
	}
	if parent.Kind() == ast.KindListItem {
		add("").SetHardLineBreak(true)
	}
	if marker != "" {
		add(marker)
	}
	return source
}

// osc8Re matches the start (or end, with no URI) of an OSC 8 hyperlink as glamour writes
// it: ESC ] 8 ; params ; URI, ended by BEL or ST.
var osc8Re = regexp.MustCompile("\x1b\\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// drawnRe matches, at an ESC, a sequence glamour writes: a style or a hyperlink.
var drawnRe = regexp.MustCompile("^(?:\x1b\\[([0-9;]*)m|" + osc8Re.String() + ")")

// onlyDrawn is rendered Markdown with only what glamour draws with: the styles drawnStyle
// knows, and the OSC 8 hyperlinks that may be clicked. Of every other sequence the control
// characters go (termsafe), which leaves plain text.
//
// glamour makes every link of a description or comment clickable, and a link to file:,
// vscode:, ssh: and the like would run an application with one cmd+click (#113): the link's
// text and its URL are still shown, as plain text.
func onlyDrawn(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for s != "" {
		i := strings.IndexByte(s, '\x1b')
		if i < 0 {
			i = len(s)
		}
		b.WriteString(termsafe.String(s[:i]))
		if s = s[i:]; s == "" {
			break
		}
		m := drawnRe.FindStringSubmatchIndex(s)
		if m == nil {
			s = s[1:]
			continue
		}
		seq := s[:m[1]]
		s = s[m[1]:]
		if m[2] >= 0 { // a style
			if drawnStyle(seq[m[2]:m[3]]) {
				b.WriteString(seq)
			}
		} else if uri := seq[m[4]:m[5]]; uri == "" || termsafe.Safe(seq[1:m[5]]) && clickableURI(uri) {
			b.WriteString(seq) // the end of a link, or a link that may stay
		}
	}
	return b.String()
}

// drawnStyle reports whether the parameters of a style (SGR) are ones Markdown is drawn
// with: bold, faint, italic, underline, reverse, struck out, colors, and their ends. No
// concealed nor blinking text.
func drawnStyle(params string) bool {
	if params == "" {
		return true
	}
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		n := 0
		if ps[i] != "" {
			var err error
			if n, err = strconv.Atoi(ps[i]); err != nil {
				return false
			}
		}
		switch {
		case n == 38 || n == 48: // 38;5;n or 38;2;r;g;b
			more := 0
			if i+1 < len(ps) {
				more = map[string]int{"5": 2, "2": 4}[ps[i+1]]
			}
			if more == 0 || i+more >= len(ps) || slices.Contains(ps[i:i+more+1], "") {
				return false
			}
			i += more
		case n >= 0 && n <= 4, n == 7, n == 9, n >= 22 && n <= 24, n == 27, n == 29,
			n >= 30 && n <= 37, n >= 39 && n <= 47, n == 49, n >= 90 && n <= 97, n >= 100 && n <= 107:
		default:
			return false
		}
	}
	return true
}
