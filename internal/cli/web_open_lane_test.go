//go:build unix

package cli

import (
	"strings"
	"testing"
)

// asagao web open --lane (Issue #303, design.md 6.3): the list of a lane, /l/<lane>.

func TestWebOpenLane(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	runningWeb(t, dir)
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane", "prj-a", "--print-url")
	if code != 0 || out != "http://localhost:53122/l/prj-a?t=tokb\n" {
		t.Fatalf("code %d, stdout %q: %s", code, out, errOut)
	}
	// ASAGAO_LANE is the agent's, not this: the list opens unfiltered
	t.Setenv("ASAGAO_LANE", "prj-b")
	out, errOut, code = runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--print-url")
	if code != 0 || out != "http://localhost:53122/?t=tokc\n" {
		t.Fatalf("with ASAGAO_LANE: code %d, stdout %q: %s", code, out, errOut)
	}
	if spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("spawned %d, browser %v", spawned.Load(), *got)
	}
}

// A lane not of its form, or a lane with an approval ID, is refused (exit code 1): no URL
// is asked for, nothing is started.
func TestWebOpenLaneRefused(t *testing.T) {
	dir, got, spawned := webOpenEnv(t, nil)
	issued := runningWeb(t, dir)
	for _, lane := range []string{"", "a b", strings.Repeat("a", 65), "\x1b[31m", "ｐｒｊ", " prj", ".", "..", "-x", "a/b", "<script>", "%2e%2e"} {
		out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", "--lane", lane, "--print-url")
		if code != 1 || out != "" || !strings.Contains(errOut, "--lane") {
			t.Errorf("%q: code %d, stdout %q: %s", lane, code, out, errOut)
		}
	}
	out, errOut, code := runSplit(t, webWiring(stopped(), new(int)), "web", "open", openID, "--lane", "prj-a", "--print-url")
	if code != 1 || out != "" || !strings.Contains(errOut, "--lane") {
		t.Errorf("with an ID: code %d, stdout %q: %s", code, out, errOut)
	}
	if issued.Load() != 0 || spawned.Load() != 0 || len(*got) != 0 {
		t.Errorf("issued %d, spawned %d, browser %v", issued.Load(), spawned.Load(), *got)
	}
}
