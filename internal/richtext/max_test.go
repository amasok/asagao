package richtext

import (
	"strings"
	"testing"
)

// deepQuote is lines lines in depth quotes in one another.
func deepQuote(depth, lines int) string {
	return "<body>" + strings.Repeat("<blockquote>", depth) + strings.Repeat("a\n", lines) + "b" +
		strings.Repeat("</blockquote>", depth) + "</body>"
}

// A text that would be over the bound gives nothing, not a part of it, and one within it
// what ToEditableMarkdown gives (Issue #427).
func TestToEditableMarkdownMax(t *testing.T) {
	const table = "<table><tr><td>x</td></tr></table>"
	for name, s := range map[string]string{
		"plain":      "<body>一行目\n二行目</body>",
		"quote":      deepQuote(3, 20),
		"list":       "<body><ul><li>a<ul><li>b</li></ul></li></ul></body>",
		"marks":      "<body><strong>a</strong><em>b</em> *</body>",
		"code":       "<body><pre>a\n\n\nb</pre></body>",
		"with table": "<body>前\n" + table + "後</body>",
	} {
		for what, f := range map[string]struct {
			all string
			max func(int) (string, bool)
		}{
			"text":  {ToEditableMarkdown(s), func(n int) (string, bool) { return ToEditableMarkdownMax(s, n) }},
			"brief": {BriefToEditableMarkdown(s, nil), func(n int) (string, bool) { return BriefToEditableMarkdownMax(s, n) }},
		} {
			if md, ok := f.max(len(f.all) + 1<<10); !ok || md != f.all {
				t.Errorf("%s %s within the bound: %q, %v; want %q", name, what, md, ok, f.all)
			}
			for n := range len(f.all) {
				if md, ok := f.max(n); ok || md != "" {
					t.Errorf("%s %s of %d bytes, bound %d: %q, %v", name, what, len(f.all), n, md, ok)
				}
			}
		}
	}

	deep := deepQuote(200, 20000)
	if md, ok := ToEditableMarkdownMax(deep, 1<<20); ok || md != "" {
		t.Errorf("a deep quote of %d bytes: %d bytes, %v", len(deep), len(md), ok)
	}
	// nested too deeply to be read: not the HTML, which would be written back as text
	for what, f := range map[string]func(string, int) (string, bool){"text": ToEditableMarkdownMax, "brief": BriefToEditableMarkdownMax} {
		if md, ok := f(deepQuote(600, 1), 1<<20); ok || md != "" {
			t.Errorf("%s in 600 quotes: %.40q, %v", what, md, ok)
		}
	}
	if md, ok := ToEditableMarkdownMax("", 0); !ok || md != "" {
		t.Errorf("empty: %q, %v", md, ok)
	}
}
