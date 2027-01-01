package oneline

import "testing"

// Where the joiners and the variation selectors stay, and that the others without a width
// never do. What is left is left again.
func TestInvisible(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"zero width space and the like", "a\u200bb\u2060\u2063c\ufeff", "abc"},
		{"emoji style", "❤\ufe0f", "❤\ufe0f"},
		{"two selectors", "❤\ufe0f\ufe0f", "❤\ufe0f"},
		{"a selector at the start", "\ufe0fa", "a"},
		{"a selector after a space", "a \ufe0f", "a "},
		{"kanji's form", "葛\U000e0100城", "葛\U000e0100城"},
		{"a run after a kanji", "葛\U000e0100\U000e0101\U000e0102", "葛\U000e0100"},
		{"kanji's selector after a letter", "a\U000e0100", "a"},
		{"a family", "👨\u200d👩\u200d👧", "👨\u200d👩\u200d👧"},
		{"Persian", "می\u200cخواهم", "می\u200cخواهم"},
		{"joiners in a row", "a\u200d\u200d\u200cb", "a\u200db"},
		{"joiners at the ends", "\u200da\u200d", "a"},
		{"a joiner beside a space", "a\u200d b", "a b"},
	} {
		got := Fold(tc.in)
		if got != tc.want {
			t.Errorf("%s: Fold(%+q) = %+q, want %+q", tc.name, tc.in, got, tc.want)
		}
		if again := Fold(got); again != got {
			t.Errorf("%s: again %+q, was %+q", tc.name, again, got)
		}
		if Clear(tc.in, Dropped) != (tc.in == tc.want) {
			t.Errorf("%s: Clear(%+q)", tc.name, tc.in)
		}
	}
}
