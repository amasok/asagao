package approval_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/approval"
)

// Whatever the lengths (Issue #338): a summary is at most 60 characters, the count of the
// others is whole at its end, the name keeps some room, and no break, control or
// bidirectional character stays.
func TestAttackSummaryLengths(t *testing.T) {
	for _, fieldLen := range []int{1, 19, 20, 21, 500} {
		for _, fields := range []int{0, 1, 2, 3, 30} {
			for _, nameLen := range []int{0, 1, 20, 60, 500} {
				for _, others := range []int{0, 1, 49, 100000} {
					var f []string
					for i := range fields {
						f = append(f, fmt.Sprintf("%02d", i)+strings.Repeat("欄", max(0, fieldLen-2)))
					}
					s := approval.SummaryOf(strings.Repeat("名", nameLen), others, f)
					in := fmt.Sprintf("field %d x %d, name %d, others %d", fieldLen, fields, nameLen, others)
					if n := utf8.RuneCountInString(s); n > approval.SummaryLen {
						t.Errorf("%s: %d characters: %q", in, n, s)
					}
					if others > 0 && !strings.HasSuffix(s, fmt.Sprintf(" ほか %d 件", others)) && !strings.HasSuffix(s, fmt.Sprintf(" and %d more", others)) &&
						s != fmt.Sprintf("ほか %d 件", others) && s != fmt.Sprintf("and %d more", others) {
						t.Errorf("%s: the count is cut: %q", in, s)
					}
					if nameLen > 0 && !strings.Contains(s, "名") && !strings.Contains(s, "…") {
						t.Errorf("%s: no room for the name: %q", in, s)
					}
				}
			}
		}
	}
	s := approval.SummaryOf("a\nb\u202e\x1b", 1, []string{"P\tR\u2066\u009b", "\u200f\x07", "x\u2028y"})
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x2028 || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			t.Errorf("%U stays in %q", r, s)
		}
	}
	if !strings.HasPrefix(s, "P R, x y: a b") {
		t.Errorf("summary = %q", s)
	}
}
