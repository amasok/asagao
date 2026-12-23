package richtext

import "testing"

// Texts that differ only in width, case or characters that do not show are the same
// (Issue #328).
func TestFold(t *testing.T) {
	zwsp, shy, wide := string(rune(0x200B)), string(rune(0x00AD)), string(rune(0x3000))
	for _, c := range [][2]string{
		{"Ｃｏｎｆｉｄｅｎｔｉａｌ", "CONFIDENTIAL"},
		{"ｼｬｶﾞｲﾋ", "シャガイヒ"},
		{"社" + zwsp + "内", "社内"},
		{"se" + shy + "cret", "SECRET"},
		{"A" + wide + "社", "a 社"},
		{"STRASSE", "straße"},
		{"か" + string(rune(0x3099)), "が"},
	} {
		if Fold(c[0]) != Fold(c[1]) {
			t.Errorf("%q and %q: %q, %q", c[0], c[1], Fold(c[0]), Fold(c[1]))
		}
	}
	for _, c := range [][2]string{{"社内", "社外"}, {"か", "が"}, {"シャ", "しゃ"}} {
		if Fold(c[0]) == Fold(c[1]) {
			t.Errorf("%q and %q are the same: %q", c[0], c[1], Fold(c[0]))
		}
	}
}
