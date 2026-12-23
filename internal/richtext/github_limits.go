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
// to do, and stops it (githubTooMuch) past the bounds below. It reads no text itself, so
// what is within them is read as without it.

const (
	// githubCells is the most cells of all the tables. One takes two characters where it is
	// written, so a table whose rows are whole, in GitHub's 65536 characters, is within it.
	githubCells = 1 << 16
	// githubDepth is the most blocks open in one another: a list is two, with its item.
	githubDepth = 64
	// githubLines is the most lines × blocks open in one another.
	githubLines = 1 << 19
	// githubSteps is the most work on the marks inside the lines (see githubMarks).
	githubSteps = 1 << 24
	// githubHTML is the most bytes of HTML.
	githubHTML = 8 << 20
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
	lines int // of the whole text
	cells int
	steps int
	// of the block whose marks are read: how many there were, and what one may cost
	marks, size int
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
	depth := len(pc.OpenedBlocks())
	if depth > githubDepth || depth*githubWorkOf(pc, reader.Source()).lines > githubLines {
		panic(githubTooMuch)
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
}

// githubMarkLimit bounds the marks ("*", "[", "<" and so on) of a block: goldmark may look,
// for each, at all those before it and at all the lines after it. It makes nothing of them.
type githubMarkLimit struct{}

// Trigger is what goldmark reads more than text from, but spaces (Linkify's).
func (githubMarkLimit) Trigger() []byte { return []byte("![]<`*_~(") }

func (githubMarkLimit) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	w := githubWorkOf(pc, block.Source())
	if w.marks == 0 {
		lines := parent.Lines()
		w.size = lines.Len()
		if n := lines.Len(); n > 0 {
			w.size += (lines.At(n-1).Stop - lines.At(0).Start) / 16
		}
	}
	w.marks++
	w.steps += w.marks + w.size
	if block.Peek() == '`' { // (a node for each line, until its end is found)
		w.steps += 32 * parent.Lines().Len()
	}
	if w.steps > githubSteps {
		panic(githubTooMuch)
	}
	return nil
}

// CloseBlock is called at the end of each block.
func (githubMarkLimit) CloseBlock(_ ast.Node, block text.Reader, pc parser.Context) {
	githubWorkOf(pc, block.Source()).marks = 0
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
