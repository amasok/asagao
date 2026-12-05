package pullreq

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// ParseField reads github.com's pull request URLs and the short form only, each once, and
// nothing that only looks like them (Issue #167).
func TestParseField(t *testing.T) {
	k := func(repo string, n int) Key { return Key{Repo: repo, Number: n} }
	for _, c := range []struct {
		in   string
		want []Key
	}{
		{"https://github.com/o/r/pull/12", []Key{k("o/r", 12)}},
		{"HTTPS://WWW.GitHub.COM/Owner/Repo/pull/12/files", []Key{k("Owner/Repo", 12)}},
		{"http://github.com/o/r/pull/1?x=2 github.com/o/r/pull/2#discussion (https://github.com/o/r/pull/3).", []Key{k("o/r", 1), k("o/r", 2), k("o/r", 3)}},
		{"<https://github.com/o/r/pull/4> [x](https://github.com/o/r/pull/5) \"github.com/o/r/pull/6\" 'github.com/o/r/pull/7'", []Key{k("o/r", 4), k("o/r", 5), k("o/r", 6), k("o/r", 7)}},
		{"o/r#12, O/R#12; o/R#13 Owner/Repo#12", []Key{k("o/r", 12), k("o/R", 13), k("Owner/Repo", 12)}},
		{"https://github.com/o/r/pull/007", []Key{k("o/r", 7)}},
		{"https://github.com/o/r.js/pull/1 a-b/c_d.e#2", []Key{k("o/r.js", 1), k("a-b/c_d.e", 2)}},
		// look-alikes
		{"https://github.com.example.net/o/r/pull/1", nil},
		{"https://evilgithub.com/o/r/pull/2", nil},
		{"https://x.github.com/o/r/pull/3", nil},
		{"https://evil.example/github.com/o/r/pull/4", nil},
		{"https://evil.example/?u=github.com/o/r/pull/5", nil},
		{"xhttps://github.com/o/r/pull/6", nil},
		{"https://github.com/o/r/issues/14 #14 o#1 https://github.example.com/o/r/pull/1", nil},
		{"https://github.com/o/r/pull/12x https://github.com/o/r/pull/12_ o/r#3x", nil},
		{"https://github.com/o/r/pull/0 o/r#0 o/r#000", nil},
		{"https://github.com/o/r/pull/12345678901 o/r#12345678901", nil},
		{"https://github.com/o/./pull/1 https://github.com/o/../pull/2 o/..#3", nil},
		{"https://github.com/" + strings.Repeat("a", 40) + "/r/pull/1", nil},
		{"x.o/r#1 x/o/r#2 x_o/r#3 https://github.com/o/r#4", nil},
		{"https://github.com/o/r/pull/9999999999", []Key{k("o/r", 9999999999)}},
		{"https://github.com/o/r/pull/5\x1b[31m\x07", []Key{k("o/r", 5)}},
	} {
		got, truncated := ParseField(c.in)
		if !reflect.DeepEqual(got, c.want) || truncated {
			t.Errorf("ParseField(%q) = %v %v, want %v", c.in, got, truncated, c.want)
		}
	}
}

// The value is read up to FieldReadBytes, cut at a separator (never inside a URL), and
// FieldMaxPulls pull requests: past either, it is truncated.
func TestParseFieldLimits(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	// a URL ending right at the limit is read whole; one across it is not read.
	at := strings.Repeat(" ", FieldReadBytes-len(url)) + url
	if got, tr := ParseField(at + " "); len(got) != 1 || !tr {
		t.Errorf("ending at the limit: %v %v", got, tr)
	}
	across := strings.Repeat(" ", FieldReadBytes-len(url)+2) + url
	if got, tr := ParseField(across); len(got) != 0 || !tr {
		t.Errorf("across the limit: %v %v", got, tr)
	}
	if got, tr := ParseField(strings.Repeat("x", FieldReadBytes+1)); len(got) != 0 || !tr {
		t.Errorf("no separator: %v %v", got, tr)
	}
	if got, tr := ParseField(at); len(got) != 1 || tr {
		t.Errorf("exactly the limit: %v %v", got, tr)
	}
	var many []string
	for i := 1; i <= FieldMaxPulls+1; i++ {
		many = append(many, fmt.Sprintf("o/r#%d", i))
	}
	got, tr := ParseField(strings.Join(many[:FieldMaxPulls], " ") + " o/r#1 O/R#2")
	if len(got) != FieldMaxPulls || tr {
		t.Errorf("20 (and the same twice): %d %v", len(got), tr)
	}
	got, tr = ParseField(strings.Join(many, " "))
	if len(got) != FieldMaxPulls || !tr || got[FieldMaxPulls-1].Number != FieldMaxPulls {
		t.Errorf("21: %d %v", len(got), tr)
	}
}

// Diff compares without case, keeps each side's spelling and sorts by key.
func TestDiff(t *testing.T) {
	linked := []Key{{"o/r", 3}, {"Owner/Repo", 12}, {"a/b", 1}}
	field := []Key{{"owner/repo", 12}, {"Z/z", 1}, {"o/r", 2}}
	ol, of := Diff(linked, field)
	if !reflect.DeepEqual(ol, []Key{{"a/b", 1}, {"o/r", 3}}) || !reflect.DeepEqual(of, []Key{{"o/r", 2}, {"Z/z", 1}}) {
		t.Errorf("Diff = %v %v", ol, of)
	}
	if got := (Key{"Owner/Repo", 12}).URL(); got != "https://github.com/Owner/Repo/pull/12" {
		t.Errorf("URL = %s", got)
	}
	if got := (Key{"Owner/Repo", 12}).ID(); got != "owner/repo#12" {
		t.Errorf("ID = %s", got)
	}
}
