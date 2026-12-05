package pullreq

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func ids(ks []Key) []string {
	var out []string
	for _, k := range ks {
		out = append(out, k.ID())
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Where a URL or the short form starts and ends decides what is read: look-alike hosts,
// broken URLs, what is before and after, numbers at their limits.
func TestParseFieldAttackForms(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"plain url", "https://github.com/o/r/pull/1", []string{"o/r#1"}},
		{"no scheme", "github.com/o/r/pull/1", []string{"o/r#1"}},
		{"www and http", "http://www.github.com/o/r/pull/1", []string{"o/r#1"}},
		{"upper case host", "HTTPS://GITHUB.COM/O/R/PULL/1", []string{"o/r#1"}},
		{"trailing path", "https://github.com/o/r/pull/1/files#diff-abc", []string{"o/r#1"}},
		{"query", "https://github.com/o/r/pull/1?x=2", []string{"o/r#1"}},
		{"suffix host", "https://github.com.example.net/o/r/pull/1", nil},
		{"prefix host", "https://evilgithub.com/o/r/pull/2", nil},
		{"subdomain", "https://x.github.com/o/r/pull/3", nil},
		{"host in path", "https://evil.example/github.com/o/r/pull/4", nil},
		{"userinfo", "https://github.com@evil.example/o/r/pull/5", nil},
		{"userinfo 2", "https://user:pw@github.com/o/r/pull/5", nil},
		{"port", "https://github.com:443/o/r/pull/5", nil},
		{"other scheme", "ftp://github.com/o/r/pull/5", nil},
		{"issue url", "https://github.com/o/r/issues/14", nil},
		{"digit tail", "https://github.com/o/r/pull/12x", nil},
		{"underscore tail", "https://github.com/o/r/pull/12_", nil},
		{"dash tail ok", "https://github.com/o/r/pull/12-", []string{"o/r#12"}},
		{"short digit tail", "o/r#12x", nil},
		{"short dot before", "a.o/r#12", nil},
		{"short slash before", "x/o/r#12", nil},
		{"short in parens", "(o/r#12)", []string{"o/r#12"}},
		{"short after comma", "a,o/r#12", []string{"o/r#12"}},
		{"bare issue number", "#14", nil},
		{"number zero", "o/r#0", nil},
		{"number zero url", "https://github.com/o/r/pull/0", nil},
		{"leading zeros", "o/r#007", []string{"o/r#7"}},
		{"10 digits", "o/r#9999999999", []string{"o/r#9999999999"}},
		{"11 digits", "o/r#12345678901", nil},
		{"negative", "o/r#-1", nil},
		{"dot repo", "o/..#1", nil},
		{"dot repo 2", "o/.#1", nil},
		{"owner 39", strings.Repeat("a", 39) + "/r#1", []string{strings.Repeat("a", 39) + "/r#1"}},
		{"owner 40", strings.Repeat("a", 40) + "/r#1", nil},
		{"repo 100", "o/" + strings.Repeat("r", 100) + "#1", []string{"o/" + strings.Repeat("r", 100) + "#1"}},
		{"repo 101", "o/" + strings.Repeat("r", 101) + "#1", nil},
		{"owner with dot", "a.b/r#1", nil},
		{"fullwidth hash", "o/r＃1", nil},
		{"fullwidth digits", "o/r#１２", nil},
		{"url after japanese comma", "、https://github.com/o/r/pull/1", nil},
		{"url after quote", `"https://github.com/o/r/pull/1"`, []string{"o/r#1"}},
		{"url after bracket", "[https://github.com/o/r/pull/1]", []string{"o/r#1"}},
		{"url after angle", "<https://github.com/o/r/pull/1>", []string{"o/r#1"}},
		{"url after equals", "x=https://github.com/o/r/pull/1", nil},
		{"url after slash", "/https://github.com/o/r/pull/1", nil},
		{"two urls glued", "https://github.com/o/r/pull/1https://github.com/o/r/pull/2", nil},
		{"same pr both forms and cases", "https://github.com/O/R/pull/1 o/r#1 O/r#1", []string{"o/r#1"}},
		{"newline joined", "o/r#1\n2", []string{"o/r#1"}},
		{"nul inside", "o/r#1\x00o/r#2", []string{"o/r#1", "o/r#2"}},
		{"empty", "", nil},
		{"only spaces", "   \n\t", nil},
	} {
		keys, trunc := ParseField(tc.in)
		if got := ids(keys); !sameStrings(got, tc.want) || trunc {
			t.Errorf("%s: %q -> %v (truncated %v), want %v", tc.name, tc.in, got, trunc, tc.want)
		}
	}
}

// The URL asagao shows is built from what was checked, whatever surrounds it.
func TestParseFieldAttackURLRebuilt(t *testing.T) {
	keys, _ := ParseField("<https://GitHub.com/Own-er/Re.po_1/pull/12/files?x=\x1b[31m>")
	if len(keys) != 1 {
		t.Fatalf("keys %v", keys)
	}
	if u := keys[0].URL(); u != "https://github.com/Own-er/Re.po_1/pull/12" {
		t.Errorf("url %q", u)
	}
	for _, in := range []string{
		"https://github.com/o/r/pull/1\x1b]0;x\x07 ‮ o/r#2 ",
		"o/r#1\r\n\x1b[2Jo/r#2",
	} {
		keys, _ := ParseField(in)
		for _, k := range keys {
			for _, r := range k.URL() {
				if r < 0x20 || r == 0x7f || r > 0x7e {
					t.Errorf("%q: url %q has %U", in, k.URL(), r)
				}
			}
		}
	}
}

// 4 KiB: what is read is the first FieldReadBytes, cut after the last separator unless the
// limit is at one; a URL is never read in part.
func TestParseFieldAttack4KiBBoundary(t *testing.T) {
	url := func(n int) string { return fmt.Sprintf("https://github.com/o/r/pull/%d", n) }
	pad := func(n int) string { return strings.Repeat(" ", n) }

	// A URL that ends exactly at the limit, then more text: the end is at a separator.
	u := url(77)
	exact := pad(FieldReadBytes-len(u)) + u
	if len(exact) != FieldReadBytes {
		t.Fatalf("setup %d", len(exact))
	}
	keys, trunc := ParseField(exact)
	if !sameStrings(ids(keys), []string{"o/r#77"}) || trunc {
		t.Errorf("ends at the limit, nothing after: %v %v", ids(keys), trunc)
	}
	keys, trunc = ParseField(exact + " tail")
	if !sameStrings(ids(keys), []string{"o/r#77"}) || !trunc {
		t.Errorf("ends at the limit, a space after: %v %v", ids(keys), trunc)
	}
	// The same, followed by a word character: the URL may go on (pull/771), so it is not read.
	keys, trunc = ParseField(exact + "1")
	if len(keys) != 0 || !trunc {
		t.Errorf("ends at the limit, a digit after: %v %v", ids(keys), trunc)
	}
	// A URL one byte over the limit: not read.
	over := pad(FieldReadBytes-len(u)+1) + u
	keys, trunc = ParseField(over)
	if len(keys) != 0 || !trunc {
		t.Errorf("one byte over: %v %v", ids(keys), trunc)
	}
	// A URL cut inside its number must not be read as the shorter number (7 of 77).
	cut := pad(FieldReadBytes-len(url(7))) + url(77)
	keys, trunc = ParseField(cut)
	if len(keys) != 0 || !trunc {
		t.Errorf("cut inside the number: %v %v", ids(keys), trunc)
	}
	// The same with the short form.
	keys, trunc = ParseField(strings.Repeat(" ", FieldReadBytes-len("o/r#7")) + "o/r#77")
	if len(keys) != 0 || !trunc {
		t.Errorf("short form cut inside the number: %v %v", ids(keys), trunc)
	}
	// What is before the cut is read.
	keys, trunc = ParseField("o/r#1 " + pad(FieldReadBytes) + "o/r#2")
	if !sameStrings(ids(keys), []string{"o/r#1"}) || !trunc {
		t.Errorf("before the cut: %v %v", ids(keys), trunc)
	}
	// Separators ',' and ';' count too.
	keys, trunc = ParseField(strings.Repeat("a", FieldReadBytes-len("o/r#5,")-1) + " o/r#5," + "o/r#6")
	if !sameStrings(ids(keys), []string{"o/r#5"}) || !trunc {
		t.Errorf("comma at the limit: %v %v", ids(keys), trunc)
	}
	// No separator at all: nothing is read, and it is said.
	keys, trunc = ParseField(strings.Repeat("a", FieldReadBytes+1))
	if len(keys) != 0 || !trunc {
		t.Errorf("one long word: %v %v", ids(keys), trunc)
	}
	// Exactly the limit: not truncated.
	_, trunc = ParseField(strings.Repeat("a", FieldReadBytes))
	if trunc {
		t.Error("exactly the limit is truncated")
	}
}

// A multi-byte character that the limit cuts: the result stays valid and nothing past the
// character is read.
func TestParseFieldAttackMultibyteCut(t *testing.T) {
	for _, ch := range []string{"あ", "😀", "é"} {
		for shift := 0; shift <= len(ch); shift++ {
			head := "o/r#1 "
			body := strings.Repeat("x", FieldReadBytes-len(head)-shift) + ch + " o/r#2"
			keys, trunc := ParseField(head + body)
			if !trunc {
				t.Errorf("%q shift %d: not truncated", ch, shift)
			}
			if !sameStrings(ids(keys), []string{"o/r#1"}) {
				t.Errorf("%q shift %d: %v", ch, shift, ids(keys))
			}
			for _, k := range keys {
				if !utf8.ValidString(k.URL()) {
					t.Errorf("invalid utf-8 %q", k.URL())
				}
			}
		}
	}
	// Invalid UTF-8 and C1 bytes around a PR are only text.
	keys, _ := ParseField("\xff\xfe o/r#3 \x80")
	if !sameStrings(ids(keys), []string{"o/r#3"}) {
		t.Errorf("invalid utf-8: %v", ids(keys))
	}
}

// The 20th and the 21st: 20 of them are read and not said cut; a 21st (different) is; one
// written again does not count.
func TestParseFieldAttackTwentyOne(t *testing.T) {
	mk := func(n int) string {
		var b []string
		for i := 1; i <= n; i++ {
			b = append(b, fmt.Sprintf("o/r#%d", i))
		}
		return strings.Join(b, " ")
	}
	keys, trunc := ParseField(mk(20))
	if len(keys) != 20 || trunc {
		t.Errorf("20: %d %v", len(keys), trunc)
	}
	keys, trunc = ParseField(mk(21))
	if len(keys) != 20 || !trunc || keys[19].Number != 20 {
		t.Errorf("21: %d %v", len(keys), trunc)
	}
	keys, trunc = ParseField(mk(20) + " O/R#3 https://github.com/o/r/pull/20")
	if len(keys) != 20 || trunc {
		t.Errorf("20 and again: %d %v", len(keys), trunc)
	}
	keys, trunc = ParseField(mk(20) + " O/R#3 o/r#21")
	if len(keys) != 20 || !trunc {
		t.Errorf("20, again, a 21st: %d %v", len(keys), trunc)
	}
	// Mixed URL and short forms are in the order written.
	keys, _ = ParseField("o/r#2 https://github.com/o/r/pull/1 o/r#3")
	if !sameStrings(ids(keys), []string{"o/r#2", "o/r#1", "o/r#3"}) {
		t.Errorf("order: %v", ids(keys))
	}
}

// A huge value is read in bounded time.
func TestParseFieldAttackHuge(t *testing.T) {
	for _, in := range []string{
		strings.Repeat("o/r#1 ", 1<<20),
		strings.Repeat("a", 8<<20),
		strings.Repeat("github.com/", 1<<18),
		strings.Repeat("https://github.com/o/r/pull/", 1<<18),
		strings.Repeat("a/", 1<<20) + "#1",
		strings.Repeat("-", 8<<20),
	} {
		start := time.Now()
		keys, trunc := ParseField(in)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%d bytes took %v", len(in), d)
		}
		if len(keys) > FieldMaxPulls {
			t.Errorf("%d keys", len(keys))
		}
		if len(in) > FieldReadBytes && !trunc {
			t.Errorf("%d bytes not truncated", len(in))
		}
	}
}

// Diff: each once, without case, in the keys' order, each keeping its spelling.
func TestDiffAttack(t *testing.T) {
	k := func(r string, n int) Key { return Key{Repo: r, Number: n} }
	a, b := Diff(nil, nil)
	if a != nil || b != nil {
		t.Errorf("empty: %v %v", a, b)
	}
	a, b = Diff([]Key{k("O/R", 2), k("o/r", 2), k("o/r", 1)}, []Key{k("o/R", 1), k("x/y", 9), k("X/Y", 9), k("x/y", 3)})
	if !sameStrings(ids(a), []string{"o/r#2"}) || a[0].Repo != "O/R" {
		t.Errorf("only linked: %v", a)
	}
	if !sameStrings(ids(b), []string{"x/y#3", "x/y#9"}) || b[1].Repo != "x/y" {
		t.Errorf("only field: %v", b)
	}
	a, b = Diff([]Key{k("O/R", 1)}, []Key{k("o/r", 1)})
	if len(a) != 0 || len(b) != 0 {
		t.Errorf("same: %v %v", a, b)
	}
}

// The limits are the spec's numbers, not only the constants' names.
func TestParseFieldAttackSpecNumbers(t *testing.T) {
	if FieldReadBytes != 4096 || FieldMaxPulls != 20 {
		t.Fatalf("limits %d %d", FieldReadBytes, FieldMaxPulls)
	}
	s := strings.Repeat(" ", 4090) + "o/r#1 o/r#2"
	keys, trunc := ParseField(s)
	if len(keys) != 1 || !trunc {
		t.Errorf("%v %v", ids(keys), trunc)
	}
}
