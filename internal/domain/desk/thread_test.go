package desk

import "testing"

func TestOneLineAndClientName(t *testing.T) {
	for in, want := range map[string]string{
		"claude-code":            "claude-code",
		"  a\nb\tc │ d\r\n":      "a b c d",
		"│":                      "",
		"evil\nあなた  12/03 15:04": "evil あなた 12/03 15:04",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ByMCPClient("x\n│y"); got != "mcp:x y" {
		t.Errorf("ByMCPClient = %q", got)
	}
	if got := ByMCPClient(" \n│ "); got != ByMCP {
		t.Errorf("ByMCPClient of nothing = %q", got)
	}
}

func TestAnchorAndRights(t *testing.T) {
	for g, want := range map[string]bool{
		"1209876543210": true, "t1": true, "": false, "desk:abc": false, "local:1": false, "gh:PVTI_1": false, "1/2": false,
	} {
		if IsAnchor(g) != want {
			t.Errorf("IsAnchor(%q) = %v", g, !want)
		}
	}
	agent := ByMCPClient("claude-code")
	if !CanEditComment(agent, agent) || CanEditComment(ByTUI, agent) || CanEditComment(ByMCPClient("codex"), agent) {
		t.Error("only who wrote a comment edits it")
	}
	if !CanDeleteComment(agent, agent) || !CanDeleteComment(ByTUI, agent) || CanDeleteComment(ByCLIAgent, agent) {
		t.Error("who wrote it and the user delete it")
	}
}
