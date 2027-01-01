package format

import "testing"

// What is not seen in a text is marked on an approval's screen; what ordinary texts use
// stays as it is.
func TestVisible(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain", "a\tb\nc", "a    b\nc"},
		{"joiner in an address", "https://exam\u200dple.com/", "https://exam⟨U+200D⟩ple.com/"},
		{"non-joiner in an address", "exam\u200cple.com", "exam⟨U+200C⟩ple.com"},
		{"joiner between kanji", "漢\u200d字", "漢⟨U+200D⟩字"},
		{"joiner after an emoji only", "👨\u200da", "👨⟨U+200D⟩a"},
		{"joiner before an emoji only", "a\u200d👨", "a⟨U+200D⟩👨"},
		{"joiners in a row", "👨\u200d\u200d👩", "👨⟨U+200D⟩⟨U+200D⟩👩"},
		{"a family", "👨\u200d👩\u200d👧", "👨\u200d👩\u200d👧"},
		{"a skin tone", "👩🏽\u200d⚕\ufe0f", "👩🏽\u200d⚕\ufe0f"},
		{"a selector before the joiner", "❤\ufe0f\u200d🔥", "❤\ufe0f\u200d🔥"},
		{"an arrow joined", "🙂\u200d↔\ufe0f", "🙂\u200d↔\ufe0f"},
		{"zero width space", "a\u200bb", "a⟨U+200B⟩b"},
		{"kanji's selector", "葛\U000e0100", "葛⟨U+E0100⟩"},
		{"braille blank", "a\u2800b", "a⟨U+2800⟩b"},
		{"wide and no-break spaces between words", "山田\u3000太郎\u00a0様", "山田\u3000太郎\u00a0様"},
		{"wide space at the ends of a line", "\u3000a\u3000\nb\u00a0", "⟨U+3000⟩a⟨U+3000⟩\nb⟨U+00A0⟩"},
		{"only a wide space", "\u3000", "⟨U+3000⟩"},
	} {
		if got := VisibleEnds(tc.in); got != tc.want {
			t.Errorf("%s: VisibleEnds(%+q) = %+q, want %+q", tc.name, tc.in, got, tc.want)
		}
	}
	// what an input holds: the indent of a paragraph is the text's own
	if in := "\u3000一段落目。\n\u3000二段落目。\u00a0"; Visible(in) != in {
		t.Errorf("Visible(%+q) = %+q", in, Visible(in))
	}
}
