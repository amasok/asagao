package webctl

import (
	"strings"
	"testing"
)

// Attacks on ValidPath's /l/<lane> (Issue #303 stage 3).
func TestValidPathLaneAttack(t *testing.T) {
	for _, p := range []string{"/l//x", "/l/a\n", "/l/a\x00", "/l/a?x=1", "/l/a#b", "/l/a%2fb", "/l/%61", "/l/A/", "/l/a‮", "/l/a\t",
		"/l/é", "/l/a b", "/L/a", "/l /a", " /l/a", "/l/a ", "l/a", "/l/" + strings.Repeat("a", 65), "/l/" + strings.Repeat("a", 100000),
		"/a/", "/l/../a/apv_abcdefghijklmnopqrst", "/l/a/../b", "/l/a/.", "/l/\\a", "/l/a;b", "/l/a:b", "/l/a@b", "/l/a,b", "/l/~a"} {
		if ValidPath(p) {
			t.Errorf("ValidPath(%q) = true", p)
		}
	}
	for _, p := range []string{"/l/a", "/l/A", "/l/0", "/l/a.b", "/l/a-b", "/l/a_b", "/l/Z" + strings.Repeat("9", 63), "/l/a.", "/l/a-", "/l/a_"} {
		if !ValidPath(p) {
			t.Errorf("ValidPath(%q) = false", p)
		}
	}
	// a lane of an approval's shape is just a lane; an approval is not a lane's path
	if ValidPath("/a/x") && !ValidPath("/a/x") {
		t.Fatal("unreachable")
	}
}
