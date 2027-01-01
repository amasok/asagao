// Package richtext converts Asana rich text (html_notes / html_text) to Markdown.
//
// Asana's rich text is a small HTML subset: <body>, <strong>, <em>, <u>, <s>, <code>, <pre>,
// <a href>, <ul>/<ol>/<li>, <h1>, <h2>, <h3>, <hr>, <blockquote>, <img> and plain newlines in text.
// Images are emitted as an ImageToken line so the renderer can put the picture (or a
// placeholder) exactly where it appeared.
package richtext

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/amasok/asagao/internal/i18n"
)

// ImageToken marks where an image appeared; %s is the attachment gid.
const imageTokenFormat = "⟦img:%s⟧"

// editableImageAlt is the alt text of an image in the editable Markdown (![画像](asana:GID)):
// part of the form the editors, the TUI's help and MCP's tools all write, kept in every
// language (FromMarkdown reads an image back whatever its alt text).
const editableImageAlt = "画像"

// ImageTokenRe matches image tokens in rendered output.
var ImageTokenRe = regexp.MustCompile(`⟦img:(\d+)⟧`)

func ImageToken(gid string) string { return fmt.Sprintf(imageTokenFormat, gid) }

var assetID = regexp.MustCompile(`asset_id=(\d+)`)

// ToMarkdown converts Asana rich text HTML to Markdown for display. Images become image
// tokens and mentions bold text. It returns "" if s is empty.
func ToMarkdown(s string) string { return convert(s, false, nil) }

// ToEditableMarkdown converts Asana rich text to Markdown for editing: images and mentions
// are kept as ![画像](asana:GID) and [@Name](asana:user:GID) so FromMarkdown can restore them.
func ToEditableMarkdown(s string) string { return convert(s, true, nil) }

// ToEditableMarkdownWith is ToEditableMarkdown with image links chosen by imageDest (e.g. a
// local file path so editor plugins can show the image). FromMarkdown recognises cached
// attachment paths (".../attachments/<gid>-name") as well as asana:<gid>.
func ToEditableMarkdownWith(s string, imageDest func(gid string) string) string {
	return convert(s, true, imageDest)
}

// ToEditableMarkdownMax is ToEditableMarkdown, stopped when it takes more than max bytes: a
// quote's marks are written on each of its lines, so many lines in a deep quote make a text
// hundreds of times as long (Issue #427). It then returns "" and false: never a part, which
// would lose the rest when it is written back. So it does for a text nested too deeply to be
// read, which ToEditableMarkdown gives as the HTML it is.
func ToEditableMarkdownMax(s string, max int) (md string, ok bool) {
	return convertMax(s, true, nil, max)
}

// tooLong is what the converter is stopped with (a panic, recovered by convertMax).
type tooLong struct{}

func convert(s string, editable bool, imageDest func(string) string) string {
	md, _ := convertMax(s, editable, imageDest, math.MaxInt)
	return md
}

func convertMax(s string, editable bool, imageDest func(string) string, max int) (md string, ok bool) {
	return convertNaming(s, editable, imageDest, max, nil)
}

// convertNaming is convertMax with each mention written as mentionAs gives it ("" or nil:
// as convertMax does), for Markdown that is only read (ShownPair).
func convertNaming(s string, editable bool, imageDest func(string) string, max int, mentionAs func(string) string) (md string, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, stopped := r.(tooLong); !stopped {
				panic(r)
			}
			md, ok = "", false
		}
	}()
	if md = convertWithin(s, editable, imageDest, max, mentionAs); len(md) > max {
		return "", false
	}
	return md, true
}

func convertWithin(s string, editable bool, imageDest func(string) string, max int, mentionAs func(string) string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	// "<a data-asana-gid="1"/>" (a mention as FromMarkdown writes it, kept in the cache until
	// the next sync) is not self-closing in HTML: the text after it would become its text
	s = selfClosingA.ReplaceAllString(s, "<a$1></a>")
	// Asana's rich text is XML, where "<pre>\nx" is the code "\nx"; an HTML reader drops a
	// line break right after <pre>, so one more is put there for it to drop (#65)
	s = preStartBreak.ReplaceAllString(s, "$1\n$2")
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil { // (more elements in one another than html.Parse takes)
		if max < math.MaxInt {
			panic(tooLong{}) // HTML is not Markdown to write back: it would become text
		}
		return s
	}
	splitCodeLines(doc)
	demoteBlocksInItems(doc)
	moveTextAfterNestedLists(doc)
	normalizeMarks(doc)
	moveEdgeSpaceOutOfMarks(doc)
	c := &converter{editable: editable, imageDest: imageDest, max: max, mentionAs: mentionAs}
	c.walk(doc)
	c.keepTrailingSpace(blockEnds)
	// For display a space sets delimiters apart: the renderer would show "\ " as it is.
	sep := " "
	if editable {
		sep = `\ `
	}
	return tidy(separateTokens(c.b.String(), c.tokens, sep))
}

// preStartBreak matches a <pre> tag and the line break right after it.
var preStartBreak = regexp.MustCompile(`(?i)(<pre(?:\s[^<>]*)?>)(\r\n|\r|\n)`)

// splitCodeLines makes inline code over line breaks (<code>x\ny</code>) code of each line
// with the line breaks between them as text (<code>x</code>\n<code>y</code>): a code span
// cannot hold a line break (Markdown reads it as a space, and a blank line would end the
// paragraph), and text keeps it as text keeps any other (#65). A blank line (or one of only
// spaces) is text too, not code: it is the blank line between lines of code (code of spaces
// would be content that is not text, so a list item would end at the blank line before it).
func splitCodeLines(n *html.Node) {
	split := false
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		switch {
		case ch.Type == html.ElementNode && ch.DataAtom == atom.Pre:
			// code in a code block is the block's text
		case ch.Type == html.ElementNode && ch.DataAtom == atom.Code:
			if t := textOf(ch); strings.Contains(t, "\n") {
				for i, l := range strings.Split(t, "\n") {
					if i > 0 {
						n.InsertBefore(&html.Node{Type: html.TextNode, Data: "\n"}, ch)
					}
					if asciiBlank(l) {
						if l != "" {
							n.InsertBefore(&html.Node{Type: html.TextNode, Data: l}, ch)
						}
					} else {
						code := &html.Node{Type: html.ElementNode, Data: "code", DataAtom: atom.Code}
						code.AppendChild(&html.Node{Type: html.TextNode, Data: l})
						n.InsertBefore(code, ch)
					}
				}
				n.RemoveChild(ch)
				split = true
			}
		default:
			splitCodeLines(ch)
		}
		ch = next
	}
	if split {
		// one text node with the text around it, so that a line of it is escaped as a whole
		// ("  " then " ---" would be a setext underline, as two pieces of text)
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			for ch.Type == html.TextNode && ch.NextSibling != nil && ch.NextSibling.Type == html.TextNode {
				ch.Data += ch.NextSibling.Data
				n.RemoveChild(ch.NextSibling)
			}
		}
	}
}

// Images returns the gids of images in the rich text, in order.
func Images(s string) []string {
	var gids []string
	for _, m := range ImageTokenRe.FindAllStringSubmatch(ToMarkdown(s), -1) {
		gids = append(gids, m[1])
	}
	return gids
}

type converter struct {
	editable  bool
	imageDest func(gid string) string
	mentionAs func(gid string) string // (convertNaming)
	b         bytes.Buffer
	max       int                 // the most bytes b may hold (see tooLong)
	lists     []listState         // nesting of ul/ol
	altLists  map[*html.Node]bool // lists written with the other marker (see altMarker)
	pre       int                 // inside <pre>
	quote     int                 // inside <blockquote>
	heading   int                 // inside <h1>, <h2>, <h3>: one line (see heading)
	// headingImages are the images of the heading being written for display, which go
	// after it, each as a block of its own (see image).
	headingImages []string
	// outOfItem is set when a block in a list item (a quote, a code block) has started a
	// new paragraph: Markdown has ended the list there, so what follows is not in the item.
	outOfItem bool
	// lineStart is where the text of the current Markdown line starts in b: after the
	// newline and the structure written at the start of the line (blockquote prefixes, list
	// item markers). Keeping it as state makes atLineStart constant time (#23).
	lineStart int
	// tokens are the emphasis delimiters and code fences written to b, in order, for
	// separateTokens (#58).
	tokens []inlineToken
	strong int // inside <strong>: a mention shown as bold is not bold again
	inLink int // inside the text of a link (see keepBlankLineInItem)
	// afterList is set from the end of a list until something other than blank lines and
	// quote prefixes is written: indentation written as it is on the first line with text
	// would be read as the list item's (see text, #13).
	afterList bool
}

type listState struct {
	ordered bool
	alt     bool // written with the other marker ("*", "1)"): see altMarker
	n       int
}

func (c *converter) write(s string) {
	if c.afterList && strings.Trim(s, "> \t\n") != "" {
		c.afterList = false
	}
	if len(s) > c.max-c.b.Len() {
		panic(tooLong{})
	}
	c.b.WriteString(s)
	if strings.HasSuffix(s, "\n") {
		c.markLineStart()
	}
}

// markLineStart records that what has been written so far is line structure: the next
// text starts the line.
func (c *converter) markLineStart() { c.lineStart = c.b.Len() }

// endsWith reports whether the output ends with suffix.
func (c *converter) endsWith(suffix string) bool {
	return bytes.HasSuffix(c.b.Bytes(), []byte(suffix))
}

// newline starts a new line, keeping blockquote prefixes.
func (c *converter) newline() {
	c.write("\n")
	if c.quote > 0 {
		c.write(strings.Repeat("> ", c.quote))
		c.markLineStart()
	}
}

// keepTrailingSpace is called before a line break: Markdown drops spaces and tabs at the end
// of a line (and reads two spaces as a line break), so the last one of the text written on
// this line becomes a character reference, which Markdown keeps as text (#45). Lines with
// no text other than whitespace are left alone, and so is a line break in the text that
// ends a block (when follows reports that no text comes after it): there the break and the
// spaces both go, as Asana trims them, and keeping only the spaces would change the text
// once and then again on the next round trip. Where the block itself ends (blockEnds), the
// spaces are the end of its text and are kept (#48).
func (c *converter) keepTrailingSpace(follows func() bool) {
	if c.pre > 0 {
		return
	}
	b := c.b.Bytes()
	n := len(b)
	if n == c.lineStart || (b[n-1] != ' ' && b[n-1] != '\t') {
		return
	}
	if len(bytes.TrimRight(b[c.lineStart:], " \t")) == 0 || !follows() {
		return
	}
	ch := b[n-1]
	c.b.Truncate(n - 1)
	if c.editable && n-1 > c.lineStart && urlBefore(lastWord(b[c.lineStart:n-1])) {
		// Linkify would read the reference on as part of the URL (#77): an escaped space,
		// which FromMarkdown reads as nothing, ends the URL
		c.write(`\ `)
	}
	c.write(indentRef[ch])
}

// lastWord is the text after the last whitespace in b.
func lastWord(b []byte) string { return string(b[bytes.LastIndexFunc(b, unicode.IsSpace)+1:]) }

// blockEnds is keepTrailingSpace's follows where a block ends right after the text.
func blockEnds() bool { return true }

// block makes sure the next content starts a new paragraph: after a blank line, on a line
// that starts with the blockquote prefixes of the current depth. Inside a quote the blank
// line is a quote line too (">"), so the quote goes on; when a quote ends, the blank line
// is at the depth outside it, which ends the quote (#51).
func (c *converter) block() {
	if len(c.lists) > 0 {
		c.outOfItem = true
	}
	if !c.lineBlank(c.lineStartOf(c.b.Len())) {
		c.keepTrailingSpace(blockEnds)
		c.write("\n")
	}
	cur := c.lineStartOf(c.b.Len())
	if cur == 0 {
		c.setPrefix()
		return
	}
	// The blank line goes after the line above, at the depth of both it and the next line;
	// if the line above is already blank, it is rewritten so that quotes that have ended end.
	prev := c.lineStartOf(cur - 1)
	d := min(quoteDepth(c.b.Bytes()[prev:cur-1]), c.quote)
	if c.lineBlank(prev) {
		cur = prev
	}
	c.b.Truncate(cur)
	c.write(blankQuoteLine(d) + "\n")
	c.setPrefix()
}

// lineStartOf is where the line holding position i of the output starts.
func (c *converter) lineStartOf(i int) int {
	return bytes.LastIndexByte(c.b.Bytes()[:i], '\n') + 1
}

// lineBlank reports whether the line starting at i (up to the next newline or the end of
// the output) holds nothing but blockquote prefixes and whitespace.
func (c *converter) lineBlank(i int) bool {
	l := c.b.Bytes()[i:]
	if j := bytes.IndexByte(l, '\n'); j >= 0 {
		l = l[:j]
	}
	return len(bytes.Trim(l, "> \t")) == 0
}

// setPrefix starts the current line, which holds only blockquote prefixes and whitespace,
// again with the prefixes of the current quote depth.
func (c *converter) setPrefix() {
	c.b.Truncate(c.lineStartOf(c.b.Len()))
	c.write(strings.Repeat("> ", c.quote))
	c.markLineStart()
}

// quoteDepth counts the blockquote prefixes at the start of a line.
func quoteDepth(l []byte) int {
	d := 0
	for {
		l = bytes.TrimLeft(l, " ")
		if len(l) == 0 || l[0] != '>' {
			return d
		}
		d++
		l = l[1:]
	}
}

// blankQuoteLine is a blank line inside d blockquotes.
func blankQuoteLine(d int) string { return strings.TrimSuffix(strings.Repeat("> ", d), " ") }

func (c *converter) children(n *html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.walk(ch)
	}
}

func (c *converter) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		c.text(n)
		return
	case html.ElementNode:
	default:
		c.children(n)
		return
	}
	switch n.DataAtom {
	case atom.Strong, atom.B:
		c.wrap(n, "**")
	case atom.Em, atom.I:
		c.wrap(n, "*")
	case atom.S, atom.Strike, atom.Del:
		c.wrap(n, "~~")
	case atom.U:
		c.children(n) // Markdown has no underline
	case atom.Code:
		if c.pre > 0 {
			c.children(n)
		} else {
			c.codeSpan(textOf(n))
		}
	case atom.Pre:
		c.block()
		c.pre++
		c.codeBlock(strings.TrimRight(textOf(n), "\n"), codeLanguage(attr(n, "data-language")))
		c.pre--
		c.block()
	case atom.A:
		c.link(n)
	case atom.H1, atom.H2, atom.H3:
		c.block()
		c.headingLine(n)
		c.block()
		for _, gid := range c.headingImages {
			c.write(ImageToken(gid))
			c.block()
		}
		c.headingImages = nil
	case atom.Hr:
		c.block()
		c.write("---")
		c.block()
	case atom.Br:
		if c.heading > 0 {
			c.write(" ") // a heading is one line
			return
		}
		c.keepTrailingSpace(func() bool { return c.contentFollows(n, true) })
		if !c.keepBlankLineInItem(func() bool { return c.contentFollows(n, false) }) {
			c.write("  ")
		}
		c.newline()
	case atom.Blockquote:
		c.block()
		c.quote++
		c.setPrefix()
		start := c.b.Len()
		c.children(n)
		if len(bytes.Trim(c.b.Bytes()[start:], "> \t\n")) == 0 {
			// nothing in the quote: a quote line alone would be taken for a blank line and
			// dropped, so write a space as a character reference (read back as an empty quote)
			c.b.Truncate(start)
			c.setPrefix()
			c.write("&#32;")
		}
		c.quote--
		c.block()
	case atom.Ul, atom.Ol:
		if len(c.lists) == 0 {
			c.block()
		}
		c.lists = append(c.lists, listState{ordered: n.DataAtom == atom.Ol, alt: c.altMarker(n)})
		c.children(n)
		c.lists = c.lists[:len(c.lists)-1]
		if len(c.lists) == 0 {
			c.block()
			c.afterList = true
		}
	case atom.Li:
		c.listItem(n)
	case atom.Img:
		c.image(n)
	default: // html, head, body, div, p, span, …
		if n.DataAtom == atom.P || n.DataAtom == atom.Div {
			c.block()
			c.children(n)
			c.block()
			return
		}
		c.children(n)
	}
}

func (c *converter) text(n *html.Node) {
	t := n.Data
	if c.pre > 0 {
		c.write(t)
		return
	}
	if c.heading > 0 {
		// a heading is one line: its line breaks are spaces (as Markdown shows a setext
		// heading's), and no line of it starts a block
		c.write(escape(headingBreaks.Replace(t), false))
		return
	}
	inList := len(c.lists) > 0
	if inList && asciiBlank(t) && betweenListTags(n) {
		return // whitespace between list tags
	}
	// Editable Markdown shows indentation as it is (FromMarkdown keeps it); inside list items
	// it stays a character reference, as indentation there is list structure. So it does on
	// the first line with text after a list (see afterList): indented as far as the item's
	// text, it would go on the item (#13).
	rawIndent := c.editable && !inList
	// after indentation written by text before (in another element), the line still starts
	// here as Markdown reads it: "\t" then "#" would be a heading, or code
	lineStart := c.atLineStart() || len(bytes.Trim(c.b.Bytes()[c.lineStart:], " \t")) == 0
	t = escapeText(t, lineStart, rawIndent, c.prevByte(), c.nextOnLine(n))
	// Asana keeps line breaks as plain newlines: make them Markdown line breaks.
	lines := strings.Split(t, "\n")
	last := len(lines) - 1
	for i, l := range lines {
		if i > 0 {
			c.keepTrailingSpace(func() bool { return nonBlank(lines[i:]) || c.contentFollows(n, true) })
			switch {
			case c.keepBlankLineInItem(func() bool { return nonBlank(lines[i:]) || c.contentFollows(n, false) }):
			case len(bytes.TrimSpace(c.b.Bytes()[c.lineStart:])) > 0 && (l != "" || i == last && c.lineContentFollows(n)):
				// a line break inside a paragraph needs a hard break ("  "); blank lines don't.
				// The line is the output's (text before n on it too), and what follows may be
				// in the next element: as a <br> there is written (#24)
				c.write("  ")
			}
			c.newline()
		}
		if rawIndent && c.afterList && c.atLineStart() && l != "" && (l[0] == ' ' || l[0] == '\t') &&
			(!asciiBlank(l) || i == last && c.lineContentFollows(n)) {
			l = indentRef[l[0]] + l[1:] // the first line with text after a list
		} else if i == last && !rawIndent && l != "" && asciiBlank(l) && c.atLineStart() &&
			c.lineContentFollows(n) {
			// whitespace before inline content at the start of a line (in a list item, or
			// for display): Markdown would drop it as indentation
			l = indentRef[l[0]] + l[1:]
		}
		c.write(l)
	}
}

// nextOnLine is the first byte written after text n on its line, '\n' if the line ends
// there: text, or a placeholder for what an inline element writes first.
func (c *converter) nextOnLine(n *html.Node) byte {
	for ; n != nil; n = n.Parent {
		for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
			switch {
			case sib.Type == html.TextNode:
				if sib.Data != "" {
					return sib.Data[0]
				}
			case sib.Type != html.ElementNode:
			case sib.DataAtom == atom.Br, blockAtoms[sib.DataAtom]:
				return '\n'
			case transparentAtoms[sib.DataAtom] && !markAtoms[sib.DataAtom]:
				if b, ok := firstOnLine(sib); ok {
					return b
				}
			default:
				return 'x' // a delimiter, a link, code or an image
			}
		}
		if p := n.Parent; p == nil || p.Type != html.ElementNode || blockAtoms[p.DataAtom] {
			return '\n'
		}
	}
	return '\n'
}

// firstOnLine is nextOnLine for what element n (written as its children) writes first:
// text, '\n' for a line break in it (#14), or a placeholder; ok is false if n writes nothing.
func firstOnLine(n *html.Node) (b byte, ok bool) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == html.TextNode:
			if ch.Data != "" {
				return ch.Data[0], true
			}
		case ch.Type != html.ElementNode:
		case ch.DataAtom == atom.Br, blockAtoms[ch.DataAtom]:
			return '\n', true
		case transparentAtoms[ch.DataAtom] && !markAtoms[ch.DataAtom]:
			if b, ok := firstOnLine(ch); ok {
				return b, true
			}
		default:
			return 'x', true
		}
	}
	return 0, false
}

// prevByte is the output byte before the next text, as Linkify sees it (see escapeInline):
// a line break at the start of a line, and a space right after a delimiter or a link
// (Linkify starts a link right after an inline element).
func (c *converter) prevByte() byte {
	switch {
	case c.atLineStart():
		return '\n'
	case len(c.tokens) > 0 && c.tokens[len(c.tokens)-1].end() == c.b.Len():
		return ' '
	}
	return c.b.Bytes()[c.b.Len()-1]
}

// betweenListTags reports whether whitespace-only text n is layout between list tags: a
// child of <ul>/<ol>, or a child of <li> with no inline content before or after it (an
// item of only whitespace, or next to a nested list). Whitespace next to inline content in
// an item is text: between inline elements ("<a>a</a> <a>b</a>", #51), before them, or at
// the end of the item's text (#48).
func betweenListTags(n *html.Node) bool {
	p := n.Parent
	if p == nil || p.Type != html.ElementNode {
		return false
	}
	switch p.DataAtom {
	case atom.Ul, atom.Ol:
		return true
	case atom.Li:
		isBlock := func(s *html.Node) bool {
			return s == nil || s.Type == html.ElementNode && blockAtoms[s.DataAtom]
		}
		return isBlock(n.PrevSibling) && isBlock(n.NextSibling)
	}
	return false
}

// keepBlankLineInItem is called before a line break in a list item: if the line is blank and
// text of the item follows (inlineFollows), the blank line would end the item and the rest
// would leave the list. A line of only a backslash is a line break instead (a hard break at
// its end), so the item goes on (#51). So it is in the text of a link, where a blank line
// would end the paragraph and leave "[" and "](…)" as text (#22). It reports whether it
// wrote one.
func (c *converter) keepBlankLineInItem(inlineFollows func() bool) bool {
	inItem := len(c.lists) > 0 && !c.outOfItem
	if !inItem && c.inLink == 0 || c.pre > 0 || len(bytes.TrimLeft(c.b.Bytes()[c.lineStart:], " \t")) > 0 ||
		!inlineFollows() {
		return false
	}
	c.b.Truncate(c.lineStart)
	c.write(`\`)
	return true
}

// atLineStart reports whether the next text starts a line of Markdown: at the start of the
// output, after a newline, blockquote prefixes or a list item marker.
func (c *converter) atLineStart() bool { return c.b.Len() == c.lineStart }

// contentFollows reports whether something comes after n in the same block: text in a
// following sibling (of n, or of the inline elements around it), or, with blocks, a block
// element, before the block ends. Line breaks are skipped; images and mentions count as
// text. Only when the block ends after n are the spaces before a line break at n dropped
// (see keepTrailingSpace); a line break before a nested block is where FromMarkdown
// separates the text from the block, so the spaces there are the end of the text and are
// kept (#48).
func (c *converter) contentFollows(n *html.Node, blocks bool) bool {
	for ; n != nil; n = n.Parent {
		for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
			switch {
			case sib.Type == html.TextNode:
				if !asciiBlank(sib.Data) {
					return true
				}
			case sib.Type != html.ElementNode, sib.DataAtom == atom.Br:
			case blockAtoms[sib.DataAtom]:
				return blocks
			case sib.DataAtom == atom.Img:
				if writes, inline := c.imageWrites(sib); writes {
					return inline || blocks // displayed as a block of its own
				}
			case !asciiBlank(textOf(sib)) || attr(sib, "data-asana-gid") != "" || hasAsanaRef(sib):
				return true
			}
		}
		if p := n.Parent; p == nil || p.Type != html.ElementNode || blockAtoms[p.DataAtom] {
			return false
		}
	}
	return false
}

// lineContentFollows reports whether inline content comes after n on the same line: before
// a line break, a newline in text, or a block.
func (c *converter) lineContentFollows(n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
			switch {
			case sib.Type == html.TextNode:
				line, _, nl := strings.Cut(sib.Data, "\n")
				if !asciiBlank(line) {
					return true
				}
				if nl {
					return false
				}
			case sib.Type != html.ElementNode:
			case sib.DataAtom == atom.Br, blockAtoms[sib.DataAtom]:
				return false
			case sib.DataAtom == atom.Img:
				if writes, inline := c.imageWrites(sib); writes {
					return inline
				}
			default:
				// an inline element: what it writes first
				if attr(sib, "data-asana-gid") != "" {
					return true
				}
				if content, ended := c.firstLineContent(sib); content {
					return true
				} else if ended {
					return false
				}
			}
		}
		if p := n.Parent; p == nil || p.Type != html.ElementNode || blockAtoms[p.DataAtom] {
			return false
		}
	}
	return false
}

// firstLineContent looks at what inline element n writes up to its first line break (a
// newline in text, a <br> or a block in it, #14): whether there is inline content, and
// whether the line ends in n.
func (c *converter) firstLineContent(n *html.Node) (content, ended bool) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == html.TextNode:
			line, _, nl := strings.Cut(ch.Data, "\n")
			if !asciiBlank(line) {
				return true, false
			}
			if nl {
				return false, true
			}
		case ch.Type != html.ElementNode:
		case ch.DataAtom == atom.Br, blockAtoms[ch.DataAtom]:
			return false, true
		case ch.DataAtom == atom.Img:
			if writes, inline := c.imageWrites(ch); writes {
				return inline, !inline
			}
		case attr(ch, "data-asana-gid") != "":
			return true, false
		default:
			if content, ended := c.firstLineContent(ch); content || ended {
				return content, ended
			}
		}
	}
	return false, false
}

// blockAtoms are the elements that start a block of their own (see walk).
var blockAtoms = map[atom.Atom]bool{
	atom.Html: true, atom.Body: true, atom.P: true, atom.Div: true, atom.Pre: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.Hr: true, atom.Blockquote: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true,
}

// asciiSpace reports whether r is whitespace as Markdown structure sees it (spaces, tabs,
// line breaks). Other whitespace (U+3000, NBSP) is text: an item or quote holding only it
// is not empty, and it is not indentation.
func asciiSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

// asciiBlank reports whether s holds nothing but asciiSpace characters.
func asciiBlank(s string) bool { return strings.TrimFunc(s, asciiSpace) == "" }

// nonBlank reports whether one of lines has something other than spaces and tabs.
func nonBlank(lines []string) bool {
	for _, l := range lines {
		if !asciiBlank(l) {
			return true
		}
	}
	return false
}

func (c *converter) wrap(n *html.Node, mark string) {
	if strings.TrimSpace(textOf(n)) == "" && !hasAsanaRef(n) {
		c.children(n)
		return
	}
	if mark == "**" {
		c.strong++
		defer func() { c.strong-- }()
	}
	c.token(mark, true, true)
	c.children(n)
	c.token(mark, false, true)
}

// token writes delimiter s and records it (see separateTokens).
func (c *converter) token(s string, open, mark bool) {
	c.tokens = append(c.tokens, inlineToken{pos: c.b.Len(), s: s, open: open, mark: mark})
	c.write(s)
}

// codeSpan writes s as an inline code span (see codeSpan), recording its fences.
func (c *converter) codeSpan(s string) {
	if s == "" { // (Markdown has no empty one)
		return
	}
	span := codeSpan(s)
	fence := span[:strings.IndexFunc(span, func(r rune) bool { return r != '`' })]
	c.token(fence, true, false)
	c.write(span[len(fence) : len(span)-len(fence)])
	c.token(fence, false, false)
}

// markAtoms are the elements written as emphasis marks ("**", "*", "~~", see walk).
var markAtoms = map[atom.Atom]bool{
	atom.Strong: true, atom.B: true, atom.Em: true, atom.I: true,
	atom.S: true, atom.Strike: true, atom.Del: true,
}

// moveEdgeSpaceOutOfMarks moves whitespace (and line breaks) at the start and the end of
// emphasis out of it: "<strong>a </strong>b" becomes "<strong>a</strong> b". Markdown does
// not close "**" right after a space nor open it right before one, so "**a **b" would be
// read back as text with the marks in it (#49). Where the space is, before or after the
// mark, looks the same.
func moveEdgeSpaceOutOfMarks(n *html.Node) {
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		moveEdgeSpaceOutOfMarks(ch) // inner marks first: their spaces then are at our edges
		// a link's text is trimmed too (see link): its spaces go outside, so the words
		// around it stay apart (#61)
		if ch.Type == html.ElementNode && (markAtoms[ch.DataAtom] || ch.DataAtom == atom.A) && ch.Parent != nil {
			for _, s := range edgeSpace(ch, true) {
				ch.Parent.InsertBefore(s, ch)
			}
			// in document order, right before what followed the mark ("x<br>\u00a0" stays so:
			// the other way round, the <br> would meet one after the mark, a blank line)
			for _, s := range edgeSpace(ch, false) {
				ch.Parent.InsertBefore(s, next)
			}
		}
		ch = next
	}
}

// edgeSpace removes the whitespace text and line breaks at the start (or the end) of n,
// looking into elements that are written only as their children (<u>, <span>, marks), and
// returns them in document order.
func edgeSpace(n *html.Node, start bool) []*html.Node {
	var out []*html.Node
	for {
		ch := n.FirstChild
		if !start {
			ch = n.LastChild
		}
		switch {
		case ch == nil:
			return out
		case ch.Type == html.ElementNode && ch.DataAtom == atom.Br:
			n.RemoveChild(ch)
			out = appendEdge(out, ch, start)
			continue
		case ch.Type == html.ElementNode && transparentAtoms[ch.DataAtom]:
			inner := edgeSpace(ch, start)
			if start {
				out = append(out, inner...)
			} else {
				out = append(inner, out...)
			}
			if ch.FirstChild != nil {
				return out
			}
			n.RemoveChild(ch) // nothing left in it
			continue
		case ch.Type != html.TextNode:
			return out
		}
		var sp string
		if start {
			rest := strings.TrimLeftFunc(ch.Data, unicode.IsSpace)
			sp, ch.Data = ch.Data[:len(ch.Data)-len(rest)], rest
		} else {
			rest := strings.TrimRightFunc(ch.Data, unicode.IsSpace)
			sp, ch.Data = ch.Data[len(rest):], rest
		}
		if sp != "" {
			out = appendEdge(out, &html.Node{Type: html.TextNode, Data: sp}, start)
		}
		if ch.Data != "" {
			return out
		}
		n.RemoveChild(ch)
	}
}

// appendEdge adds a node taken from the start (appended) or the end (prepended) of an element.
func appendEdge(out []*html.Node, n *html.Node, start bool) []*html.Node {
	if start {
		return append(out, n)
	}
	return append([]*html.Node{n}, out...)
}

// transparentAtoms are inline elements written only as their children.
var transparentAtoms = map[atom.Atom]bool{
	atom.Strong: true, atom.B: true, atom.Em: true, atom.I: true,
	atom.S: true, atom.Strike: true, atom.Del: true, atom.U: true, atom.Span: true, atom.Font: true,
}

// selfClosingA matches an <a> tag written as self-closing ("<a data-asana-gid="1"/>").
var selfClosingA = regexp.MustCompile(`<a(\s[^<>]*?)\s*/>`)

func (c *converter) link(n *html.Node) {
	href := attr(n, "href")
	// (blank lines in it are one line break: written as the text, a blank line would end
	// the paragraph, #22; styledLink text is written by walk, which keeps them)
	text := linkBlankLines.ReplaceAllString(strings.TrimSpace(textOf(n)), "\n")
	if c.heading > 0 {
		text = headingBreaks.Replace(text) // a heading is one line
	}
	gid, typ := attr(n, "data-asana-gid"), attr(n, "data-asana-type")
	// A mention as Asana returns it has data-asana-type="user" and the name; as FromMarkdown
	// writes it, only the gid.
	mention := gid != "" && (typ == "user" || (typ == "" && href == ""))
	if mention && text == "" {
		text = "@" + gid // the name is not known until the next sync
	}
	switch {
	case mention && c.mentionAs != nil && c.mentionAs(gid) != "":
		c.write(c.mentionAs(gid))
	case c.editable && mention:
		c.token("[", true, false) // (a URL right before it would be read on into it)
		c.write(escape(text, false) + "](" + mentionScheme + gid)
		c.token(")", false, false)
	case mention || typ == "user" || strings.HasPrefix(text, "@"):
		// a mention, bold (unless it is in bold already: "****" is not bold)
		if c.strong > 0 {
			c.write(escape(text, false))
			return
		}
		c.token("**", true, true)
		c.write(escape(text, false))
		c.token("**", false, true)
	case (href == "" || text == href && !styledLink(n)) && autolinkSafe(text):
		// (a URL with emphasis in it is written as a link of its text, which keeps it, #24)
		c.write("<" + text + ">")
	case href == "":
		c.write(escape(text, false)) // not a link
	default:
		// "!" just before the link would make it an image (of an attachment, for a local path)
		if c.endsWith("!") {
			c.b.Truncate(c.b.Len() - 1)
			c.write(`\!`)
		}
		c.token("[", true, false)
		if styledLink(n) {
			// its emphasis and code, which FromMarkdown keeps in the link (#15), and its
			// lines as text() writes them: keepBlankLineInItem keeps a blank line from
			// ending the paragraph (#22)
			c.inLink++
			c.children(n)
			c.inLink--
		} else {
			c.write(escape(text, false))
		}
		c.write("](" + linkDest(href))
		c.token(")", false, false)
	}
}

// linkBlankLines matches a run of blank lines, with the line break before them.
var linkBlankLines = regexp.MustCompile(`\n(?:[ \t]*\n)+`)

// styledLink reports whether the text of link n has emphasis, code or line breaks in it,
// and nothing else but text and elements written only as their children: written by walk,
// the link text keeps them, and the spaces at the end of its lines and its blank lines
// (#22). (Images, <br> and other links in it are written as the text.)
func styledLink(n *html.Node) bool {
	styled := false
	var rec func(*html.Node) bool
	rec = func(n *html.Node) bool {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			switch {
			case ch.Type == html.TextNode:
			case ch.Type != html.ElementNode:
				return false
			case ch.DataAtom == atom.Code:
				styled = true
			case transparentAtoms[ch.DataAtom]:
				styled = styled || markAtoms[ch.DataAtom]
				if !rec(ch) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	return rec(n) && (styled || strings.Contains(textOf(n), "\n"))
}

// autolinkSafe reports whether u can be written as an autolink (<u>): a URL with a scheme
// and nothing that would end the autolink early or make it raw HTML instead.
var autolinkRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]{1,31}:[^\x00-\x20<>\x7f]*$`)

func autolinkSafe(u string) bool { return autolinkRe.MatchString(u) }

// linkDest writes href as a Markdown link destination that reads back as the same href
// (FromMarkdown resolves backslash escapes and character references in it).
// Characters that would end the destination (")", ">", spaces, line breaks) or be read as
// syntax ("\\", "&", "<", "(") are escaped, so a crafted href cannot close the link and
// add Markdown of its own (e.g. a mention). Control characters are percent-encoded.
func linkDest(href string) string {
	var b strings.Builder
	b.WriteByte('<')
	for i := 0; i < len(href); i++ {
		switch ch := href[i]; {
		case ch < 0x20 || ch == 0x7f:
			fmt.Fprintf(&b, "%%%02X", ch)
		case strings.IndexByte(`\<>()&`+"`", ch) >= 0:
			b.WriteByte('\\')
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte('>')
	d := b.String()
	if strings.HasPrefix(d, "<"+assetScheme) {
		// an Asana link to "asana:..." is not an image or a mention: FromMarkdown checks the
		// destination as written, so "asana\:" keeps it a plain link
		d = "<asana\\:" + d[len("<"+assetScheme):]
	}
	if !strings.ContainsAny(href, " ") {
		// no spaces: the plain form reads better ("(" and ")" are escaped, so it stays closed)
		d = d[1 : len(d)-1]
	}
	return d
}

// codeSpan writes s as an inline code span. The backtick fence is longer than any run of
// backticks in s, so s cannot close it early; line breaks (which splitCodeLines takes out
// of <code> first) become spaces (a blank line would end the paragraph and leave the rest
// of s to be read as Markdown).
func codeSpan(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	fence := strings.Repeat("`", longestRun(s, '`')+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") ||
		(strings.HasPrefix(s, " ") && strings.HasSuffix(s, " ") && strings.TrimSpace(s) != "") {
		s = " " + s + " " // Markdown strips one space on each side
	}
	return fence + s + fence
}

// codeBlock writes s as a fenced code block, with lang (see codeLanguage) as its info
// string. The fence is longer than any run of backticks in s, so a line of "```" in s does
// not close it. Inside a blockquote every line gets the quote prefixes, so the code stays in
// the quote (#51).
func (c *converter) codeBlock(s, lang string) {
	fence := strings.Repeat("`", max(3, longestRun(s, '`')+1))
	c.write(fence + lang)
	for _, l := range strings.Split(s, "\n") {
		c.newline()
		c.write(l)
	}
	c.newline()
	c.write(fence)
}

// languageRe matches a code block's language that can be written as a fence's info string
// and read back as it is: a name such as "go", "c++", "objective-c" or "c#" (no spaces,
// backticks, backslashes or character references).
var languageRe = regexp.MustCompile(`^[A-Za-z0-9_+#.-]{1,64}$`)

// codeLanguage is a code block's language (data-language, which Asana documents for <pre>,
// #65), or "" if it is not one languageRe takes.
func codeLanguage(s string) string {
	if languageRe.MatchString(s) {
		return s
	}
	return ""
}

// longestRun is the length of the longest run of ch in s.
func longestRun(s string, ch byte) int {
	longest, n := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == ch {
			n++
			longest = max(longest, n)
		} else {
			n = 0
		}
	}
	return longest
}

func (c *converter) listItem(n *html.Node) {
	depth := len(c.lists)
	if depth == 0 {
		c.lists = append(c.lists, listState{})
		depth = 1
	}
	l := &c.lists[depth-1]
	l.n++
	if c.lineBlank(c.lineStartOf(c.b.Len())) {
		c.setPrefix()
	} else {
		c.keepTrailingSpace(blockEnds)
		c.newline()
	}
	c.write(strings.Repeat("   ", depth-1))
	switch {
	case l.ordered && l.alt:
		c.write(fmt.Sprintf("%d) ", l.n))
	case l.ordered:
		c.write(fmt.Sprintf("%d. ", l.n))
	case l.alt:
		c.write("* ")
	default:
		c.write("- ")
	}
	c.markLineStart()
	trimLeadingBreaks(n)
	ch := n.FirstChild
	if !itemHasText(n) {
		// An empty marker ("-", "1.") after a line of text would be read as a setext heading
		// underline, or as text: write a space as a character reference after it, which
		// FromMarkdown reads back as an empty item (#52). What comes before a nested list (or
		// another block) here is whitespace, line breaks or empty elements, which Markdown
		// cannot keep anyway.
		c.write("&#32;")
		for ch != nil && !(ch.Type == html.ElementNode && blockAtoms[ch.DataAtom]) {
			ch = ch.NextSibling
		}
	}
	outer := c.outOfItem
	c.outOfItem = false
	for ; ch != nil; ch = ch.NextSibling {
		c.walk(ch)
	}
	// a block in a nested item has ended the outer lists too
	c.outOfItem = outer || c.outOfItem
}

// altMarker reports whether list n is written with the other marker ("*" for "-", "1)" for
// "1."): when it comes right after a list of its kind, which written with the same marker
// would be read back as one list with it (#61). Asana's rich text documentation says nothing
// against lists next to each other, and they are kept apart as they were written.
func (c *converter) altMarker(n *html.Node) bool {
	prev := n.PrevSibling
	for prev != nil && (prev.Type == html.TextNode && asciiBlank(prev.Data) || prev.Type == html.CommentNode ||
		prev.Type == html.ElementNode && prev.DataAtom == atom.Br) { // (a <br> between lists goes)
		prev = prev.PrevSibling
	}
	alt := prev != nil && prev.Type == html.ElementNode && prev.DataAtom == n.DataAtom && !c.altLists[prev]
	if alt {
		if c.altLists == nil {
			c.altLists = map[*html.Node]bool{}
		}
		c.altLists[n] = true
	}
	return alt
}

// demoteBlocksInItems makes a quote, code, a heading or a rule in a list item (which Asana's
// rich text does not take there, and so does not send) the text FromMarkdown sends for them
// there (#60): "> " lines (a list in the quote as "- " lines), code of each line, "# h",
// "---" (#59). The list stays as it is; written as blocks they would end it, and the items
// after them would be text. A quote holding more (a paragraph, say) is left as it is.
func demoteBlocksInItems(n *html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		demoteBlocksInItems(ch)
	}
	if n.Type != html.ElementNode || n.DataAtom != atom.Li {
		return
	}
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		if isList(ch) {
			ch = next // a nested list is what an item takes (a list in a quote in it is text)
			continue
		}
		if inline, ok := demotedBlock(ch); ok {
			if hasContentBefore(ch) && len(inline) > 0 {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: "\n"}, ch)
			}
			for _, s := range inline {
				n.InsertBefore(s, ch)
			}
			if hasContentAfter(ch) && len(inline) > 0 {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: "\n"}, ch)
			}
			n.RemoveChild(ch)
		}
		ch = next
	}
}

// demotedBlock returns block n as inline nodes (see demoteBlocksInItems), or false if n is
// not such a block.
func demotedBlock(n *html.Node) ([]*html.Node, bool) {
	if n.Type != html.ElementNode {
		return nil, false
	}
	text := func(s string) *html.Node { return &html.Node{Type: html.TextNode, Data: s} }
	switch n.DataAtom {
	case atom.Hr:
		return []*html.Node{text("---")}, true
	case atom.Pre:
		var out []*html.Node
		for i, l := range strings.Split(strings.Trim(textOf(n), "\n"), "\n") {
			if i > 0 {
				out = append(out, text("\n"))
			}
			if l != "" {
				code := &html.Node{Type: html.ElementNode, Data: "code", DataAtom: atom.Code}
				code.AppendChild(text(l))
				out = append(out, code)
			}
		}
		return out, true
	case atom.H1, atom.H2, atom.H3:
		out := []*html.Node{text(strings.Repeat("#", headingLevel(n.DataAtom)))}
		if asciiBlank(textOf(n)) && !hasAsanaRef(n) {
			return out, true
		}
		out[0].Data += " "
		for ch := n.FirstChild; ch != nil; ch = n.FirstChild {
			n.RemoveChild(ch)
			out = append(out, ch)
		}
		return out, true
	case atom.Ul, atom.Ol:
		if !asText(n) {
			return nil, false
		}
		return listText(n), true
	case atom.Blockquote:
		if !asText(n) {
			return nil, false // a quote holding a paragraph, say, stays a block
		}
		var out []*html.Node
		for ch := n.FirstChild; ch != nil; ch = n.FirstChild {
			n.RemoveChild(ch)
			if inner, ok := demotedBlock(ch); ok {
				if len(out) > 0 {
					out = append(out, text("\n"))
				}
				out = append(out, inner...)
				if n.FirstChild != nil {
					out = append(out, text("\n")) // what follows it starts a line
				}
				continue
			}
			out = append(out, ch)
		}
		// "> " at the start of each line
		lines := []*html.Node{text("> ")}
		for _, s := range out {
			prefixLines(s, "> ")
			lines = append(lines, s)
			if s.Type == html.ElementNode && s.DataAtom == atom.Br {
				lines = append(lines, text("> "))
			}
		}
		return lines, true
	}
	return nil, false
}

// listText is list n (in a quote in an item) as the text FromMarkdown sends for a list in a
// quote (#60): "- " or "1. " before each item, nested lists indented by the marker.
func listText(n *html.Node) []*html.Node {
	text := func(s string) *html.Node { return &html.Node{Type: html.TextNode, Data: s} }
	var out []*html.Node
	num := 0
	for li := n.FirstChild; li != nil; li = n.FirstChild {
		n.RemoveChild(li)
		if li.Type != html.ElementNode || li.DataAtom != atom.Li {
			continue // whitespace between the items
		}
		num++
		marker := "- "
		if n.DataAtom == atom.Ol {
			marker = fmt.Sprintf("%d. ", num)
		}
		if len(out) > 0 {
			out = append(out, text("\n"))
		}
		out = append(out, text(marker))
		for ch := li.FirstChild; ch != nil; ch = li.FirstChild {
			li.RemoveChild(ch)
			inner, ok := demotedBlock(ch)
			if !ok {
				out = append(out, ch)
				continue
			}
			if isList(ch) {
				for _, s := range inner {
					prefixLines(s, strings.Repeat(" ", len(marker)))
				}
				inner = append([]*html.Node{text(strings.Repeat(" ", len(marker)))}, inner...)
			}
			out = append(out, text("\n"))
			out = append(out, inner...)
		}
	}
	return out
}

// asText reports whether n, a quote or a list in an item, can be written as text (see
// demotedBlock): it holds only text, inline elements, and blocks that are written as text
// (code, headings, rules, quotes and lists like it). It is checked before anything is
// changed, so what cannot is left as it was.
func asText(n *html.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type != html.ElementNode:
		case ch.DataAtom == atom.Blockquote, ch.DataAtom == atom.Ul, ch.DataAtom == atom.Ol:
			if !asText(ch) {
				return false
			}
		case ch.DataAtom == atom.Li && (n.DataAtom == atom.Ul || n.DataAtom == atom.Ol):
			if !asText(ch) {
				return false
			}
		case ch.DataAtom == atom.Pre:
		case ch.DataAtom == atom.Hr, ch.DataAtom == atom.H1, ch.DataAtom == atom.H2, ch.DataAtom == atom.H3:
			if hasBlock(ch) {
				return false
			}
		case blockAtoms[ch.DataAtom] || hasBlock(ch):
			return false
		}
	}
	return true
}

// prefixLines puts p after each line break in the text of n (see demotedBlock).
func prefixLines(n *html.Node, p string) {
	if n.Type == html.TextNode {
		n.Data = strings.ReplaceAll(n.Data, "\n", "\n"+p)
		return
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		prefixLines(ch, p)
		if ch.Type == html.ElementNode && ch.DataAtom == atom.Br {
			n.InsertBefore(&html.Node{Type: html.TextNode, Data: p}, ch.NextSibling)
		}
	}
}

// hasContentBefore and hasContentAfter report whether a sibling before (after) n has
// something to write.
func hasContentBefore(n *html.Node) bool {
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if inlineContent(s) || s.Type == html.ElementNode && blockAtoms[s.DataAtom] {
			return true
		}
	}
	return false
}

func hasContentAfter(n *html.Node) bool {
	for s := n.NextSibling; s != nil; s = s.NextSibling {
		if inlineContent(s) || s.Type == html.ElementNode && blockAtoms[s.DataAtom] {
			return true
		}
	}
	return false
}

// moveTextAfterNestedLists moves text that comes after a nested list in an item into the
// list's last item, as a new line of it (#59): editable Markdown cannot write it where it is
// (Markdown reads a line after a nested list as its last item going on), and FromMarkdown
// sends it there too (see itemBlocks). Line breaks where the two meet go: a blank line there
// would end the list. What Asana's rich text does not take in an item (a quote, code, a
// rule) is left where it is, and goes after the list as it always did.
func moveTextAfterNestedLists(n *html.Node) {
	if n.Type == html.ElementNode && n.DataAtom == atom.Li {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if !isList(ch) {
				continue
			}
			var tail []*html.Node
			content := false
			for s := ch.NextSibling; s != nil && !isList(s) && !(s.Type == html.ElementNode && blockAtoms[s.DataAtom]); s = s.NextSibling {
				tail = append(tail, s)
				content = content || inlineContent(s)
			}
			last := ch.LastChild
			for last != nil && !(last.Type == html.ElementNode && last.DataAtom == atom.Li) {
				last = last.PrevSibling
			}
			if !content || last == nil {
				continue
			}
			trimTrailingBreaks(last)
			moved := &html.Node{Type: html.ElementNode, Data: "span", DataAtom: atom.Span}
			for _, s := range tail {
				n.RemoveChild(s)
				moved.AppendChild(s)
			}
			trimLeadingBreaks(moved)
			last.AppendChild(&html.Node{Type: html.TextNode, Data: "\n"})
			for s := moved.FirstChild; s != nil; s = moved.FirstChild {
				moved.RemoveChild(s)
				last.AppendChild(s)
			}
		}
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		moveTextAfterNestedLists(ch)
	}
}

func isList(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.DataAtom == atom.Ul || n.DataAtom == atom.Ol)
}

// trimTrailingBreaks removes line breaks (and whitespace after them) at the end of n's own
// children: <br>s, whitespace alone, and the line breaks ending its last text. Spaces before
// the first of those breaks are text and stay.
func trimTrailingBreaks(n *html.Node) {
	for ch := n.LastChild; ch != nil; ch = n.LastChild {
		switch {
		case ch.Type == html.ElementNode && ch.DataAtom == atom.Br,
			ch.Type == html.TextNode && strings.Trim(ch.Data, " \t\r\n") == "" && strings.ContainsAny(ch.Data, "\r\n"):
			n.RemoveChild(ch)
			continue
		case ch.Type == html.TextNode:
			rest := strings.TrimRight(ch.Data, " \t\r\n")
			cut := ch.Data[len(rest):]
			if i := strings.IndexAny(cut, "\r\n"); i >= 0 {
				ch.Data = rest + cut[:i]
			}
		}
		return
	}
}

// inlineContent reports whether n is inline content (not a block, not whitespace alone):
// text, or an inline element with text, an image or a mention.
func inlineContent(n *html.Node) bool {
	switch {
	case n.Type == html.TextNode:
		return !asciiBlank(n.Data)
	case n.Type != html.ElementNode || blockAtoms[n.DataAtom] || n.DataAtom == atom.Br:
		return false
	case n.DataAtom == atom.Img:
		return true
	}
	return !asciiBlank(textOf(n)) || attr(n, "data-asana-gid") != "" || hasAsanaRef(n)
}

// trimLeadingBreaks removes line breaks (and the whitespace before them) at the start of
// list item n. Markdown cannot keep them: a marker followed by a line break starts an item
// with a blank line, and the text on the next line would leave the list. Spaces after the
// last break stay (they are written as a character reference).
func trimLeadingBreaks(n *html.Node) {
	for breakBeforeContent(n) == 1 {
		removeFirstLeaf(n)
	}
}

// breakBeforeContent scans the start of n (through inline elements written as their
// children): 1 if a line break comes before any content, -1 if content comes first, 0 if n
// holds only whitespace.
func breakBeforeContent(n *html.Node) int {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == html.TextNode:
			for _, r := range ch.Data {
				switch {
				case r == '\n' || r == '\r':
					return 1
				case !asciiSpace(r):
					return -1
				}
			}
		case ch.Type != html.ElementNode:
		case ch.DataAtom == atom.Br:
			return 1
		case transparentAtoms[ch.DataAtom]:
			if r := breakBeforeContent(ch); r != 0 {
				return r
			}
		default:
			return -1
		}
	}
	return 0
}

// removeFirstLeaf removes the first piece of whitespace at the start of n: a line break, an
// empty element, or text up to and including its first newline.
func removeFirstLeaf(n *html.Node) {
	ch := n.FirstChild
	for ch != nil && ch.Type != html.TextNode && ch.Type != html.ElementNode {
		ch = ch.NextSibling
	}
	switch {
	case ch == nil:
	case ch.Type == html.TextNode:
		if i := strings.IndexAny(ch.Data, "\n\r"); i >= 0 && asciiBlank(ch.Data[:i]) {
			ch.Data = ch.Data[i+1:]
		} else {
			ch.Data = ""
		}
		if ch.Data == "" {
			n.RemoveChild(ch)
		}
	case transparentAtoms[ch.DataAtom] && breakBeforeContent(ch) != 0:
		removeFirstLeaf(ch)
	default: // <br>, or an element holding only whitespace
		n.RemoveChild(ch)
	}
}

// itemHasText reports whether list item n has something to write on its first line: text,
// an image or a mention before its first nested list or other block.
func itemHasText(n *html.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == html.TextNode:
			if !asciiBlank(ch.Data) {
				return true
			}
		case ch.Type != html.ElementNode:
		case blockAtoms[ch.DataAtom]:
			return false
		case ch.DataAtom == atom.Img || attr(ch, "data-asana-gid") != "" ||
			!asciiBlank(textOf(ch)) || hasAsanaRef(ch):
			return true
		}
	}
	return false
}

// headingLine writes heading n as an ATX heading: "#"s, then its text with marks, links,
// mentions, code and images, as in a paragraph, on one line (#64). An empty heading is its
// "#"s alone, which Markdown reads as an empty heading ("# " would be the text "#" once
// keepTrailingSpace kept its space). "#"s at the end of the text are escaped, or Markdown
// would read them as a closing sequence and drop them. A heading holding blocks (which
// Asana does not send) is its text alone, as before.
func (c *converter) headingLine(n *html.Node) {
	marker := strings.Repeat("#", headingLevel(n.DataAtom))
	if hasBlock(n) {
		c.write(marker + " " + escape(strings.TrimSpace(headingBreaks.Replace(textOf(n))), false))
		return
	}
	start := c.b.Len()
	tokens := len(c.tokens)
	c.heading++
	c.children(n)
	c.heading--
	raw := string(c.b.Bytes()[start:])
	body := strings.Trim(raw, " \t")
	c.b.Truncate(start)
	if body == "" {
		c.tokens = c.tokens[:tokens]
		c.write(marker)
		return
	}
	// the body moves: after the marker, without the spaces it started with
	shift := len(marker) + 1 - (len(raw) - len(strings.TrimLeft(raw, " \t")))
	for i := tokens; i < len(c.tokens); i++ {
		c.tokens[i].pos += shift
	}
	if run := len(body) - len(strings.TrimRight(body, "#")); run > 0 {
		if rest := body[:len(body)-run]; rest == "" || strings.HasSuffix(rest, " ") || strings.HasSuffix(rest, "\t") {
			body = rest + `\` + body[len(rest):]
		}
	}
	c.write(marker + " " + body)
}

// headingBreaks makes line breaks in a heading spaces.
var headingBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// hasBlock reports whether n holds a block element (see blockAtoms).
func hasBlock(n *html.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && blockAtoms[ch.DataAtom] || hasBlock(ch) {
			return true
		}
	}
	return false
}

// imageGID is the gid of the attachment image n shows, "" if none.
func imageGID(n *html.Node) string {
	if gid := attr(n, "data-asana-gid"); gid != "" {
		return gid
	}
	if m := assetID.FindStringSubmatch(attr(n, "src")); m != nil {
		return m[1]
	}
	return ""
}

// imageWrites reports whether image n writes anything (see image), and if so, whether on
// the line (in editable Markdown, or its alt text) rather than as a block of its own. An
// image with neither a gid nor alt text writes nothing: it is not content on the line.
func (c *converter) imageWrites(n *html.Node) (writes, inline bool) {
	switch {
	case imageGID(n) != "":
		return true, c.editable
	case attr(n, "alt") != "":
		return true, true
	}
	return false, false
}

func (c *converter) image(n *html.Node) {
	gid := imageGID(n)
	if gid == "" {
		if alt := attr(n, "alt"); alt != "" {
			c.write(tImageAlt.F(i18n.Default(), escape(alt, false)))
		}
		return
	}
	if c.editable {
		// in place, as FromMarkdown reads it back (a paragraph break would be added text)
		c.token("![", true, false)
		c.write(editableImageAlt + "](" + EditableImageDest(gid, c.imageDest))
		c.token(")", false, false)
		return
	}
	if c.heading > 0 {
		c.headingImages = append(c.headingImages, gid) // after the heading (see walk)
		return
	}
	c.block()
	c.write(ImageToken(gid))
	c.block()
}

// hasAsanaRef reports whether n contains a mention or an image (which have no text when
// FromMarkdown wrote them).
func hasAsanaRef(n *html.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && attr(ch, "data-asana-gid") != "" || hasAsanaRef(ch) {
			return true
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			rec(ch)
		}
	}
	rec(n)
	return b.String()
}

// headingLevel is 1 for <h1>, 2 for <h2> and 3 for <h3>. (Atoms are not consecutive, so
// the level cannot be computed from the atom values.)
func headingLevel(a atom.Atom) int {
	switch a {
	case atom.H2:
		return 2
	case atom.H3:
		return 3
	}
	return 1
}

// "~" is escaped too: goldmark's strikethrough accepts a single tilde as well as "~~".
var mdSpecial = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`, "~", `\~`)

// orderedMarker matches an ordered list marker at the start of a line ("1. ", "12) ").
var orderedMarker = regexp.MustCompile(`^([0-9]{1,9})([.)])(?:[ \t]|$)`)

// escape escapes Markdown syntax in text so that it reads back as the same text. lineStart
// tells whether the text begins at the start of a line (otherwise only the lines after its
// first newline are checked for block syntax and indentation).
func escape(s string, lineStart bool) string { return escapeText(s, lineStart, false, ' ', '\n') }

// escapeText is escape. With rawIndent, indentation is written as it is (for editable
// Markdown, where FromMarkdown keeps it, see keepIndentation); otherwise its first
// character is a character reference, so any Markdown reader keeps it.
func escapeText(s string, lineStart, rawIndent bool, prev, next byte) string {
	s = escapeInline(s, prev)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if i == 0 && !lineStart {
			continue
		}
		escapeBlock := escapeBlock
		if i == len(lines)-1 && next != '\n' {
			// the line goes on in what comes next: "1." then "a" is not a list marker
			escapeBlock = func(l string) string { return strings.TrimSuffix(escapeBlockLine(l+string(next)), string(next)) }
		}
		trimmed := strings.TrimLeft(l, " \t") // indentation: spaces and tabs
		indent := l[:len(l)-len(trimmed)]
		if indent != "" && trimmed != "" {
			// Indentation would be dropped (or make a code block at the start of a paragraph).
			// Writing its first character as a character reference keeps it exactly, and the
			// line no longer starts with block syntax.
			if rawIndent {
				lines[i] = indent + escapeBlock(trimmed)
			} else {
				lines[i] = indentRef[indent[0]] + indent[1:] + trimmed
			}
			continue
		}
		if trimmed != "" {
			lines[i] = escapeBlock(trimmed)
		}
	}
	return strings.Join(lines, "\n")
}

// escapeBlock escapes block syntax at the start of a line: "#", ">", "- ", "+ ", "1. ", "1) "
// would become headings, quotes or lists, and a line of only "-" or "=" would turn the line
// above into a heading. (Lines that do not start with block syntax are returned as they are.)
func escapeBlock(line string) string { return escapeBlockLine(line) }

// escapeBlockLine is escapeBlock.
func escapeBlockLine(line string) string {
	switch {
	case strings.HasPrefix(line, "#"), strings.HasPrefix(line, ">"),
		listBullet(line, '-'), listBullet(line, '+'),
		onlyOf(line, '-'), onlyOf(line, '='):
		return `\` + line
	}
	if m := orderedMarker.FindStringSubmatchIndex(line); m != nil {
		return line[:m[4]] + `\` + line[m[4]:]
	}
	return line
}

// escapeInline escapes inline Markdown syntax in text that follows the output byte prev. A
// URL that Linkify would read holding such syntax is kept as text: the ":" after its scheme
// (or the "." after "www") is escaped too. Linkify would otherwise end the link at the first
// backslash, and link a URL cut short (#77). (A URL right after a character that can be in
// an email address is not one Linkify starts there; the "." could be in an address.)
func escapeInline(s string, prev byte) string {
	esc := func(s string) string {
		return entityLike.ReplaceAllString(mdSpecial.Replace(s), `\$0`) // "&copy;" stays as written
	}
	var b strings.Builder
	last := 0
	for _, m := range urlStart.FindAllStringIndex(s, -1) {
		before := prev
		if m[0] > 0 {
			before = s[m[0]-1]
		}
		if emailLocal(before) {
			continue
		}
		u := s[m[0] : m[0]+linkifyURL(s[m[0]:])]
		if esc(u) == u {
			continue // linked as it is
		}
		p := m[1] - 1 // the ":" of "https://", the "." of "www."
		if s[p] == '/' {
			p -= 2
		}
		b.WriteString(esc(s[last:p]) + `\`)
		last = p
	}
	b.WriteString(esc(s[last:]))
	return b.String()
}

// urlStart matches where Linkify may read a URL.
var urlStart = regexp.MustCompile(`https?://|ftp://|www\.`)

// linkifyWWW and linkifyURLRe are the URLs goldmark's Linkify (v1.8.7) reads.
var (
	linkifyWWW   = regexp.MustCompile(`^www\.[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?:[/#?][-a-zA-Z0-9@:%_\+.~#!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)
	linkifyURLRe = regexp.MustCompile(`^(?:http|https|ftp)://[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?::\d+)?(?:[/#?][-a-zA-Z0-9@:%_+.~#$!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)
)

// linkifyURL is the length of the URL at the start of s as Linkify reads it, 0 if none:
// the match, without the punctuation it leaves at the end (as goldmark's linkifyParser).
func linkifyURL(s string) int {
	m := linkifyURLRe.FindStringIndex(s)
	if m == nil {
		m = linkifyWWW.FindStringIndex(s)
	}
	if m == nil {
		return 0
	}
	line := s[:m[1]]
	opening, closing := strings.Count(line, "("), strings.Count(line, ")")
	i := m[1]
	for i > 1 {
		switch line[i-1] {
		case '?', '!', '.', ',', ':', '*', '_', '~':
			i--
			continue
		case ')':
			if closing <= opening {
				return i
			}
			closing--
			i--
			continue
		case ';':
			j := i - 2
			for j > 0 && (line[j] >= '0' && line[j] <= '9' || line[j] >= 'a' && line[j] <= 'z' || line[j] >= 'A' && line[j] <= 'Z') {
				j--
			}
			if j == i-2 || line[j] != '&' {
				return i
			}
			i = j
			continue
		}
		return i
	}
	return i
}

// entityLike matches what Markdown would read as a character reference ("&amp;", "&#32;").
var entityLike = regexp.MustCompile(`&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{0,31});`)

// indentRef writes the first indentation character as a character reference.
var indentRef = map[byte]string{' ': "&#32;", '\t': "&#9;"}

// listBullet reports whether line starts with a bullet list marker ("- ", or "-" alone).
func listBullet(line string, mark byte) bool {
	return len(line) > 0 && line[0] == mark && (len(line) == 1 || line[1] == ' ' || line[1] == '\t')
}

// onlyOf reports whether line consists of mark characters (and spaces or tabs) only.
func onlyOf(line string, mark rune) bool {
	if line == "" {
		return false
	}
	for _, r := range line {
		if r != mark && r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

// tidy makes blank lines empty and runs of them one, outside fenced code: a code block keeps
// its lines as they are (#65). (Text never starts a line with a fence: escape writes "\`".)
func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := lines[:0]
	var fence string // the fence of the open code block, "" outside one
	for _, l := range lines {
		_, rest := cutQuotePrefix(l)
		switch {
		case fence != "":
			if closesFence(rest, fence) {
				fence = ""
			}
		case openingFence(rest) != "":
			fence = openingFence(rest)
		case asciiBlank(l): // a line of "　" (U+3000) is text, not a blank line
			if len(out) > 0 && out[len(out)-1] == "" {
				continue
			}
			l = ""
		}
		out = append(out, l)
	}
	// blank lines are empty now, so trimming newlines on the left keeps the indentation of
	// the first line (editable Markdown writes it as it is)
	s = strings.Join(out, "\n")
	return strings.TrimRight(strings.TrimLeft(s, "\n"), " \t\n")
}

// FromPlain converts plain text (which may contain image tokens) to Markdown, keeping line
// breaks and escaping Markdown syntax.
func FromPlain(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return ToMarkdown("<body>" + html.EscapeString(text) + "</body>")
}

// FromPlainEditable is FromPlain for editing: indentation is written as it is (FromMarkdown
// keeps it) instead of as character references. Image tokens are kept.
func FromPlainEditable(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return ToEditableMarkdown("<body>" + html.EscapeString(text) + "</body>")
}

// EditableImageDest is the link target of an image in editable Markdown. Targets with
// spaces or brackets are written as <...> (CommonMark), otherwise they would end the link.
func EditableImageDest(gid string, imageDest func(string) string) string {
	if imageDest != nil {
		if d := imageDest(gid); d != "" {
			if strings.ContainsAny(d, " \t()<>") {
				return "<" + d + ">"
			}
			return d
		}
	}
	return assetScheme + gid
}
