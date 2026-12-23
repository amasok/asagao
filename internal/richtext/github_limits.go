package richtext

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// What goldmark makes of a short Markdown text can be far larger than it (a table's short
// rows are filled with cells to its columns), and some of what it reads takes the square of
// its length. githubLimits is an extension that counts, as goldmark reads, what it is about
// to do, and stops it (githubTooMuch) past the bounds below. It makes nothing of the text
// itself, so what is within them is read as without it.

const (
	// githubDepth is the most blocks open in one another: a list is two, with its item.
	githubDepth = 64
	// githubSteps is the most work on the marks inside the lines (see githubMarkLimit).
	githubSteps = 1 << 24
	// githubMemory is the most bytes one parse may take for what grows past the text, all
	// together, by the sizes below (as measured). The check parses twice.
	githubMemory = 48 << 20
	// githubHTML is the most bytes of HTML (making it takes some ten times as much).
	githubHTML = 4 << 20

	// githubCells is the most cells of all the tables. One takes two characters where it is
	// written, so a table whose rows are whole, in GitHub's 65536 characters, is within it.
	githubCells = 1 << 16

	githubCellSize = 250 // a table's cell
	githubLineSize = 128 // a line, for each block open at it
	githubCodeSize = 160 // a line a backquote's end is looked for in

	// githubLabel is the most bytes (999 and the brackets) of a link's label that is looked
	// up: its case is folded, which takes githubLabelSize for each byte.
	githubLabel     = 1001
	githubLabelSize = 12
)

// githubTooMuch is what goldmark is stopped with (a panic: its parser returns no errors).
// GitHubEndShown recovers from it.
const githubTooMuch = "richtext: too much for GitHub's check"

type githubLimits struct{}

func (githubLimits) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions( // (each ahead of goldmark's own)
		parser.WithBlockParsers(util.Prioritized(githubBlockLimit{}, 0)),
		parser.WithParagraphTransformers(util.Prioritized(githubTableLimit{}, 0)),
		parser.WithInlineParsers(util.Prioritized(githubMarkLimit{}, 0)))
}

// githubWork is what one parse did so far.
type githubWork struct {
	lines  int // of the whole text
	depth  int // the most blocks open in one another
	cells  int
	steps  int
	memory int
	// of the block whose marks are read: how many there were, what one may cost, and where
	// each "[" without its "]" ends
	marks, size int
	labels      []int
}

// take counts n bytes more.
func (w *githubWork) take(n int) {
	if w.memory += n; w.memory > githubMemory {
		panic(githubTooMuch)
	}
}

var githubWorkKey = parser.NewContextKey()

func githubWorkOf(pc parser.Context, source []byte) *githubWork {
	return pc.ComputeIfAbsent(githubWorkKey, func() any {
		return &githubWork{lines: bytes.Count(source, []byte("\n")) + 1}
	}).(*githubWork)
}

// githubBlockLimit bounds how deep lists and quotes go. It opens no block.
type githubBlockLimit struct{ parser.BlockParser }

// Trigger is what begins a list or a quote.
func (githubBlockLimit) Trigger() []byte { return []byte("-+*0123456789>") }

func (githubBlockLimit) CanInterruptParagraph() bool { return true }

func (githubBlockLimit) CanAcceptIndentedLine() bool { return true }

func (githubBlockLimit) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	w, depth := githubWorkOf(pc, reader.Source()), len(pc.OpenedBlocks())
	if depth > githubDepth {
		panic(githubTooMuch)
	}
	if depth > w.depth { // (taken as if every line were as deep)
		w.take((depth - w.depth) * w.lines * githubLineSize)
		w.depth = depth
	}
	return nil, parser.NoChildren
}

// githubTableLimit bounds the cells of the tables, before goldmark makes them.
type githubTableLimit struct{}

func (githubTableLimit) Transform(node *ast.Paragraph, reader text.Reader, pc parser.Context) {
	w, lines, most := githubWorkOf(pc, reader.Source()), node.Lines(), 0
	for i := 1; i < lines.Len(); i++ {
		at := lines.At(i)
		l := at.Value(reader.Source())
		if len(bytes.Trim(l, "|-: \t\r\n\v\f")) == 0 { // may be the line under a table's header
			most = max(most, (bytes.Count(l, []byte("|"))+1)*(lines.Len()-i+1))
		}
	}
	if w.cells += most; w.cells > githubCells {
		panic(githubTooMuch)
	}
	w.take(most * githubCellSize)
}

// githubMarkLimit bounds the marks ("*", "[", "<" and so on) of a block: goldmark may look,
// for each, at all those before it and at all the lines after it. It makes nothing of them.
type githubMarkLimit struct{}

// Trigger is what goldmark reads more than text from, but spaces (Linkify's).
func (githubMarkLimit) Trigger() []byte { return []byte("![]<`*_~(") }

func (githubMarkLimit) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	w, lines := githubWorkOf(pc, block.Source()), parent.Lines()
	if w.marks == 0 {
		w.size = lines.Len()
		if n := lines.Len(); n > 0 {
			w.size += (lines.At(n-1).Stop - lines.At(0).Start) / 16
		}
	}
	w.marks++
	if w.steps += w.marks + w.size; w.steps > githubSteps {
		panic(githubTooMuch)
	}
	l, at := block.PeekLine()
	switch {
	case l[0] == '`': // a node for each line, until its end is found
		w.take(lines.Len() * githubCodeSize)
	case l[0] == '[', bytes.HasPrefix(l, []byte("![")): // (goldmark reads "![" as one)
		w.labels = append(w.labels, at.Start)
	case l[0] == ']' && len(w.labels) > 0: // the text since its "[" is copied
		last := len(w.labels) - 1
		n := at.Start - w.labels[last]
		if n <= githubLabel {
			n *= githubLabelSize
		}
		w.take(n)
		w.labels = w.labels[:last]
	}
	return nil
}

// CloseBlock is called at the end of each block.
func (githubMarkLimit) CloseBlock(_ ast.Node, block text.Reader, pc parser.Context) {
	w := githubWorkOf(pc, block.Source())
	w.marks, w.labels = 0, w.labels[:0]
}

// githubOutput is the HTML goldmark writes: a link's definition is written again for each
// link to it.
type githubOutput struct{ bytes.Buffer }

func (o *githubOutput) Write(b []byte) (int, error) {
	if o.Len()+len(b) > githubHTML {
		panic(githubTooMuch)
	}
	return o.Buffer.Write(b)
}
