package webctl

import (
	"strings"
	"testing"
)

// ValidPath takes /, /a/<approval ID> and /l/<lane> (Issue #303, design.md 6.3); a lane is
// approval.ValidLane's, so nothing the browser folds (., ..) nor any mark gets in.
func TestValidPathLane(t *testing.T) {
	for _, p := range []string{"/", "/l/prj-a", "/l/a", "/l/A.b_c-1", "/l/" + strings.Repeat("a", 64), "/a/apv_abcdefghijklmnopqrst"} {
		if !ValidPath(p) {
			t.Errorf("ValidPath(%q) = false", p)
		}
	}
	for _, p := range []string{"/l", "/l/", "/l/.", "/l/..", "/l/-x", "/l/.x", "/l/_x", "/l/a b", "/l/a/b", "/l/prj/",
		"/l/%2e%2e", "/l/<script>", "/l/ｐｒｊ", "/l/ prj", "/l/\x1b[31m", "/l/" + strings.Repeat("a", 65), "//l/prj", "/L/prj"} {
		if ValidPath(p) {
			t.Errorf("ValidPath(%q) = true", p)
		}
	}
	if !validURL("http://localhost:53122/l/prj-a?t=abc", "/l/prj-a") || validURL("http://localhost:53122/l/prj-b?t=abc", "/l/prj-a") {
		t.Error("validURL does not bind the URL to its lane's path")
	}
}
