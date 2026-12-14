package settings

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// r is the character of code point c: the tests write invisible characters by number, so
// that the source shows none.
func r(c rune) string { return string(c) }

var (
	zw   = r(0x200D) // zero width joiner
	v16  = r(0xFE0F) // emoji presentation
	ideo = r(0x3000) // ideographic space
)

// [write] agent_comment_footer (Issue #248, design.md 1 章): only characters that show.
func TestCheckAgentFooter(t *testing.T) {
	ok := []string{
		"",
		"🤖 AI エージェントによるコメント",
		"👩" + zw + "💻 ❤" + v16 + zw + "🔥 🏳" + v16 + zw + "🌈 1" + v16 + r(0x20E3) + " AI",
		"👩🏽" + zw + "💻 by {by}",
		ideo + "全角の空白で囲む" + ideo,
		strings.Repeat("あ", MaxAgentFooter),
		"  " + strings.Repeat("a", MaxAgentFooter) + "  ",
	}
	for _, s := range ok {
		if err := CheckAgentFooter(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	bad := map[string]string{
		"a\nb":                                "U+000A at character 2",
		"a\tb":                                "U+0009",
		"ab" + r(0x202E) + "c":                "U+202E at character 3",
		"a" + r(0x200B) + "b":                 "U+200B",
		"a" + r(0x2066) + "b":                 "U+2066",
		"A" + zw + "I":                        "U+200D",
		"🤖" + zw + zw + "🤖":                   "U+200D",
		zw + "🤖":                              "U+200D",
		"🤖" + zw:                              "U+200D",
		"a" + v16:                             "U+FE0F",
		v16 + "a":                             "U+FE0F",
		"❤" + v16 + v16:                       "U+FE0F",
		"a" + r(0x180B) + "b":                 "U+180B",
		"a" + r(0xFE00):                       "U+FE00",
		"a" + r(0x00A0) + "b":                 "U+00A0",
		"a" + r(0x2800) + "b":                 "U+2800",
		"a" + r(0x3164) + "b":                 "U+3164",
		"a" + r(0x034F) + "b":                 "U+034F",
		"a" + r(0xE0041) + "b":                "U+E0041",
		"a" + r(0xE000) + "b":                 "U+E000",
		"a" + r(0xFFFF) + "b":                 "U+FFFF",
		"a" + r(0x2028) + "b":                 "U+2028",
		"a\x1b[31mb":                          "U+001B",
		"a\xffb":                              "invalid UTF-8 at character 2",
		"{by} {by}":                           "only one {by}",
		"{name}":                              "only one {by}",
		"{by":                                 "only one {by}",
		"a}":                                  "only one {by}",
		strings.Repeat("a", MaxAgentFooter+1): "201 characters (at most 200)",
	}
	for s, want := range bad {
		err := CheckAgentFooter(s)
		if err == nil {
			t.Errorf("%q: accepted", s)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, want) || !strings.HasPrefix(msg, "write.agent_comment_footer: ") {
			t.Errorf("%q: %q, want %q", s, msg, want)
		}
		for _, c := range msg { // never the character itself
			if c < 0x20 || c > 0x7e {
				t.Errorf("%q: the error has U+%04X: %q", s, c, msg)
			}
		}
	}
}

func TestAgentFooterTrim(t *testing.T) {
	for in, want := range map[string]string{" " + ideo + "🤖 AI" + ideo + " ": "🤖 AI", "  ": "", ideo: "", "a\tb": "a\tb"} {
		if got := (WriteConfig{AgentCommentFooter: in}).AgentFooter(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The line with a client's name in it is cleaned, not refused, and stays one line of at
// most MaxAgentFooter characters that CheckAgentFooter takes.
func TestCleanAgentFooter(t *testing.T) {
	for in, want := range map[string]string{
		"🤖 mcp:claude-code":                        "🤖 mcp:claude-code",
		"a" + r(0x202E) + "b\nc" + r(0x200B) + "d": "abcd",
		"🤖" + zw + "x":                             "🤖x",
		"👩" + zw + "💻 ok":                          "👩" + zw + "💻 ok",
		" a" + r(0x00A0) + "b ":                    "ab",
		"x\xffy":                                   "xy",
		v16 + v16 + "🤖" + v16 + v16:                "🤖" + v16,
		"🤖" + zw + r(0x202E) + "🤖":                 "🤖🤖",
		strings.Repeat("a", 199) + "🤖":             strings.Repeat("a", 199) + "🤖",
	} {
		if got := CleanAgentFooter(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("a", MaxAgentFooter-1) + "🤖" + zw + "🤖"
	got := CleanAgentFooter(long)
	if utf8.RuneCountInString(got) > MaxAgentFooter || strings.HasSuffix(got, zw) {
		t.Errorf("cut %q", got)
	}
	if err := CheckAgentFooter(got); err != nil {
		t.Errorf("cleaned %q: %v", got, err)
	}
}
