package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Issue #315 (design.md 7 章): a tool's lane argument that is not a lane (control
// characters, a newline, 65 characters, "..", full-width) never reaches a row: the call is
// refused or its row has no lane, and the server's good lane is not put in its place
// unchecked.
func TestLocalActivityBadLaneArgumentNotKept(t *testing.T) {
	s, _, _ := approvalServer(t)
	s.RequireApproval = false
	s.Lane = "prj-b"
	cs := connectAsEn(t, s, "claude-code")
	for _, lane := range []string{"../x", "a\nb", "bad\x1b[31m", strings.Repeat("a", 65), "ａｂｃ", "-a", ".."} {
		var w WriteOutput
		res := call(t, cs, "create_task", map[string]any{"name": "手元", "local_only": true, "lane": lane}, &w)
		var p app.LocalActivityPage
		mustCall(t, cs, "list_local_activity", map[string]any{}, &p)
		for _, it := range p.Items {
			if strings.ContainsAny(it.Lane, "\x1b\n./ ") || len(it.Lane) > 64 {
				t.Errorf("lane %q (error %v): row has lane %q", lane, res.IsError, it.Lane)
			}
			if it.Lane != "" && it.Lane != "prj-b" {
				t.Errorf("lane %q (error %v): row has a lane that was not given: %+v", lane, res.IsError, it)
			}
		}
	}
}
