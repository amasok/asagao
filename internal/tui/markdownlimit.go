package tui

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Markdown is drawn while the screen waits, and what takes the time is how many blocks there
// are, not how long they are: 64 KB of prose is fast, 64 KB of one-letter items took seconds.
// So a text is drawn up to a number of blocks, and a line under it says how much is left and
// where all of it is. What somebody approves or edits is never cut.

// Blocks are counted as blockCost does. 1000 take some 0.1 s in a pane 100 wide.
const (
	maxTextBlocks   = 2000 // of one text
	maxScreenBlocks = 6000 // of the texts of one screen, such as the comments of a task
	minTextBlocks   = 50   // of a text when the others of the screen took all there is
)

// blockBudget is what the texts of one screen may still draw.
type blockBudget struct{ left int }

func newBlockBudget() *blockBudget { return &blockBudget{left: maxScreenBlocks} }

// markdown is md drawn with what is left of the budget, which it takes from.
func (b *blockBudget) markdown(m *Model, md string, width int, command string) string {
	d := m.drawMarkdown(md, width, min(maxTextBlocks, max(minTextBlocks, b.left)))
	b.left -= d.blocks
	return m.withRest(d, width, command)
}

// markdown renders Markdown to styled text that fits width (cached). Of a very long text it
// draws the start, and says under it how much is left and, when command is given, that it
// shows all of it in a shell.
func (m *Model) markdown(md string, width int, command ...string) string {
	return m.withRest(m.drawMarkdown(md, width, maxTextBlocks), width, strings.Join(command, " "))
}

// markdownWhole is markdown for a text that is looked at to accept it: nothing is left out.
// Only for texts that are short by their own limit.
func (m *Model) markdownWhole(md string, width int) string {
	return m.drawMarkdown(md, width, 0).out
}

// withRest is d with the line that says what it leaves out.
func (m *Model) withRest(d drawnMarkdown, width int, command string) string {
	if d.rest == 0 {
		return d.out
	}
	note := tMarkdownRest.N(m.lang, d.rest, d.rest)
	if command != "" {
		note += tMarkdownRestShown.F(m.lang, command)
	}
	out := d.out
	for _, l := range wrapLines(note, max(1, width)) {
		out += "\n" + m.st.today.Render(strings.TrimRight(l, " "))
	}
	return out
}

// blockCost is how much of the limit block n takes, without what is in it and the lines of
// one of code or HTML.
func blockCost(n ast.Node) int {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.Heading, *ast.ThematicBreak:
		return 2 // (with the empty line under it)
	case *extast.DefinitionDescription:
		return 2
	case *extast.TableHeader, *extast.TableRow:
		return 1 + n.ChildCount()/16
	}
	return 1
}

// maxLineMarkers is how many markers of quotes and lists in a row may start a line.
const maxLineMarkers = 2000

// lineMarker is one of them.
var lineMarker = regexp.MustCompile(`^[ \t]*(?:>|(?:[-+*]|[0-9]{1,9}[.)])(?:[ \t]|$))`)

// boundMarkers makes text of the markers of a line past the first maxLineMarkers: each is a
// quote or a list in the one before, and parsing them takes the square of their number. (Far
// fewer are drawn as ones: maxNesting.)
func boundMarkers(md string) string {
	if len(md) <= maxLineMarkers {
		return md
	}
	var b strings.Builder
	for line := range strings.Lines(md) {
		rest := line
		for n := 0; len(line) > maxLineMarkers; n++ {
			m := lineMarker.FindString(rest)
			if m == "" {
				break
			}
			if n == maxLineMarkers {
				b.WriteString(line[:len(line)-len(rest)] + "\u200b") // (no marker follows a letter)
				line = rest
				break
			}
			rest = rest[len(m):]
		}
		b.WriteString(line)
	}
	return b.String()
}

// cutBlocks takes out of doc what is past the first limit blocks (0: no limit), and returns
// how many blocks stay and how many lines of the text went.
func cutBlocks(doc ast.Node, limit int) (blocks, rest int) {
	left := limit
	// (glamour lays out what is in a quote or a list again for each one around it)
	var walk func(n ast.Node, depth int)
	walk = func(n ast.Node, depth int) {
		if k := n.Kind(); k == ast.KindBlockquote || k == ast.KindList {
			depth++
		}
		times := 1 + depth/2
		for ch := n.FirstChild(); ch != nil && ch.Type() == ast.TypeBlock; {
			next := ch.NextSibling()
			if limit > 0 && left <= 0 {
				rest += linesIn(ch)
				n.RemoveChild(n, ch)
				ch = next
				continue
			}
			left -= blockCost(ch) * times
			switch ch.Kind() {
			case ast.KindCodeBlock, ast.KindFencedCodeBlock, ast.KindHTMLBlock:
				have := ch.Lines().Len()
				if keep := max(1, left/times); limit > 0 && have > keep {
					rest += have - keep
					ch.SetLines(firstSegments(ch.Lines(), keep))
					if h, ok := ch.(*ast.HTMLBlock); ok && h.HasClosure() {
						h.ClosureLine = text.NewSegment(-1, -1)
						rest++
					}
					have = keep
				}
				left -= have * times
			case extast.KindTableHeader, extast.KindTableRow: // (a row is drawn whole)
			default:
				if had := ch.HasChildren(); had {
					walk(ch, depth)
					if !ch.HasChildren() { // (no marker of an item whose text went)
						n.RemoveChild(n, ch)
					}
				}
			}
			ch = next
		}
	}
	walk(doc, 0)
	return limit - left, rest
}

// firstSegments are the first n of lines.
func firstSegments(lines *text.Segments, n int) *text.Segments {
	first := text.NewSegments()
	first.AppendAll(lines.Sliced(0, n))
	return first
}

// linesIn is how many lines of the text block n is.
func linesIn(n ast.Node) int {
	if n.Kind() == extast.KindTableHeader || n.Kind() == extast.KindTableRow {
		return 1
	}
	if c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock {
		lines := 0
		for ; c != nil; c = c.NextSibling() {
			lines += linesIn(c)
		}
		return lines
	}
	return max(1, n.Lines().Len())
}

// drawnKeep is how many bytes of drawn Markdown a generation of the cache holds: more than
// one screen can have, so that drawing it again draws nothing anew.
const drawnKeep = 32 << 20

// drawnMarkdown is Markdown as it was drawn.
type drawnMarkdown struct {
	out    string
	blocks int // drawn
	rest   int // lines of the text left out
}

// drawnCache keeps drawn Markdown in two generations: when the new one is full, the one
// before is dropped, and what is still shown goes on to the next.
type drawnCache struct {
	now, before map[mdKey]drawnMarkdown
	size        int // bytes of now
}

func (c *drawnCache) get(key mdKey) (drawnMarkdown, bool) {
	// (a text drawn whole is the same under every limit it is within)
	whole := key
	whole.limit = 0
	if d, ok := c.find(whole); ok && (key.limit == 0 || d.blocks <= key.limit) {
		return d, true
	}
	if key.limit == 0 {
		return drawnMarkdown{}, false
	}
	return c.find(key)
}

func (c *drawnCache) find(key mdKey) (drawnMarkdown, bool) {
	if d, ok := c.now[key]; ok {
		return d, true
	}
	d, ok := c.before[key]
	if ok {
		c.put(key, d)
	}
	return d, ok
}

func (c *drawnCache) put(key mdKey, d drawnMarkdown) {
	if d.rest == 0 {
		key.limit = 0
	}
	if c.now == nil || c.size > drawnKeep {
		c.now, c.before, c.size = map[mdKey]drawnMarkdown{}, c.now, 0
	}
	c.now[key] = d
	c.size += len(key.text) + len(d.out)
}
