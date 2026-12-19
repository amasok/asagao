//go:build unix

package cli

import (
	"strings"
	"testing"
)

// Attacks on asagao web open --lane (Issue #303 stage 3, design.md 6.3).

// The root's --lane is persistent and web open has a --lane of its own: whichever way it is
// written, the value of web open's own flag wins for the path; the root's reaches nothing
// of the list. Neither may crash or silently drop the filter.
func TestWebOpenLaneAttackRootFlag(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	runningWeb(t, dir)
	// before the subcommand: asagao --lane X web open: cobra gives it to the same flag
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "--lane", "prj-root", "web", "open", "--print-url")
	t.Logf("root --lane before: code %d out %q err %q", code, out, errOut)
	if code == 0 && out != "" && !strings.Contains(out, "/l/prj-root?t=") && !strings.Contains(out, "/?t=") {
		t.Errorf("unexpected URL %q", out)
	}
	// a bad root lane is refused or ignored, never turned into a URL path
	out, errOut, code = runSplit(t, webWiring(stopped(), new(int)), "--lane", "a b", "web", "open", "--print-url")
	if code == 0 && strings.Contains(out, "a b") || strings.Contains(out, "a%20b") {
		t.Errorf("a bad root lane is in the URL: %q (%s)", out, errOut)
	}
	// both: the last wins and the URL is of a valid lane only
	out, errOut, code = runSplit(t, webWiring(stopped(), new(int)), "--lane", "prj-root", "web", "open", "--lane", "prj-own", "--print-url")
	if code != 0 || !strings.Contains(out, "/l/prj-own?t=") {
		t.Errorf("both: code %d out %q err %q", code, out, errOut)
	}
	if spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("spawned %d, browser %v", spawned.Load(), *got)
	}
}

// Boundary of the length and of the first character; the refusal is exit code 1 and does
// not ask the running web for a URL.
func TestWebOpenLaneAttackBoundary(t *testing.T) {
	dir, _, spawned := webOpenEnv(t, nil)
	issued := runningWeb(t, dir)
	for _, lane := range []string{strings.Repeat("a", 64), "A", "0", "a.b_c-d", "a."} {
		out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane", lane, "--print-url")
		if code != 0 || !strings.Contains(out, "/l/"+lane+"?t=") {
			t.Errorf("%q: code %d out %q err %q", lane, code, out, errOut)
		}
	}
	n := issued.Load()
	for _, lane := range []string{strings.Repeat("a", 65), "_a", "a\n", "a\x00", "a?b=1", "a#b", "a%2fb", "a\\b", "é", "a\t"} {
		out, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane", lane, "--print-url")
		if code != 1 || out != "" {
			t.Errorf("%q: code %d out %q", lane, code, out)
		}
	}
	if issued.Load() != n || spawned.Load() != 0 {
		t.Errorf("a URL was asked for a bad lane: issued %d -> %d, spawned %d", n, issued.Load(), spawned.Load())
	}
}

// --lane= (given, empty) is refused, not the same as no --lane; and with the browser (no
// --print-url) the opened URL is the lane's.
func TestWebOpenLaneAttackEmptyAndBrowser(t *testing.T) {
	dir, got, _ := webOpenEnv(t, nil)
	runningWeb(t, dir)
	out, _, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane=")
	if code != 1 || out != "" || len(*got) != 0 {
		t.Errorf("--lane= : code %d out %q browser %v", code, out, *got)
	}
	_, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane", "prj-a")
	if code != 0 || len(*got) != 1 || !strings.Contains((*got)[0], "/l/prj-a?t=") {
		t.Errorf("browser: code %d %v %s", code, *got, errOut)
	}
}
