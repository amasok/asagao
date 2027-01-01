package termsafe

import (
	"fmt"
	"html"
	"testing"
)

// Every character, in every form of a reference, is kept or replaced as String keeps or
// drops what it stands for.
func TestRefsEveryCharacter(t *testing.T) {
	for _, form := range []string{"&#%d;", "&#%d", "&#x%x;", "&#X%X;", "&#x%x", "&#00%d;", "&#x000%x;"} {
		for r := range rune(0x110000) {
			if r > 0x3000 && r < 0xdff00 || r > 0xe0200 {
				continue
			}
			ref := fmt.Sprintf(form, r)
			got := Refs(ref)
			if Safe(html.UnescapeString(ref)) {
				if got != ref {
					t.Fatalf("Refs(%q) = %q", ref, got)
				}
			} else if got != "\ufffd" {
				t.Fatalf("Refs(%q) = %q", ref, got)
			}
		}
	}
}

func TestRefs(t *testing.T) {
	for in, want := range map[string]string{
		"":                                "",
		"a & b &amp; &lt; &Tab;&NewLine;": "a & b &amp; &lt; &Tab;&NewLine;",
		"&#27;&#27":                       "\ufffd\ufffd",
		"&&#27;#27;":                      "&\ufffd#27;",
		"&amp;#27;":                       "&amp;#27;",
		"&#4294967323;":                   "\ufffd", // (more than 32 bits, which the decoder wraps)
		"&# 27; &#x; &;":                  "&# 27; &#x; &;",
	} {
		if got := Refs(in); got != want {
			t.Errorf("Refs(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Replace("a\x1b\u202eb\n\xff"); got != "a\ufffd\ufffdb\n\ufffd" {
		t.Errorf("Replace = %q", got)
	}
}
