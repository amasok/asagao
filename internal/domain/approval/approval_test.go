package approval

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNewIDIsValid(t *testing.T) {
	id, err := NewID(bytes.NewReader(bytes.Repeat([]byte{0xff}, 13)))
	if err != nil || len(id) != len(IDPrefix)+idLen || !ValidID(id) || !ValidID(id+"#3") {
		t.Fatalf("id = %q, %v", id, err)
	}
	if _, err := NewID(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Fatal("a short random source made an ID")
	}
}

func TestValidIDBounds(t *testing.T) {
	good := "apv_abcdefghijklmnopqrst"
	for _, s := range []string{"", "apv_", good[:len(good)-1], good + "a", "APV_abcdefghijklmnopqrst",
		"apv_abcdefghijklmnopqrs1", "apv_ABCDEFGHIJKLMNOPQRST", good + "#", good + "#0", good + "#01", good + "#-1", good + "#1#2"} {
		if ValidID(s) {
			t.Errorf("ValidID(%q) = true", s)
		}
	}
	for _, s := range []string{good, good + "#1", good + "#12"} {
		if !ValidID(s) {
			t.Errorf("ValidID(%q) = false", s)
		}
	}
}

func TestFingerprintFollowsTheContent(t *testing.T) {
	rows := func(v string) []FPRow {
		return []FPRow{{Seq: 1, Kind: "update_task", Place: "asana", Target: "t1",
			Before: map[string]any{"name": "a", "due_on": "x"}, After: map[string]any{"due_on": "y", "name": v}}}
	}
	a, _ := Fingerprint("me", rows("b"))
	b, _ := Fingerprint("me", rows("b"))
	c, _ := Fingerprint("me", rows("c"))
	d, _ := Fingerprint("other", rows("b"))
	if len(a) != 64 || a != b || a == c || a == d {
		t.Fatalf("fingerprints %s %s %s %s", a, b, c, d)
	}
	if ShortFingerprint(a) != a[:12] {
		t.Fatal("short fingerprint")
	}
}

func TestSummaryIsOneShortLine(t *testing.T) {
	s := Summary("名前\x1b[31m\nつづき", []string{strings.Repeat("あ", 100)})
	if utf8.RuneCountInString(s) != SummaryLen || strings.ContainsAny(s, "\n\x1b") || !strings.HasSuffix(s, "…") {
		t.Fatalf("summary = %q", s)
	}
	if got := Summary("x", []string{"a", "", "b"}); got != "x: a, b" {
		t.Fatalf("summary = %q", got)
	}
}
