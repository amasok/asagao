package task

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

func TestLengthLimits(t *testing.T) {
	for name, c := range map[string]struct {
		check func(string) error
		limit int
	}{
		"name": {CheckNameLen, 1024}, "title": {CheckTitleLen, 1024},
		"notes": {CheckNotesLen, 65000}, "comment": {CheckCommentLen, 65000}, "body": {CheckBodyLen, 65000},
	} {
		if err := c.check(strings.Repeat("あ", c.limit)); err != nil {
			t.Errorf("%s at the limit: %v", name, err)
		}
		if err := c.check(strings.Repeat("あ", c.limit+1)); !errors.Is(err, ErrTooLong) {
			t.Errorf("%s over the limit: %v", name, err)
		}
	}
}

func TestCopyName(t *testing.T) {
	for l, want := range map[i18n.Lang][2]string{i18n.Ja: {"", " のコピー"}, i18n.En: {"Copy of ", ""}} {
		if got := CopyName(l, "買い物"); got != want[0]+"買い物"+want[1] {
			t.Errorf("%q", got)
		}
		for _, unit := range []string{"あ", "👨‍👩‍👧", "🇯🇵", "か\u3099"} {
			got := CopyName(l, strings.Repeat(unit, 1024))
			if n := utf8.RuneCountInString(got); n > 1024 || n < 1024-8 {
				t.Errorf("%q: %d characters", unit, n)
			}
			mid, ok := strings.CutPrefix(got, want[0])
			mid, ok2 := strings.CutSuffix(mid, "…"+want[1])
			if !ok || !ok2 || strings.ReplaceAll(mid, unit, "") != "" {
				t.Errorf("%q is cut inside: …%q", unit, got[len(got)-40:])
			}
		}
	}
}

func TestCutText(t *testing.T) {
	for _, c := range []struct {
		s     string
		limit int
		want  string
	}{
		{"abc", 3, "abc"}, {"abc", 2, "ab"}, {"abc", 0, ""}, {"", 5, ""},
		{"a\r\nb", 2, "a"},
		{"e\u0301x", 1, ""},
		{"🇯🇵🇺🇸", 3, "🇯🇵"},
		{"a" + strings.Repeat("\u0301", 100), 90, "a" + strings.Repeat("\u0301", 89)}, // (nowhere to cut near: at the limit)
	} {
		if got := CutText(c.s, c.limit); got != c.want {
			t.Errorf("CutText(%q, %d) = %q, want %q", c.s, c.limit, got, c.want)
		}
	}
}
