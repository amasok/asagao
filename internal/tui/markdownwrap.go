package tui

import (
	"bytes"
	"html"
	"strings"

	glamouransi "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// glamour ends a line only at a space or a hyphen, so Japanese, which has none, is one long
// word to it: the word goes to the next line whole, and what was before it ("•", "1.", a
// word of English) stays alone on its line. So the places where a line may end in such text
// are marked with a character glamour takes for a space, one no cell wide, and the marks
// are taken out of what it drew. They go into the text of the parsed Markdown, not into the
// Markdown itself: they cannot change what is a link, emphasis or code, nor where a link
// goes.

// wrapMarks are characters that are a space to ansi.Wrap and take no cell. The first one
// the text does not have is used.
var wrapMarks = []string{"\u2028", "\u2029", "\u0085"}

// unusedIn is the first of marks that md does not have, neither as it is nor as an entity
// (&#x2028;), or "".
func unusedIn(md string, marks []string) string {
	plain := html.UnescapeString(md)
	for _, c := range marks {
		if !strings.Contains(md, c) && !strings.Contains(plain, c) {
			return c
		}
	}
	return ""
}

// newMarkdown reads one text as glamour does (GFM and definition lists), its tables within
// maxCells.
func newMarkdown() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.Linkify, extension.Strikethrough, extension.TaskList, extension.DefinitionList),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithParagraphTransformers(util.Prioritized(&tableLimit{ParagraphTransformer: extension.NewTableParagraphTransformer()}, 200)),
			parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0)),
		),
	)
}

// renderMarkdown is glamour's rendering of md (what glamour.TermRenderer does, which does
// not give the parsed Markdown), with lines that may end between two characters of Japanese.
// It draws the first limit blocks (0: all), and returns how many it drew and how many lines
// of md it left out.
func renderMarkdown(md string, style glamouransi.StyleConfig, width, limit int) (out string, blocks, rest int, err error) {
	gm := newMarkdown()
	// (set after the extensions, which add renderers of HTML to the one there is)
	gm.SetRenderer(renderer.NewRenderer(renderer.WithNodeRenderers(
		util.Prioritized(glamouransi.NewRenderer(glamouransi.Options{WordWrap: width, Styles: style}), 1000))))
	source := []byte(boundMarkers(md))
	doc := gm.Parser().Parse(text.NewReader(source))
	source = flattenNesting(doc, source, maxNesting(md, doc, width))
	blocks, rest = cutBlocks(doc, source, limit)
	amp, back := unusedIn(md, ampMarks), "&"
	if amp == "" { // (a text with every one of them: its & are not shown)
		amp, back = "\ufffd", "\ufffd"
	}
	source = decodeRefs(doc, source, amp)
	mark := unusedIn(md, wrapMarks)
	if mark != "" {
		source = markBreaks(doc, source, mark)
	}
	var b bytes.Buffer
	if err := gm.Renderer().Render(&b, source, doc); err != nil {
		return "", 0, 0, err
	}
	out = strings.ReplaceAll(b.String(), amp, back)
	if mark != "" {
		out = strings.ReplaceAll(out, mark, "")
	}
	return out, blocks, rest, nil
}

// keepWithin wraps again the lines of rendered that are wider than width, each behind what it
// starts with (spaces and bars): in a list, ansi.Wrap lets the , or . after the last word of
// a line stand one cell outside.
func keepWithin(rendered string, width int, bar string) string {
	if width < 1 {
		return rendered
	}
	var out []string
	for line := range strings.SplitSeq(rendered, "\n") {
		plain := strings.TrimRight(xansi.Strip(line), " ")
		if xansi.StringWidth(plain) <= width {
			out = append(out, line)
			continue
		}
		indent := plain[:len(plain)-len(strings.TrimLeft(plain, " "+bar))]
		for i, l := range strings.Split(lipgloss.Wrap(line, width, ""), "\n") {
			if i > 0 && strings.TrimSpace(xansi.Strip(l)) == "" { // (the spaces it was filled with)
				continue
			}
			if i > 0 {
				l = indent + l
			}
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// markBreaks puts mark into the texts of doc wherever a line may end without a space. The
// texts marked are added at the end of source, which is returned: whatever else doc says of
// source stays true. A table is left as it is (its columns are measured by their words).
func markBreaks(doc ast.Node, source []byte, mark string) []byte {
	last := "" // the character before, when the text goes on from it
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *extast.Table:
			return ast.WalkSkipChildren, nil
		case *ast.Emphasis, *extast.Strikethrough: // (nothing is drawn around them)
		case *ast.Text:
			if !entering {
				break
			}
			start := len(source)
			for rest := string(n.Segment.Value(source)); rest != ""; {
				c, _ := xansi.FirstGraphemeCluster(rest, xansi.GraphemeWidth)
				rest = rest[len(c):]
				if c != `\` && breaksBetween(last, c) { // (\: of an escape, with the one after it)
					source = append(source, mark...)
				}
				source = append(source, c...)
				last = c
			}
			n.Segment = text.NewSegment(start, len(source))
			if n.SoftLineBreak() || n.HardLineBreak() {
				last = ""
			}
		default:
			last = ""
		}
		return ast.WalkContinue, nil
	})
	return source
}
