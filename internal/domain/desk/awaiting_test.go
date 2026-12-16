package desk

import "testing"

// Issue #282: the rule of a task awaiting the user's reply (design 2 章).
func TestAwaitingReplyRule(t *testing.T) {
	for _, c := range []struct {
		by, source string
		copied     bool
		counts     bool
	}{
		{"mcp:claude-code", "", false, true},
		{ByTUI, "", false, true},
		{BySystem, "", false, false},
		{"mcp:claude-code", "someone", false, false},
		{"mcp:claude-code", "", true, false},
	} {
		if got := CountsForReply(c.by, c.source, c.copied); got != c.counts {
			t.Errorf("CountsForReply(%q, %q, %v) = %v", c.by, c.source, c.copied, got)
		}
	}
	for by, want := range map[string]bool{ByTUI: false, ByCLI: false, ByCLIAgent: true, ByMCP: true, "mcp:x": true, BySystem: false, "": false} {
		if AwaitsReply(by) != want {
			t.Errorf("AwaitsReply(%q) = %v", by, !want)
		}
	}
	// a sent comment counts as who sent it; one never sent (or returned) as its writer
	if ReplyBy("mcp:x", ByTUI) != ByTUI || ReplyBy("mcp:x", "mcp:x") != "mcp:x" || ReplyBy("mcp:x", "") != "mcp:x" {
		t.Error("ReplyBy")
	}
	// an MCP client cannot name itself the user (design 5.4)
	if by := ByMCPClient("tui"); by != "mcp:tui" || !AwaitsReply(by) {
		t.Errorf("ByMCPClient(tui) = %q", by)
	}
}
