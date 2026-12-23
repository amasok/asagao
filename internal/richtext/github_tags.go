package richtext

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// goldmark and GitHub do not agree on every line that begins with what could be a tag, nor
// on where every list, table and piece of code ends (Issue #327). So a body is taken only
// when each "<" that could begin a tag or a declaration is one both read alike: a whole tag
// on one line, an autolink, or in code, in lists written plainly.

var (
	// githubTag is a tag on one line, each value quoted: read alike wherever it is.
	githubTag = regexp.MustCompile(`^<(?:/[A-Za-z][A-Za-z0-9-]* *|[A-Za-z][A-Za-z0-9-]*(?: +[A-Za-z_:][A-Za-z0-9_.:-]*(?:=(?:"[^"<>` + "`" + `[:cntrl:]]*"|'[^'<>` + "`" + `[:cntrl:]]*'))?)* */?)>`)
	// githubAutolink is <https://…> or <a@b.c>: never a tag, as no tag's name has ":" or "@".
	githubAutolink = regexp.MustCompile(`^<(?:[A-Za-z][A-Za-z0-9+.-]{1,31}:|[A-Za-z0-9.+_-]+@)[^\s<>"'` + "`" + `[:cntrl:]]*>`)
	// githubLink is what an autolink begins with.
	githubLink = regexp.MustCompile(`<[A-Za-z0-9.+_-]+[:@]`)
	// githubOdd are control characters (a lone CR ends a line for GitHub only), the byte order
	// mark (GitHub skips it at the start), runs of backquotes longer than GitHub looks for, and
	// quotes too deep to read fast.
	githubOdd = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f]|\\x{FEFF}|`{80}|~{80}|(?:> ?){100}")
	// githubURLCode is a bare URL a backquote follows: GitHub may take it into the URL.
	githubURLCode = regexp.MustCompile("(?i)(?:://|www\\.)[^\\s<`]*`")
	// githubTick is a backquote: after one that begins no code, GitHub may miss code.
	githubTick = regexp.MustCompile("`")
	// githubNote is a footnote's definition, a block goldmark does not know.
	githubNote = regexp.MustCompile(`\[\^[^\]\n]*\]:`)
	// githubMoves is what GitHub takes out of the text or reads its own way, with what is in
	// it: a footnote and mathematics.
	githubMoves = regexp.MustCompile(`\[\^|\$`)

	// githubItem is the first line of a list's item with text of its own on it.
	githubItem = regexp.MustCompile("^( *)(?:[-+*]|[0-9]{1,9}[.)]) (?:\\[[ xX]\\] )?(?:`{1,2}[^`]|\\*{1,3}[^\\s*]|[0-9]+[^0-9.)]|#[0-9]|\\[[^\\]\\n]+\\]\\(|[^\\s0-9`*+>#~<|=\\[-])")
	// githubBlocks begins a line of a list, a quote or a footnote.
	githubBlocks = regexp.MustCompile(`(?m)^[ \t]*(?:[-+*>]|[0-9]{1,9}[.)]|\[\^)`)
	// githubQuoted is a line of quotes with text right after them.
	githubQuoted = regexp.MustCompile(`^(?:> ?)+[^\s>]`)
)

// githubNames are the elements taken: those GitHub shows and both begin a block of HTML with
// alike (not <source>, <search>, <meta> or <pre>).
var githubNames = strings.Fields("a b blockquote br center code dd del details div dl dt em h1 h2 h3 h4 h5 h6 hr i img ins " +
	"kbd li ol p picture q s samp span strike strong sub summary sup table tbody td tfoot th thead tr tt ul var")

const (
	inCode    byte = 1 << iota // code GitHub reads as code too
	inAnyCode                  // the same, and the backquotes around code
	inRaw                      // raw HTML GitHub reads as HTML too
	// beforeCode is set where a line begins that code (or an autolink) follows with no blank line between: a
	// block of HTML that began there for GitHub only would take the code in.
	beforeCode
)

// githubText is a Markdown text and what goldmark says each byte of it is in.
type githubText struct {
	src   []byte
	marks []byte
	open  bool // a fence without its end, or code on two lines
	steps int  // the lines ownLine may still look at
	// blocks is where the first line of a list, a quote or a footnote begins.
	blocks int
}

// githubTagsAgree reports whether every "<" of src, Markdown, that could begin a tag or a
// declaration is one goldmark and GitHub read alike (see above), and every fence is closed.
func githubTagsAgree(src []byte) bool {
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	if githubOdd.Match(src) {
		return false
	}
	var tags []int
	for i := 0; i+1 < len(src); i++ {
		if c := src[i+1]; src[i] == '<' && (c == '/' || c == '!' || c == '?' || 'a' <= c|0x20 && c|0x20 <= 'z') {
			tags = append(tags, i)
		}
	}
	t := &githubText{src: src, marks: make([]byte, len(src)), steps: 1 << 20, blocks: len(src)}
	if m := githubBlocks.FindIndex(src); m != nil {
		t.blocks = m[0]
	}
	code := false
	for end := len(src); end > 0; {
		start := lineStart(src, end-1)
		l := src[start:end]
		if code {
			t.marks[start] |= beforeCode
		}
		code = len(trimBlank(l)) > 0 && (code || bytes.IndexByte(l, '`') >= 0 || bytes.Contains(l, []byte("~~~")) || githubLink.Match(l))
		end = start
	}
	fences := t.read()
	if len(tags) == 0 {
		return fences
	}
	if !fences || t.open || t.outside(githubURLCode, inAnyCode) || t.outside(githubTick, inAnyCode|inRaw) || t.outside(githubNote, inCode) {
		return false
	}
	pairs := false // an element that must be closed
	for _, i := range tags {
		if t.marks[i]&inCode != 0 || githubAutolink.Match(src[i:]) {
			continue
		}
		tag := githubTag.Find(src[i:])
		if tag == nil || t.marks[i]&inRaw == 0 {
			return false
		}
		name := strings.ToLower(strings.Trim(string(tag), "</>"))
		name, _, _ = strings.Cut(name, " ")
		void := slices.Contains(githubVoid, name)
		if !slices.Contains(githubNames, name) || !void && bytes.HasSuffix(tag, []byte("/>")) {
			return false
		}
		pairs = pairs || !void
	}
	return !pairs || !t.outside(githubMoves, inCode)
}

func (t *githubText) set(from, to int, v byte) {
	for i := max(from, 0); i < min(to, len(t.marks)); i++ {
		t.marks[i] |= v
	}
}

// outside reports whether something re matches begins out of what in says.
func (t *githubText) outside(re *regexp.Regexp, in byte) bool {
	return slices.ContainsFunc(re.FindAllIndex(t.src, -1), func(m []int) bool { return t.marks[m[0]]&in == 0 })
}

// read marks where the text has code and raw HTML; whether each fence has its end.
func (t *githubText) read() (closed bool) {
	closed = true
	doc := githubMD.Parser().Parse(text.NewReader(t.src))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.CodeSpan:
			t.inline(n)
			return ast.WalkSkipChildren, nil
		case *ast.CodeBlock:
			if l := n.Lines(); l.Len() > 0 {
				t.indented(l.At(0).Start, l.At(l.Len()-1).Stop)
			}
		case *ast.FencedCodeBlock:
			if l := n.Lines(); l.Len() > 0 {
				closed = t.fenced(lineStart(t.src, l.At(0).Start), l.At(l.Len()-1).Stop) && closed
			} else if n.Info != nil {
				i := n.Info.Segment.Stop
				i += len(line(t.src[i:]))
				closed = t.fenced(i, i) && closed
			} else {
				closed = false // (an empty one: goldmark does not say where it is)
			}
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				if s := n.Segments.At(i); t.rawTag(n, s.Start) {
					t.set(s.Start, s.Stop, inRaw)
				}
			}
		case *ast.HTMLBlock:
			if inBlocks(n) || n.Lines().Len() == 0 || !t.htmlBlock(n.Lines().At(0).Start, n.HTMLBlockType == ast.HTMLBlockType7) {
				break // (GitHub may end the list or the quote before it, or not)
			}
			for i := range n.Lines().Len() {
				t.set(n.Lines().At(i).Start, n.Lines().At(i).Stop, inRaw)
			}
			if n.HasClosure() {
				t.set(n.ClosureLine.Start, n.ClosureLine.Stop, inRaw)
			}
		}
		return ast.WalkContinue, nil
	})
	return closed
}

// trimBlank is b without the blanks at its ends: a line of anything else (U+3000, say) is not
// a blank line.
func trimBlank(b []byte) []byte { return bytes.Trim(b, " \t\n") }

// line is the first line of b with its line break.
func line(b []byte) []byte {
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		return b[:i+1]
	}
	return b
}

// inBlocks reports whether n is in a list, a quote or a table, which a line that begins
// with a tag may end for GitHub only.
func inBlocks(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if k := p.Kind(); k == ast.KindListItem || k == ast.KindBlockquote || k == east.KindTable {
			return true
		}
	}
	return false
}

// rawTag reports whether GitHub reads the tag at i of the text of n as one too, and not as
// the start of a block of HTML nor as code.
func (t *githubText) rawTag(n ast.Node, i int) bool {
	start := lineStart(t.src, i)
	if len(bytes.Trim(t.src[start:i], " \t>")) == 0 && (inBlocks(n) || t.marks[start]&beforeCode != 0) {
		return false
	}
	l := t.src[start:]
	return bytes.IndexByte(t.src[start:i], '\t') < 0 && (githubQuoted.Match(l) || t.ownLine(start))
}

// htmlBlock reports whether a block of HTML at i, out of any list, begins there for GitHub
// too: at the left end, and after a blank line when it is a lone tag, which begins no block
// in a paragraph, with code after it.
func (t *githubText) htmlBlock(i int, lone bool) bool {
	start := lineStart(t.src, i)
	if t.src[start] != '<' {
		return false
	}
	return !lone || t.marks[start]&beforeCode == 0 || start == 0 || len(trimBlank(t.src[lineStart(t.src, start-1):start])) == 0
}

// inline marks code span n: GitHub's too when it is on one line with its backquotes.
func (t *githubText) inline(n *ast.CodeSpan) {
	first, ok := n.FirstChild().(*ast.Text)
	last, ok2 := n.LastChild().(*ast.Text)
	if !ok || !ok2 {
		return
	}
	from, to := first.Segment.Start, last.Segment.Stop
	// (its backquotes, past the space goldmark trims)
	open := bytes.TrimRight(t.src[:from], " ")
	end := bytes.TrimLeft(t.src[to:], " ")
	if from > to || bytes.IndexByte(t.src[from:to], '\n') >= 0 || !bytes.HasSuffix(open, []byte("`")) || !bytes.HasPrefix(end, []byte("`")) {
		t.open = true
		return
	}
	t.set(len(bytes.TrimRight(open, "`")), len(t.src)-len(bytes.TrimLeft(end, "`")), inAnyCode)
	t.set(from, to, inCode)
}

// indented marks t.src[from:to], an indented code block: GitHub's too when it is one by
// spaces alone after a blank line (or at the start), with no list or quote before it.
func (t *githubText) indented(from, to int) {
	from = lineStart(t.src, from)
	if from > 0 && len(trimBlank(t.src[lineStart(t.src, from-1):from])) > 0 || from > t.blocks {
		return
	}
	for l := range bytes.Lines(t.src[from:to]) {
		if len(trimBlank(l)) > 0 && !bytes.HasPrefix(l, []byte("    ")) {
			return
		}
	}
	t.set(from, to, inCode|inAnyCode)
}

// fenced marks t.src[from:to], the lines inside a fenced code block, and its fences, and
// reports whether the last fence is there for GitHub too: indented as the first, and no line
// inside looks like it. The code is GitHub's too when the fences begin their lines or are
// with the text of a list's item.
func (t *githubText) fenced(from, to int) (closed bool) {
	if from == 0 {
		return false
	}
	start := lineStart(t.src, from-1)
	open, end := string(t.src[start:from-1]), strings.TrimSuffix(string(line(t.src[to:])), "\n")
	t.set(start, from, inAnyCode)
	t.set(to, to+len(end), inAnyCode)
	at := strings.IndexAny(open, "`~")
	if at < 0 || strings.IndexByte(open[:at], '\t') >= 0 {
		return false
	}
	mark := open[at : at+1]
	fence := open[at : len(open)-len(strings.TrimLeft(open[at:], mark))]
	// what the end has before it: the quotes of the first fence, and spaces for the rest
	before := strings.Map(func(r rune) rune {
		if r == '>' {
			return r
		}
		return ' '
	}, open[:at])
	rest, ok := strings.CutPrefix(end, before+fence)
	if !ok || strings.Trim(strings.TrimLeft(rest, mark), " ") != "" {
		return false
	}
	own := strings.Trim(open[:at], " ") == "" && t.ownLine(start) // (not in a quote, nor on a list marker's line)
	code := own
	for l := range bytes.Lines(t.src[from:to]) {
		in := bytes.TrimLeft(l, " \t>")
		if bytes.HasPrefix(in, []byte(fence)) || !own && (bytes.HasPrefix(in, []byte("```")) || bytes.HasPrefix(in, []byte("~~~"))) {
			return false // (GitHub may end it, or begin another, there)
		}
		if len(trimBlank(l)) > 0 && !bytes.HasPrefix(l, []byte(before)) && string(trimBlank(l)) != strings.TrimSpace(before) {
			if !own {
				return false // (GitHub may end the list it is in there)
			}
			code = false
		}
	}
	if code {
		t.set(from, to, inCode|inAnyCode)
	}
	return true
}

// ownLine reports whether the line at start is, for GitHub too, where its indent says: at
// the left end, or with the text of an item of a list whose first line has text, itself so,
// and nothing less indented between.
func (t *githubText) ownLine(start int) bool {
	spaces := func(at int) int {
		l := line(t.src[at:])
		return len(l) - len(bytes.TrimLeft(l, " "))
	}
	indent := spaces(start)
	for at := start; indent > 0; {
		if at == 0 || t.steps == 0 {
			return false
		}
		t.steps--
		at = lineStart(t.src, at-1)
		l := line(t.src[at:])
		n := spaces(at)
		if len(trimBlank(l)) == 0 {
			continue
		}
		if l[n] == '\t' {
			return false
		}
		if n >= indent {
			continue
		}
		if !githubItem.Match(l) || n+bytes.IndexByte(l[n:], ' ')+1 != indent || !t.beginsItem(at, n) {
			return false
		}
		indent = n
	}
	return true
}

// beginsItem reports whether the item's line at start, indented by n, begins one whatever is
// before it: a number but 1 does not when it follows a paragraph's text.
func (t *githubText) beginsItem(start, n int) bool {
	l := t.src[start+n:]
	if l[0] < '0' || l[0] > '9' || l[0] == '1' && (l[1] == '.' || l[1] == ')') {
		return true
	}
	for at := start; at > 0; {
		if t.steps == 0 {
			return false
		}
		t.steps--
		at = lineStart(t.src, at-1)
		l := line(t.src[at:])
		in := len(l) - len(bytes.TrimLeft(l, " "))
		if len(trimBlank(l)) == 0 {
			return true
		}
		if in < n || in == n && (l[in] < '0' || l[in] > '9' || !githubItem.Match(l)) {
			return false
		}
	}
	return true
}
