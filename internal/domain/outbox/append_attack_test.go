package outbox

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Attack tests for the text to append (Issue #165, design 4 章).

func TestCleanAppendAttackInputs(t *testing.T) {
	for name, in := range map[string]string{
		"NUL":               "a\x00b",
		"tab":               "a\tb",
		"CR":                "a\rb",
		"trailing newline":  "a\n",
		"ESC":               "a\x1b[31mb",
		"DEL":               "a\x7fb",
		"C1 first":          "a\u0080b",
		"NEL":               "a\u0085b",
		"C1 last":           "a\u009fb",
		"LRE":               "a‪b",
		"RLO":               "a‮b",
		"LRI":               "a⁦b",
		"PDI":               "a⁩b",
		"lone continuation": "a\x80b",
		"truncated":         "a\xe3\x81",
		"overlong NUL":      "a\xc0\x80b",
		"surrogate":         "a\xed\xa0\x80b",
		"only spaces":       "   ",
		"only ideographic":  "　　",
		"empty":             "",
		"1025 bytes":        strings.Repeat("x", MaxAppendBytes+1),
		"342 kana":          strings.Repeat("あ", 342), // 1026 bytes
	} {
		if got, err := CleanAppend(in); err == nil {
			t.Errorf("%s: accepted as %q", name, got)
		}
	}
}

func TestAttackCleanAppendBoundaries(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"1024 bytes":          {strings.Repeat("x", MaxAppendBytes), strings.Repeat("x", MaxAppendBytes)},
		"1024 bytes in space": {"  " + strings.Repeat("x", MaxAppendBytes) + "  ", strings.Repeat("x", MaxAppendBytes)},
		"341 kana":            {strings.Repeat("あ", 341), strings.Repeat("あ", 341)},
		"inner space kept":    {" a  b ", "a  b"},
		"ideographic trimmed": {"　a　", "a"},
		"U+2065 not bidi":     {"a⁥b", "a⁥b"},
		"U+202F not bidi":     {"a b", "a b"},
		"U+00A0 not C1":       {"a b", "a b"},
	} {
		got, err := CleanAppend(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tc.want)
		}
	}
}

func TestAttackAppendTextIdempotentAndDelimited(t *testing.T) {
	values := []string{"", "a", "a b", "a  b", "ab", "xa", "b a", "a b a", " ", "a "}
	adds := []string{"a", "b", "a b", "ab", "c", "あ"}
	for _, v := range values {
		for _, a := range adds {
			once, _ := AppendText(v, a)
			twice, changed := AppendText(once, a)
			if changed || twice != once {
				t.Errorf("AppendText(%q, %q) = %q, again = %q (changed %v)", v, a, once, twice, changed)
			}
			if !HasAppended(once, a) {
				t.Errorf("%q has not %q after appending", once, a)
			}
			if !strings.HasPrefix(once, v) {
				t.Errorf("AppendText(%q, %q) = %q lost the value", v, a, once)
			}
		}
	}
	// Not delimited: appended after all.
	for _, tc := range [][3]string{{"xa", "a", "xa a"}, {"ab", "b", "ab b"}, {"a-b", "b", "a-b b"}, {"a b", "b", "a b b"}} {
		if got, changed := AppendText(tc[0], tc[1]); !changed || got != tc[2] {
			t.Errorf("AppendText(%q, %q) = %q, %v; want %q", tc[0], tc[1], got, changed, tc[2])
		}
	}
	// Delimited: left alone.
	for _, tc := range [][2]string{{"a", "a"}, {"a b", "a"}, {"b a", "a"}, {"c a d", "a"}, {"c a b", "a b"}} {
		if got, changed := AppendText(tc[0], tc[1]); changed || got != tc[0] {
			t.Errorf("AppendText(%q, %q) = %q, %v; want unchanged", tc[0], tc[1], got, changed)
		}
	}
}

func TestAttackAppendAllOrderAndIdempotence(t *testing.T) {
	got, changed := AppendAllSeps("A", []string{"B", "C", "B", "A"}, nil)
	if !changed || got != "A B C" {
		t.Fatalf("got %q, %v", got, changed)
	}
	if again, changed := AppendAllSeps(got, []string{"B", "C"}, nil); changed || again != got {
		t.Fatalf("again: %q, %v", again, changed)
	}
	if got, changed := AppendAllSeps("A", nil, nil); changed || got != "A" {
		t.Fatalf("no adds: %q, %v", got, changed)
	}
	if got, changed := AppendAllSeps("", []string{"x", "y"}, nil); !changed || got != "x y" {
		t.Fatalf("from empty: %q, %v", got, changed)
	}
}

func TestAttackCheckTextFieldSizeCountsCharactersNotBytes(t *testing.T) {
	if err := CheckTextFieldSize("n", strings.Repeat("あ", MaxTextFieldRunes)); err != nil {
		t.Fatalf("1024 kana: %v", err)
	}
	if err := CheckTextFieldSize("n", strings.Repeat("あ", MaxTextFieldRunes)+"x"); err == nil {
		t.Fatal("1025 characters accepted")
	}
	// An emoji with a variation selector is two runes: counted as Go counts them.
	v := strings.Repeat("x", MaxTextFieldRunes-1) + "❤️"
	if utf8.RuneCountInString(v) != MaxTextFieldRunes+1 {
		t.Fatal("test setup")
	}
	if err := CheckTextFieldSize("n", v); err == nil {
		t.Fatal("1025 runes accepted")
	}
}
