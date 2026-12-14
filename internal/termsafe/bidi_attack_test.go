package termsafe

import (
	"bytes"
	"testing"
)

// The edges of the ranges dropped in #113: the code point right outside stays.
func TestStringAttackBidiAndTagEdges(t *testing.T) {
	drop := []rune{0x2028, 0x2029, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0xe0000, 0xe0001, 0xe007f}
	keep := []rune{0x2027, 0x202f, 0x2065, 0x206a, 0x200d, 0x200b, 0x200e, 0x200f, 0x061c, 0xdfff0, 0xe0080, 0xe0100, 0xfe0f}
	for _, r := range drop {
		if got := String("a" + string(r) + "b"); got != "ab" {
			t.Errorf("U+%04X kept: %q", r, got)
		}
		if Safe("a" + string(r)) {
			t.Errorf("Safe(U+%04X) = true", r)
		}
	}
	for _, r := range keep {
		s := "a" + string(r) + "b"
		if got := String(s); got != s {
			t.Errorf("U+%04X dropped: %q", r, got)
		}
		if !Safe(s) {
			t.Errorf("Safe(U+%04X) = false", r)
		}
	}
}

// Written a byte at a time, the bidi controls (3 bytes) and tag characters (4 bytes) are
// still dropped and the text around them is whole.
func TestWriterAttackSplitBidiAndTags(t *testing.T) {
	in := "期限 ‮10-21‬ 👨‍👩 \U000e0069\U000e0067 終"
	want := "期限 10-21 👨‍👩  終"
	for _, step := range []int{1, 2, 3, 5} {
		var out bytes.Buffer
		w := Writer(&out)
		b := []byte(in)
		for i := 0; i < len(b); i += step {
			j := min(i+step, len(b))
			if n, err := w.Write(b[i:j]); err != nil || n != j-i {
				t.Fatalf("step %d: Write = %d, %v", step, n, err)
			}
		}
		if out.String() != want {
			t.Errorf("step %d: %q, want %q", step, out.String(), want)
		}
	}
}

// What comes out of Unmarshal and JSON has no bidi controls either.
func TestUnmarshalAndJSONAttackBidi(t *testing.T) {
	out, ok := JSON([]byte(`{"a":"x‮y","b":"𐀀"}`), "")
	if !ok || !Safe(string(out)) {
		t.Fatalf("JSON: %q %v", out, ok)
	}
	var v struct{ A string }
	if err := Unmarshal([]byte("{\"A\":\"x‮y\U000e0041\"}"), &v); err != nil || v.A != "xy" {
		t.Errorf("Unmarshal: %q %v", v.A, err)
	}
}
