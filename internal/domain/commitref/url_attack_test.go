package commitref

import (
	"strings"
	"testing"
)

// Issue #239 attack: what must not be read as an Asana URL.
func TestURLAttackRejected(t *testing.T) {
	const ok = "https://app.asana.com/0/1111/2222"
	bad := map[string]string{
		"http":              "http://app.asana.com/0/1111/2222",
		"upper scheme":      "HTTPS://app.asana.com/0/1111/2222",
		"upper host":        "https://APP.ASANA.COM/0/1111/2222",
		"subdomain prefix":  "https://evil.app.asana.com/0/1111/2222",
		"host suffix":       "https://app.asana.com.evil.example/0/1111/2222",
		"userinfo":          "https://app.asana.com@evil.example/0/1111/2222",
		"userinfo2":         "https://user@app.asana.com/0/1111/2222",
		"port":              "https://app.asana.com:8443/0/1111/2222",
		"port443":           "https://app.asana.com:443/0/1111/2222",
		"backslash":         "https://app.asana.com\\0/1111/2222",
		"percent path":      "https://app.asana.com/%30/1111/2222",
		"percent digit":     "https://app.asana.com/0/1111/%32222",
		"letters in gid":    "https://app.asana.com/0/1111/22a22",
		"empty gid":         "https://app.asana.com/0/1111/",
		"negative":          "https://app.asana.com/0/1111/-2",
		"too long gid":      "https://app.asana.com/0/1111/" + strings.Repeat("9", 33),
		"newline inside":    ok + "\nhttps://evil.example/",
		"newline in query":  ok + "?a=1\nb=2",
		"CR in query":       ok + "?a=1\rb",
		"tab in query":      ok + "?a=1\tb",
		"NUL":               ok + "\x00",
		"NUL in query":      ok + "?a\x00b",
		"space in query":    ok + "?a b",
		"text before":       "see " + ok,
		"text after":        ok + " please",
		"two urls":          ok + " " + ok,
		"non-ascii query":   ok + "?x=é",
		"zero width":        ok + "​",
		"path after f":      "https://app.asana.com/0/1111/2222/f/extra",
		"double slash":      "https://app.asana.com//0/1111/2222",
		"dot segment":       "https://app.asana.com/0/../0/1111/2222",
		"over limit":        ok + "?" + strings.Repeat("a", MaxURLBytes),
		"empty":             "",
		"only spaces":       "   ",
		"gid only":          "2222",
		"other path":        "https://app.asana.com/admin/1111/2222",
		"new form no task":  "https://app.asana.com/1/9999/2222",
		"new form letters":  "https://app.asana.com/1/abc/task/2222",
		"new form no ws":    "https://app.asana.com/1/task/2222",
		"fragment control":  ok + "#a\x7f",
		"fragment c1":       ok + "#a\u0085b",
		"path trailing dot": ok + ".",
	}
	for name, in := range bad {
		if g, ok := TaskGIDFromURL(in); ok {
			t.Errorf("%s: TaskGIDFromURL(%q) = %q", name, in, g)
		}
	}
	badProject := map[string]string{
		"host suffix": "https://app.asana.com.evil.example/0/1111",
		"userinfo":    "https://app.asana.com@evil.example/0/1111",
		"newline":     "https://app.asana.com/0/1111\nx",
		"port":        "https://app.asana.com:1/0/1111",
		"task view":   "https://app.asana.com/1/9999/project/1111/task/2222",
		"percent":     "https://app.asana.com/0/%31111",
		"upper view":  "https://app.asana.com/0/1111/LIST",
		"long view":   "https://app.asana.com/1/9999/project/1111/" + strings.Repeat("a", 33),
		"text":        "go to https://app.asana.com/0/1111",
	}
	for name, in := range badProject {
		if g, ok := ProjectGIDFromURL(in); ok {
			t.Errorf("project %s: ProjectGIDFromURL(%q) = %q", name, in, g)
		}
	}
}

// The length limit is on the argument as given: exactly the limit is read, one more is not.
func TestURLAttackLengthBoundary(t *testing.T) {
	base := "https://app.asana.com/0/1111/2222?"
	exact := base + strings.Repeat("a", MaxURLBytes-len(base))
	if len(exact) != MaxURLBytes {
		t.Fatalf("len %d", len(exact))
	}
	if g, ok := TaskGIDFromURL(exact); !ok || g != "2222" {
		t.Errorf("exactly %d bytes: %q %v", MaxURLBytes, g, ok)
	}
	if _, ok := TaskGIDFromURL(exact + "a"); ok {
		t.Errorf("%d bytes read", MaxURLBytes+1)
	}
	// padding of spaces counts too: a huge argument is refused before it is trimmed
	if _, ok := TaskGIDFromURL(strings.Repeat(" ", MaxURLBytes) + "https://app.asana.com/0/1/2"); ok {
		t.Errorf("padded over the limit was read")
	}
}

// A URL that is accepted yields only digits: no part of the rest leaks into the gid.
func TestURLAttackGIDIsDigits(t *testing.T) {
	for _, in := range []string{
		"https://app.asana.com/0/1111/2222?x=9999",
		"https://app.asana.com/0/1111/2222#/0/1/3333",
		"https://app.asana.com/1/9999/project/1111/task/2222?focus=true&x=https://evil.example/",
		"\n\thttps://app.asana.com/0/1111/2222\n",
		"https://app.asana.com/0/1111/2222/f?x#y",
	} {
		g, ok := TaskGIDFromURL(in)
		if !ok || g != "2222" {
			t.Errorf("TaskGIDFromURL(%q) = %q, %v", in, g, ok)
		}
	}
}
