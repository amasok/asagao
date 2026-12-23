package settings

import (
	"slices"
	"strings"
	"testing"
)

// [local] send_warn_words (Issue #328): at most 50 words of 40 characters that show; the
// error says which one, never showing it.
func TestCheckSendWarnWords(t *testing.T) {
	many := slices.Repeat([]string{"社内"}, MaxSendWarnWords)
	for _, ok := range [][]string{nil, {}, {"社内", "社外秘", "confidential", "Project X", "⚠" + v16}, many,
		{" " + strings.Repeat("社", MaxSendWarnWordSize) + ideo}} {
		if err := CheckSendWarnWords(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for want, bad := range map[string][]string{
		"51 words (at most 50)":                append(slices.Clone(many), "a"),
		"word 2 is empty":                      {"a", ""},
		"word 1 is empty":                      {" " + ideo},
		"word 3: 41 characters (at most 40)":   {"a", "b", strings.Repeat("社", MaxSendWarnWordSize+1)},
		"word 1: U+000A at character 2":        {"a\nb"},
		"word 1: U+001B at character 1":        {"\x1b[31m"},
		"word 2: U+200B at character 2":        {"a", "社" + r(0x200B) + "内"},
		"word 1: U+202E at character 1":        {r(0x202E) + "a"},
		"word 1: U+3164 at character 1":        {r(0x3164)},
		"word 1: invalid UTF-8 at character 2": {"a\xff"},
	} {
		err := CheckSendWarnWords(bad)
		if err == nil {
			t.Errorf("%q: accepted", bad)
			continue
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "local.send_warn_words: ") || !strings.Contains(msg, want) {
			t.Errorf("%q: %q, want %q", bad, msg, want)
		}
		for _, c := range msg {
			if c < 0x20 || c > 0x7e {
				t.Errorf("%q: the error has U+%04X: %q", bad, c, msg)
			}
		}
	}
	if got := (LocalConfig{SendWarnWords: []string{" 社内" + ideo, "a b"}}).WarnWords(); !slices.Equal(got, []string{"社内", "a b"}) {
		t.Errorf("trimmed %q", got)
	}
}
