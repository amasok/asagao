package richtext

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// goldmark and GitHub do not agree on every line that begins with what could be a tag, nor
// on where every piece of code ends (Issue #327). So a body is taken only when each "<"
// that could begin a tag or a declaration is one both read alike: a whole tag on one line,
// an autolink, or in code whose ends are plain.

var (
	// githubTag is a tag on one line, each value quoted: read alike wherever it is.
	githubTag = regexp.MustCompile(`^<(?:/[A-Za-z][A-Za-z0-9-]* *|[A-Za-z][A-Za-z0-9-]*(?: +[A-Za-z_:][A-Za-z0-9_.:-]*(?:=(?:"[^"<>` + "`" + `[:cntrl:]]*"|'[^'<>` + "`" + `[:cntrl:]]*'))?)* */?)>`)
	// githubAutolink is <https://…> or <a@b.c>: never a tag, as no tag's name has ":" or "@".
	githubAutolink = regexp.MustCompile(`^<(?:[A-Za-z][A-Za-z0-9+.-]{1,31}:|[A-Za-z0-9.+_-]+@)[^\s<>"'` + "`" + `[:cntrl:]]*>`)
	// githubOdd are control characters (a lone CR ends a line for GitHub only) and runs of
	// backquotes longer than GitHub looks for.
	githubOdd = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f]|`{80}|~{80}")
	// githubURLCode is a bare URL a backquote follows: GitHub may take it into the URL.
	githubURLCode = regexp.MustCompile("(?i)(?:://|www\\.)[^\\s<`]*`")
	// githubMoves is what GitHub takes out of the text or reads its own way, with what is in
	// it: a footnote and mathematics.
	githubMoves = regexp.MustCompile(`\[\^|\$`)
)

// githubMarks says of each byte of a Markdown text what it is in for goldmark.
type githubMarks []byte

const (
	inCode    = 1 << iota // code whose ends GitHub sees too
	inAnyCode             // code, whatever its ends
	inRaw                 // raw HTML GitHub sees too
)

func (m githubMarks) set(from, to int, v byte) {
	for i := max(from, 0); i < min(to, len(m)); i++ {
		m[i] |= v
	}
}

// githubTagsAgree reports whether every "<" of src, Markdown, that could begin a tag or a
// declaration is one goldmark and GitHub read alike (see above).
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
	if len(tags) == 0 {
		return true
	}
	marks := markGitHub(src)
	outside := func(re *regexp.Regexp, code byte) bool {
		return slices.ContainsFunc(re.FindAllIndex(src, -1), func(m []int) bool { return marks[m[0]]&code == 0 })
	}
	if outside(githubURLCode, inAnyCode) {
		return false
	}
	pairs := false // an element that must be closed
	for _, i := range tags {
		if marks[i]&inCode != 0 || githubAutolink.Match(src[i:]) {
			continue
		}
		tag := githubTag.Find(src[i:])
		if tag == nil || marks[i]&inRaw == 0 {
			return false
		}
		name := strings.ToLower(strings.Trim(string(tag), "</>"))
		name, _, _ = strings.Cut(name, " ")
		pairs = pairs || !slices.Contains(githubVoid, name)
	}
	return !pairs || !outside(githubMoves, inCode)
}

// markGitHub is where src has code and raw HTML.
func markGitHub(src []byte) githubMarks {
	marks := make(githubMarks, len(src))
	code := func(from, to int, plain bool) {
		marks.set(from, to, inAnyCode)
		if plain {
			marks.set(from, to, inCode)
		}
	}
	doc := githubMD.Parser().Parse(text.NewReader(src))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.CodeSpan:
			first, ok := n.FirstChild().(*ast.Text)
			last, ok2 := n.LastChild().(*ast.Text)
			if ok && ok2 {
				code(first.Segment.Start, last.Segment.Stop, inlineCode(src, first.Segment.Start, last.Segment.Stop))
			}
			return ast.WalkSkipChildren, nil
		case *ast.CodeBlock:
			if l := n.Lines(); l.Len() > 0 {
				from, to := l.At(0).Start, l.At(l.Len()-1).Stop
				code(from, to, indentedCode(src, from, to))
			}
		case *ast.FencedCodeBlock:
			if l := n.Lines(); l.Len() > 0 {
				from, to := l.At(0).Start, l.At(l.Len()-1).Stop
				code(from, to, fencedCode(src, from, to))
			}
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				if s := n.Segments.At(i); !lazyTag(src, n, s.Start) {
					marks.set(s.Start, s.Stop, inRaw)
				}
			}
		case *ast.HTMLBlock:
			for i := range n.Lines().Len() {
				marks.set(n.Lines().At(i).Start, n.Lines().At(i).Stop, inRaw)
			}
			if n.HasClosure() {
				marks.set(n.ClosureLine.Start, n.ClosureLine.Stop, inRaw)
			}
		}
		return ast.WalkContinue, nil
	})
	return marks
}

// lazyTag reports whether the tag at i, in the text of a list or a quote, begins its line:
// GitHub may end the list there and begin a block of HTML.
func lazyTag(src []byte, n ast.Node, i int) bool {
	if len(bytes.Trim(src[lineStart(src, i):i], " \t>")) > 0 {
		return false
	}
	for p := n.Parent(); p != nil; p = p.Parent() {
		if k := p.Kind(); k == ast.KindListItem || k == ast.KindBlockquote {
			return true
		}
	}
	return false
}

// inlineCode reports whether src[from:to], the inside of a code span, is on one line with
// its backquotes: a line after the first could begin a block.
func inlineCode(src []byte, from, to int) bool {
	before := bytes.TrimRight(src[:from], " ")
	after := bytes.TrimLeft(src[to:], " ")
	return from <= to && !bytes.ContainsRune(src[from:to], '\n') && bytes.HasSuffix(before, []byte("`")) && bytes.HasPrefix(after, []byte("`"))
}

// indentedCode reports whether src[from:to], an indented code block, is one by spaces alone
// after a blank line (or at the start), out of any list or quote.
func indentedCode(src []byte, from, to int) bool {
	from = lineStart(src, from)
	if from > 0 && len(bytes.TrimSpace(src[lineStart(src, from-1):from])) > 0 {
		return false
	}
	for l := range bytes.Lines(src[from:to]) {
		if len(bytes.TrimSpace(l)) > 0 && !bytes.HasPrefix(l, []byte("    ")) {
			return false
		}
	}
	return true
}

// fencedCode reports whether src[from:to], the inside of a fenced code block, ends where
// goldmark says for GitHub too: the fences are indented by the same spaces alone, and no
// line inside looks like the end.
func fencedCode(src []byte, from, to int) bool {
	from = lineStart(src, from)
	if from == 0 {
		return false
	}
	open := string(src[lineStart(src, from-1) : from-1])
	fence := strings.TrimLeft(open, " ")
	indent := open[:len(open)-len(fence)]
	if fence == "" || fence[0] != '`' && fence[0] != '~' {
		return false // (in a quote, or on the line of a list's marker)
	}
	mark := fence[:1]
	fence = fence[:len(fence)-len(strings.TrimLeft(fence, mark))]
	for l := range strings.Lines(string(src[from:to])) {
		if strings.HasPrefix(strings.TrimLeft(l, " \t>"), fence) || strings.TrimSpace(l) != "" && !strings.HasPrefix(l, indent) {
			return false
		}
	}
	end, _, _ := strings.Cut(string(src[to:]), "\n")
	end, ok := strings.CutPrefix(end, indent+fence)
	return ok && strings.Trim(strings.TrimLeft(end, mark), " ") == ""
}
