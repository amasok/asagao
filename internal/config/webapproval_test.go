package config

import (
	"runtime"
	"testing"
)

// Issue #247 段 1: [web_approval] enabled turns asagao web on; settings that cannot be read,
// are wrong or someone else can write are read as off (design.md 1 章の 1).
func TestWebApprovalEnabled(t *testing.T) {
	for body, want := range map[string]bool{
		"[web_approval]\nenabled = true\n":     true,
		"[web_approval]\nenabled = false\n":    false,
		"":                                     false,
		"[web_approval]\nenabled = \"true\"\n": false, // wrong type
		"[web_approval]\nenabled = true\n[write]\napproval = 1\n": false, // wrong elsewhere
		"[web_approval\nenabled = true\n":                         false, // broken
	} {
		writeApprovalCfg(t, body, 0o600)
		if got := WebApprovalEnabled(Load()); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		writeApprovalCfg(t, "[web_approval]\nenabled = true\n", 0o660)
		if WebApprovalEnabled(Load()) {
			t.Error("a settings file others can write turned it on")
		}
		writeApprovalCfg(t, "[web_approval]\nenabled = true\n", 0o644)
		if !WebApprovalEnabled(Load()) {
			t.Error("a settings file others can only read is off")
		}
	}
	// no file: off
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if WebApprovalEnabled(Load()) {
		t.Error("no file: on")
	}
}
