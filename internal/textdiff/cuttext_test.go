package textdiff

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/task"
)

// task.CutText, which has no table of the graphemes (the domain uses no module), never cuts
// inside one, and loses little more than it has to.
func TestCutTextKeepsGraphemes(t *testing.T) {
	pieces := []string{"👨‍👩‍👧", "🇯🇵", "🇺🇸", "e\u0301", "\r\n", "\n", "각", "\u1100\u1161\u11a8", "a", "あ", "か\u3099", "ｶﾞ", "👍🏽",
		"क्षि", "நி", "กำ", "ກຳ", "\u0600\u0661", "❤️", "1️⃣", "🏴\U000e0067\U000e0062\U000e007f", "\u200d", " ", "漢字"}
	r := rand.New(rand.NewSource(7))
	for range 3000 {
		var b strings.Builder
		for range 1 + r.Intn(12) {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		s := b.String()
		limit := r.Intn(utf8.RuneCountInString(s) + 1)
		got := task.CutText(s, limit)
		if !strings.HasPrefix(s, got) || utf8.RuneCountInString(got) > limit {
			t.Fatalf("CutText(%q, %d) = %q", s, limit, got)
		}
		at := 0
		EachGrapheme(s, func(g string) bool {
			if at >= len(got) {
				return false
			}
			at += len(g)
			return true
		})
		if at != len(got) {
			t.Fatalf("CutText(%+q, %d) = %+q is cut inside a character", s, limit, got)
		}
	}
}
