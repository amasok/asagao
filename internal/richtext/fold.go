package richtext

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	unorm "golang.org/x/text/unicode/norm"
)

// Fold is s as it is compared when the width of its characters and their case do not
// matter (app.Ports.Fold; Issue #328): NFKC, case folded, without the characters that do
// not show (a zero width space inside a word does not hide it).
func Fold(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) {
			return -1
		}
		return r
	}, s)
	// NFKC once more after folding: a folded character may not be in that form
	return unorm.NFKC.String(cases.Fold().String(unorm.NFKC.String(s)))
}
