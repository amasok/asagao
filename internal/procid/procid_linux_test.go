package procid

import "testing"

func TestParseStat(t *testing.T) {
	const head, tail = " 1 7 7 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 ", " 0 98765 1000 200 18446744073709551615\n"
	for name, c := range map[string]struct {
		line      string
		start     uint64
		ended, ok bool
	}{
		"runs":                        {"7 (node) S" + head + "11" + tail, 98765, false, true},
		"a name like a state":         {"7 (a) Z 1 (b) Z 1) R" + head + "1" + tail, 98765, false, true},
		"a name with a line end":      {"7 (a\n) Z 1\n) S" + head + "1" + tail, 98765, false, true},
		"a zombie":                    {"7 (node) Z" + head + "1" + tail, 98765, true, true},
		"a zombie, no thread":         {"7 (node) Z" + head + "0" + tail, 98765, true, true},
		"dead":                        {"7 (node) X" + head + "1" + tail, 98765, true, true},
		"only its first thread ended": {"7 (node) Z" + head + "2" + tail, 98765, false, true},
		"cut in the start":            {"7 (node) S" + head + "1 0 987", 0, false, false},
		"cut before it":               {"7 (node) S 1 7", 0, false, false},
		"cut in the name":             {"7 (no", 0, false, false},
		"empty":                       {"", 0, false, false},
		"no numbers":                  {"7 (node) S" + head + "x" + tail, 0, false, false},
	} {
		start, ended, ok := parseStat([]byte(c.line))
		if ok != c.ok || ok && (start != c.start || ended != c.ended) {
			t.Errorf("%s: %d, %v, %v", name, start, ended, ok)
		}
	}
}
