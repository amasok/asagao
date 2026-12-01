package tui

import (
	"regexp"
	"strings"
	"testing"
)

// #113 attacks: whatever glamour writes for Markdown (tables, images, autolinks, wrapped
// links), no OSC 8 link to anything but a web page or an e-mail address is left.
var anyOSC8 = regexp.MustCompile("\x1b\\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

func TestMarkdownLinksAttackNoOtherSchemeClickable(t *testing.T) {
	for name, md := range map[string]string{
		"table":        "| a | b |\n|---|---|\n| [x](file:///Applications/Calculator.app) | [y](vscode://file/etc/passwd) |\n",
		"image":        "![alt](file:///etc/passwd)\n\n![](x-man-page://ls)",
		"autolink":     "<file:///etc/passwd> <ssh://host> <FILE:///etc>",
		"bare":         "see file:///etc/passwd and x-man-page://ls now",
		"wrapped":      "[" + strings.Repeat("長い文字 ", 30) + "](file:///Applications/Calculator.app) です",
		"wrapped-url":  "[a](file:///" + strings.Repeat("very/long/path/", 20) + "x)",
		"nested":       "**[bold](vscode://x)** _[it](ssh://y)_ `[code](file:///z)`",
		"list":         "- [a](file:///a)\n- [b](https:///nohost)\n  - [c](https:relative)",
		"ref":          "[r][1]\n\n[1]: file:///etc/passwd",
		"mixed-case":   "[a](FiLe:///etc) [b](JAVASCRIPT:alert(1)) [c](data:text/html,x)",
		"relative":     "[a](docs/a.md) [b](//evil.example/x) [c](/etc/passwd) [d](#frag)",
		"userinfo":     "[a](https://) [b](http:///x) [c](mailto:)",
		"tab-in-url":   "[a](<file:///a b>)",
		"esc-in-title": "[a](file:///a \"t\x1b]8;;file:///x\x07\")",
	} {
		for _, width := range []int{12, 40, 200} {
			for _, dark := range []bool{true, false} {
				m := &Model{dark: dark}
				out := m.markdown(md, width)
				for _, mm := range anyOSC8.FindAllStringSubmatch(out, -1) {
					uri := mm[1]
					if uri == "" {
						continue
					}
					if !clickableURI(uri) {
						t.Errorf("%s (width %d): clickable link to %q left in %q", name, width, uri, out)
					}
				}
			}
		}
	}
}

// Web links stay clickable through glamour (also in a table, wrapped), so the filter does
// not remove too much.
func TestMarkdownLinksAttackWebLinksKept(t *testing.T) {
	m := &Model{dark: true}
	for name, md := range map[string]string{
		"plain":   "[a](https://example.com/a)",
		"table":   "| a |\n|---|\n| [x](https://example.com/t) |\n",
		"wrapped": "[" + strings.Repeat("word ", 40) + "](https://example.com/w)",
		"mail":    "[m](mailto:a@example.com)",
	} {
		out := m.markdown(md, 30)
		found := false
		for _, mm := range anyOSC8.FindAllStringSubmatch(out, -1) {
			if mm[1] != "" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no clickable link left in %q", name, out)
		}
	}
}

// Raw sequences in the input (a glamour-free path) and malformed ones do not panic, and an
// OSC 8 with an unterminated URI is left alone or dropped, never turned into a link.
func TestClickableLinksOnlyAttackShapes(t *testing.T) {
	for _, in := range []string{
		"\x1b]8;;file:///x", // never ended
		"\x1b]8;;\x07",
		"\x1b]8;a;b;c\x07x", // extra semicolon: URI is "b;c"
		"\x1b]8;;HTTPS://Example.com/\x07x\x1b]8;;\x07",
		"\x1b]8;;https://a.example/\x1b\\x\x1b]8;;\x1b\\",
		"\x1b]8;;javascript:alert(1)\x1b\\x\x1b]8;;\x1b\\",
		"\x1b]8;id=a:b;ssh://h\x07x",
		"\x1b]8;;https://ok.example/\x07\x1b]8;;file:///x\x07y",
		"\x1b]8;;https://\x07x",
		"\x1b]8;;http://[::1]/\x07x",
		"\x1b]8;;http://%zz/\x07x",
	} {
		got := clickableLinksOnly(in)
		for _, mm := range anyOSC8.FindAllStringSubmatch(got, -1) {
			if mm[1] != "" && !clickableURI(mm[1]) {
				t.Errorf("clickableLinksOnly(%q) = %q keeps %q", in, got, mm[1])
			}
		}
	}
	if got := clickableLinksOnly("\x1b]8;;HTTPS://Example.com/\x07x"); !strings.Contains(got, "HTTPS://Example.com/") {
		t.Errorf("an upper case https link was dropped: %q", got)
	}
}
