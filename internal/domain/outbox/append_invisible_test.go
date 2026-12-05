package outbox

import (
	"strings"
	"testing"
)

// Issue #165: a text to append has no character that is not seen, and a huge one is
// refused before it is read through.
func TestCleanAppendRefusesInvisible(t *testing.T) {
	for name, r := range map[string]rune{
		"ZWSP":      0x200b,
		"ZWNJ":      0x200c,
		"ZWJ":       0x200d,
		"LRM":       0x200e,
		"RLM":       0x200f,
		"WJ":        0x2060,
		"BOM":       0xfeff,
		"ALM":       0x061c,
		"soft hyph": 0x00ad,
		"tag":       0xe0041,
		"LS":        0x2028,
		"PS":        0x2029,
	} {
		s := "a" + string(r) + "b"
		if _, err := CleanAppend(s); err == nil {
			t.Errorf("%s: accepted %q", name, s)
		}
	}
	if got, err := CleanAppend("https://example.jp/a?b=c#d"); err != nil || got != "https://example.jp/a?b=c#d" {
		t.Fatalf("plain text: %q, %v", got, err)
	}
}

func TestCleanAppendBoundsInputFirst(t *testing.T) {
	// Spaces around a text are trimmed, but not without a bound.
	if _, err := CleanAppend(strings.Repeat(" ", maxAppendInput) + "a"); err == nil {
		t.Fatal("accepted a huge input")
	}
	if got, err := CleanAppend("  " + strings.Repeat("a", MaxAppendBytes) + "  "); err != nil || len(got) != MaxAppendBytes {
		t.Fatalf("1 KiB with spaces: %v", err)
	}
}
