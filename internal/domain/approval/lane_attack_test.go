package approval

import (
	"strings"
	"testing"
)

// Every single byte and rune around the form's edges, checked against the written rule.
func TestValidLaneEveryCharacter(t *testing.T) {
	isAlnum := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	}
	for r := rune(0); r < 0x3000; r++ {
		s := string(r)
		wantFirst := isAlnum(r)
		if ValidLane(s) != wantFirst {
			t.Fatalf("ValidLane(%q) = %v", s, !wantFirst)
		}
		inner := "a" + s
		wantInner := isAlnum(r) || r == '.' || r == '_' || r == '-'
		if ValidLane(inner) != wantInner {
			t.Fatalf("ValidLane(%q) = %v", inner, !wantInner)
		}
	}
}

func TestValidLaneLengthsAndAffixes(t *testing.T) {
	for n, want := range map[int]bool{1: true, 63: true, 64: true, 65: false, 128: false} {
		if got := ValidLane(strings.Repeat("a", n)); got != want {
			t.Errorf("%d chars: %v", n, got)
		}
	}
	for _, s := range []string{"a\n", "\na", "a\r", " a", "a ", "a\x00", "a ", "a​", "ａ", "á"} {
		if ValidLane(s) {
			t.Errorf("ValidLane(%q)", s)
		}
		if s != "" && CheckLane(s) != ErrBadLane {
			t.Errorf("CheckLane(%q) = %v", s, CheckLane(s))
		}
	}
	if CheckLane("") != nil || ValidLane("") {
		t.Error("the empty lane: CheckLane nil, ValidLane false")
	}
}
