package richtext

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/termsafe"
)

// A brief's table with a reference to a control character, read as SafeHTML has it, goes
// back as Asana has it when the text around it changes; changed, it is checked.
func TestBriefBlocksOfSafeHTML(t *testing.T) {
	first := `<table class="z"><tr><td>x&#8232;y</td></tr></table>`
	second := `<table class="z"><tr><td>x&#8233;y</td></tr></table>`
	third := "<table class=\"z\"><tr><td>x&#13;\ny</td></tr></table>"
	orig := "<body>a" + first + "b" + second + "c" + third + "</body>"
	md := Converter{}.BriefMarkdown(orig)
	if !termsafe.Safe(md) || strings.Contains(md, "&#8232;") {
		t.Fatalf("md = %q", md)
	}
	out, _, err := BriefFromMarkdown(strings.Replace(md, "a", "changed", 1), orig)
	if err != nil {
		t.Fatalf("an edit beside the tables is refused: %v", err)
	}
	at := 0
	for _, want := range []string{"changed", first, second, third} {
		i := strings.Index(out[at:], want)
		if i < 0 {
			t.Fatalf("no %q (in its place) in %q", want, out)
		}
		at += i + len(want)
	}
	if _, _, err := BriefFromMarkdown(strings.Replace(md, "<td>x", "<td>z", 1), orig); err == nil {
		t.Error("a changed table went unchecked")
	}
}

// The Markdown of SafeHTML has no control characters, however the rich text writes them,
// and says the rest as the rich text does.
func TestSafeHTML(t *testing.T) {
	for in, want := range map[string]string{
		"<body>a&#27;[8mb</body>":                       "<body>a\ufffd[8mb</body>",
		"<body>a&#x202E;b&#8233;c&#x9d;d&#127</body>":   "<body>a\ufffdb\ufffdc\ufffdd\ufffd</body>",
		"<body>a&#13;\nb&#xD;c</body>":                  "<body>a\nb\nc</body>",
		"<body>&&#13;#27;</body>":                       "<body>&\n#27;</body>",
		"<body>&#\x1b27;</body>":                        "<body>\ufffd</body>",
		"<body>&lt;b&gt; &amp; &#12354; &#10;</body>":   "<body>&lt;b&gt; &amp; &#12354; &#10;</body>",
		"<body>&amp;#27;</body>":                        "<body>&amp;#27;</body>",
		`<body><a href="https://a/?b&#7;">x</a></body>`: "<body><a href=\"https://a/?b\ufffd\">x</a></body>",
	} {
		got := SafeHTML(in)
		if got != want {
			t.Errorf("SafeHTML(%q) = %q, want %q", in, got, want)
		}
		for _, md := range []string{ToMarkdown(got), ToEditableMarkdown(got), BriefToEditableMarkdown(got, nil)} {
			if !termsafe.Safe(md) {
				t.Errorf("the Markdown of %q is %q", in, md)
			}
		}
	}
	if md := ToEditableMarkdown(SafeHTML("<body><code>&amp;#27;</code></body>")); !strings.Contains(md, "&#27;") {
		t.Errorf("a reference written as text: %q", md)
	}
}
