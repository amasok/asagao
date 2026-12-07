package outbox

import (
	"slices"
	"testing"
)

// Issue #187: attacks on the separator of an append.

func TestHasAppendedBoundaries(t *testing.T) {
	for _, c := range []struct {
		value, add string
		want       bool
	}{
		{"", "B", false},
		{"A", "", false},
		{"", "", false},
		{"B", "B", true},
		{"A B", "B", true},
		{"A\nB", "B", true},
		{"B\nA", "B", true},
		{"B A", "B", true},
		{"A\nB\nC", "B", true},
		{"A B C", "B", true},
		{"AB", "B", false},    // a part of a word
		{"BA", "B", false},    // a part of a word
		{"ABA", "B", false},   // inside a word
		{"A  B", "B", true},   // two spaces
		{"A\n\nB", "B", true}, // a blank line
		{"A\tB", "B", false},  // a tab is no boundary
		{"A B", "A B", true},  // add with a space
		{"X A B Y", "A B", true},
		{"X A\nB Y", "A B", false}, // add is a text with a space, the value has a newline there
		{"A BB", "B", false},
		{"BB B", "B", true},  // the first match is not a word, the second is
		{"BBB", "BB", false}, // overlapping
		{"BB BB", "BB", true},
		{"A", "A B", false}, // add longer than the value
		{"日本\n語", "語", true},
		{"日本語", "語", false},
		{"A\nB\n", "B", true}, // a trailing newline
		{"\nB", "B", true},    // a leading newline
	} {
		if got := HasAppended(c.value, c.add); got != c.want {
			t.Errorf("HasAppended(%q, %q) = %v; want %v", c.value, c.add, got, c.want)
		}
	}
}

func TestAppendTextSepNewlineEdges(t *testing.T) {
	for _, c := range []struct {
		value, add, sep, want string
		changed               bool
	}{
		{"", "B", "\n", "B", true}, // empty before: no leading newline
		{"", "B", " ", "B", true},
		{"A", "B", "\n", "A\nB", true},
		{"A\n", "B", "\n", "A\n\nB", true}, // a trailing newline stays (no trimming of Asana's value)
		{"A", "B", "", "A B", true},
		{"A", "B", "\r\n", "A B", true}, // anything but a newline is a space
		{"A", "B", "\t", "A B", true},
		{"A", "B", "\n\n", "A B", true},
		{"A\nB", "B", "\n", "A\nB", false},
		{"A B", "B", "\n", "A B", false},
	} {
		got, changed := AppendTextSep(c.value, c.add, c.sep)
		if got != c.want || changed != c.changed {
			t.Errorf("AppendTextSep(%q, %q, %q) = %q, %v; want %q, %v", c.value, c.add, c.sep, got, changed, c.want, c.changed)
		}
	}
}

func TestAppendAllSepsLengths(t *testing.T) {
	adds := []string{"B", "C", "D"}
	for name, c := range map[string]struct {
		seps []string
		want string
	}{
		"none":             {nil, "A B C D"},
		"shorter":          {[]string{"\n"}, "A\nB C D"},
		"equal":            {[]string{"\n", " ", "\n"}, "A\nB C\nD"},
		"longer":           {[]string{"\n", "\n", "\n", "\n", "\n"}, "A\nB\nC\nD"},
		"invalid values":   {[]string{"\t", "x", ""}, "A B C D"},
		"crlf":             {[]string{"\r\n", "\n\n"}, "A B C D"},
		"empty slice":      {[]string{}, "A B C D"},
		"newline then bad": {[]string{"\n", "??"}, "A\nB C D"},
	} {
		got, changed := AppendAllSeps("A", adds, c.seps)
		if got != c.want || !changed {
			t.Errorf("%s: AppendAllSeps = %q, %v; want %q", name, got, changed, c.want)
		}
	}
	// No adds at all: nothing changes, and seps without adds are ignored.
	if got, changed := AppendAllSeps("A", nil, []string{"\n"}); got != "A" || changed {
		t.Errorf("no adds: %q, %v", got, changed)
	}
	// An empty value: the first text has no separator before it.
	if got, _ := AppendAllSeps("", []string{"B", "C"}, []string{"\n", "\n"}); got != "B\nC" {
		t.Errorf("empty value: %q", got)
	}
	// A text there already (set off by either separator) is skipped, the next one is added.
	if got, changed := AppendAllSeps("A\nB", []string{"B", "C"}, []string{" ", "\n"}); got != "A\nB\nC" || !changed {
		t.Errorf("skip: %q, %v", got, changed)
	}
	// The order matters: the second text finds the first.
	if got, _ := AppendAllSeps("A", []string{"B", "B"}, []string{"\n", " "}); got != "A\nB" {
		t.Errorf("same twice: %q", got)
	}
}

func TestFoldAppendSepsShapes(t *testing.T) {
	for name, c := range map[string]struct {
		prev, prevSeps []string
		sep            string
		want           []string
	}{
		"all spaces stay nil":       {[]string{"B"}, nil, " ", nil},
		"all spaces, empty sep":     {[]string{"B"}, nil, "", nil},
		"bad sep is a space":        {[]string{"B"}, []string{"\t"}, "\r\n", nil},
		"newline pads old with sp":  {[]string{"B", "C"}, nil, "\n", []string{" ", " ", "\n"}},
		"old newline kept":          {[]string{"B"}, []string{"\n"}, " ", []string{"\n", " "}},
		"seps shorter than prev":    {[]string{"B", "C"}, []string{"\n"}, " ", []string{"\n", " ", " "}},
		"seps longer than prev":     {[]string{"B"}, []string{"\n", "\n", "\n"}, " ", []string{"\n", " "}},
		"invalid prev sep is space": {[]string{"B"}, []string{"zzz"}, "\n", []string{" ", "\n"}},
		"no prev, newline":          {nil, nil, "\n", []string{"\n"}},
		"no prev, space":            {nil, nil, " ", nil},
	} {
		got := FoldAppendSeps(c.prev, c.prevSeps, c.sep)
		if !slices.Equal(got, c.want) || (c.want == nil) != (got == nil) {
			t.Errorf("%s: FoldAppendSeps = %#v; want %#v", name, got, c.want)
		}
		if got != nil && len(got) != len(c.prev)+1 {
			t.Errorf("%s: length %d, want %d", name, len(got), len(c.prev)+1)
		}
	}
}
