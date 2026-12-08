package richtext

import "testing"

// Issue #213: branches of frommd.go no test went through, where a mistake loses or changes
// what the user wrote.
func TestFromMarkdown213Branches(t *testing.T) {
	for _, c := range []struct {
		name, md string
		target   Target
		html     string
	}{
		// An image that is not an attachment (no asana: gid, not a cached file) is sent as a
		// link to it, its alt text the link's: the address is not dropped.
		{"image of a URL becomes a link", "see ![the plan](https://example.com/p.png?a=1&b=2)", TaskNotes,
			`<body>see <a href="https://example.com/p.png?a=1&amp;b=2">the plan</a></body>`},
		{"image of a URL in a comment", "![x](https://example.com/x.png)", Comment,
			`<body><a href="https://example.com/x.png">x</a></body>`},
		// A mention link is not an image's gid: it stays a link, never <img>.
		{"image of a mention is a link", "![me](asana:user:123)", TaskNotes,
			`<body><a href="asana:user:123">me</a></body>`},
		// Inline HTML is the user's text: escaped, never markup.
		{"inline raw HTML escaped", `a <b onclick="x()">b</b> c`, TaskNotes,
			`<body>a &lt;b onclick=&#34;x()&#34;&gt;b&lt;/b&gt; c</body>`},
		// Bold over a blank line in a quote's list (written as text) keeps its delimiters:
		// as <strong> the blank line would end the paragraph and the mark not read back.
		{"bold over a blank line written as text", "> - **a\n>   \\\n>   b**", TaskNotes,
			"<body><blockquote>- **a\n\nb**</blockquote></body>"},
		// The same in a list item (not text) is a real <strong>.
		{"bold over a blank line in an item", "- **a\n  \\\n  b**", TaskNotes,
			"<body><ul><li><strong>a\n\nb</strong></li></ul></body>"},
		// An ordered list in a quote keeps its numbers and delimiter as typed.
		{"ordered list in a quote as typed", "> 3) a\n> 4) b", TaskNotes,
			"<body><blockquote>3) a\n4) b</blockquote></body>"},
		// A heading where Asana takes none is a bold paragraph, its words kept.
		{"heading in a comment is bold", "Title\n===", Comment, "<body><strong>Title</strong></body>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.target.FromMarkdown(c.md); got != c.html {
				t.Errorf("FromMarkdown(%q)\n got %q\nwant %q", c.md, got, c.html)
			}
		})
	}
}
