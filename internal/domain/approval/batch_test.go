package approval

import (
	"errors"
	"strings"
	"testing"
)

// A batch's reason and refs (Issue #294, design-batch.md 2.3・5 章).

func TestCheckRationale(t *testing.T) {
	ok := map[string]string{
		"":                              "",
		"  理由です\n2 行目\t。  ":             "理由です\n2 行目\t。",
		strings.Repeat("あ", 2000):       strings.Repeat("あ", 2000),
		strings.Repeat("a\n", 19) + "a": strings.Repeat("a\n", 19) + "a",
		"‮逆向き\U000E0041タグ️":             "‮逆向き\U000E0041タグ️", // kept, shown visible
	}
	for in, want := range ok {
		got, err := CheckRationale(in)
		if err != nil || got != want {
			t.Errorf("CheckRationale(%q) = %q, %v", in, got, err)
		}
	}
	refused := []string{
		strings.Repeat("あ", 2001),
		strings.Repeat("a\n", 20) + "a",
		strings.Repeat("a ", 20) + "a",
		strings.Repeat("a ", 20) + "a",
		"a\x1b[2Jb", "a\rb", "a\x7fb", "a\u0085b", "a\u009bb", "a\xffb",
		strings.Repeat("a", 4*MaxRationaleRunes+1),
	}
	for _, in := range refused {
		if _, err := CheckRationale(in); err == nil {
			t.Errorf("CheckRationale(%q) was taken", in)
		}
	}
	var re *RationaleError
	if _, err := CheckRationale("abc\x1b"); !errors.As(err, &re) || re.At != 4 || re.Rune != 0x1b {
		t.Errorf("which character = %v", err)
	} else if !strings.Contains(re.Error(), "U+001B") {
		t.Errorf("message = %q", re.Error())
	}
}

func TestValidRef(t *testing.T) {
	for _, s := range []string{"m1", "a", "abc_def_0123456"} {
		if !ValidRef(s) {
			t.Errorf("ValidRef(%q) = false", s)
		}
	}
	for _, s := range []string{"", "1a", "_a", "Ab", "a-b", "abcdefghijklmnopq", "$m1", "m1 "} {
		if ValidRef(s) {
			t.Errorf("ValidRef(%q) = true", s)
		}
	}
}

func TestSummaryOf(t *testing.T) {
	if got := SummaryOf("v1.0", 2, []string{"create_task", "set_parent"}); !strings.HasPrefix(got, "v1.0 ") || !strings.Contains(got, "2") {
		t.Errorf("SummaryOf = %q", got)
	}
	if got := SummaryOf("v1.0", 0, []string{"due_on"}); got != "v1.0: due_on" {
		t.Errorf("SummaryOf one = %q", got)
	}
}
