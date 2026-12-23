package richtext

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

// githubMD renders Markdown as GitHub does, its raw HTML kept.
var githubMD = goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(ghtml.WithUnsafe()))

// githubVoid are the elements without an end tag.
var githubVoid = []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}

// GitHubEndShown reports whether end, the Markdown body ends with after a blank line (an
// agent's signature), is shown on GitHub as it is alone (Issue #327): what is before it
// leaves nothing open that would take it in, be it a comment ("<!--"), a code fence or an
// element such as <details>. An element closed in another's place counts as left open.
func (Converter) GitHubEndShown(body, end string) bool {
	var whole, alone bytes.Buffer
	if githubMD.Convert([]byte(body), &whole) != nil || githubMD.Convert([]byte(end), &alone) != nil {
		return false
	}
	before, ok := strings.CutSuffix(whole.String(), alone.String())
	const last = "asagao-end" // reached as an element only when nothing before it holds it
	if !ok || alone.Len() == 0 || strings.Contains(strings.ToLower(before), last) {
		return false
	}
	var open []string
	z := html.NewTokenizer(strings.NewReader(before + "<" + last + ">"))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false // (io.EOF too: last was not reached)
		case html.StartTagToken, html.SelfClosingTagToken: // (<x/> opens x all the same)
			name, _ := z.TagName()
			if string(name) == last {
				return len(open) == 0
			}
			if !slices.Contains(githubVoid, string(name)) {
				open = append(open, string(name))
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if len(open) == 0 || open[len(open)-1] != string(name) {
				return false
			}
			open = open[:len(open)-1]
		}
	}
}
