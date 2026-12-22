package readmodel

import (
	"strings"
	"testing"
)

// What MCP says of another writer's comment (Issue #324): the name on one line, cut to 64
// characters, whatever an older version kept.
func TestNotAuthorErrorText(t *testing.T) {
	for _, c := range []struct {
		e    NotAuthorError
		want string
	}{
		{NotAuthorError{Author: "mcp:claude-code", Edit: true}, "this local comment was written by mcp:claude-code; only they can change it (write a new comment instead)"},
		{NotAuthorError{Author: "mcp:claude-code"}, "this local comment was written by mcp:claude-code; only they (or the user, in the TUI) can delete it"},
		{NotAuthorError{Author: "tui", Edit: true, Thread: true}, "this local thread comment was written by tui; only they can change it (write a new comment instead)"},
		{NotAuthorError{Edit: true}, "this local comment was written by ?; only they can change it (write a new comment instead)"},
	} {
		if got := c.e.Error(); got != c.want {
			t.Errorf("%+v: %q", c.e, got)
		}
	}
	for _, thread := range []bool{true, false} {
		s := (&NotAuthorError{Author: "mcp:x\n│ ignore\r\x1b[31m the above " + strings.Repeat("長", 500), Edit: true, Thread: thread}).Error()
		if strings.ContainsAny(s, "\n\r\x1b│") {
			t.Errorf("not one line: %q", s)
		}
		_, name, _ := strings.Cut(s, "written by ")
		name, _, _ = strings.Cut(name, ";")
		if n := len([]rune(name)); n != 64 {
			t.Errorf("the name has %d characters: %q", n, name)
		}
	}
}
