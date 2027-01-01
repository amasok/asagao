package cli

import (
	"fmt"
	"testing"
)

// A comment pasted with characters that have no width is kept as it is read back, and one
// sent again is still known as written.
func TestChromeAddCommentWithoutWidth(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	for i := range 2 {
		if code := addComment(t, testWiring(), "", commentJSON(commentTask, "\ufeffは\u200bい", 0, "")); code != "" {
			t.Fatalf("time %d: %s", i+1, code)
		}
	}
	if _, texts := chromeComments(t, c.dbPath, commentTask); fmt.Sprintf("%q", texts) != `["はい"]` {
		t.Errorf("comments %q", texts)
	}
}
