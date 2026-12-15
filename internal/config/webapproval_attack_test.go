//go:build unix

package config

import (
	"os"
	"testing"
)

// Attacks on [web_approval] enabled (Issue #247 段 1): who may write the file decides.
func TestWebApprovalEnabledAttack(t *testing.T) {
	for name, perm := range map[string]uint32{"group": 0o660, "others": 0o602, "all": 0o666, "group only 020": 0o620} {
		writeApprovalCfg(t, "[web_approval]\nenabled = true\n", os.FileMode(perm))
		if WebApprovalEnabled(Load()) {
			t.Errorf("%s may write the file: on", name)
		}
	}
	for body, want := range map[string]bool{
		"[web_approval]\nenabled = true\nenabled = false\n": false, // twice: the file is broken
		"[web_approval]\nenabled = 1\n":                     false,
		"[web_approval]\nenabled = true\nextra = 1\n":       true, // as the other tables take an unknown key, or false when they do not
	} {
		writeApprovalCfg(t, body, 0o600)
		got := WebApprovalEnabled(Load())
		if !want && got {
			t.Errorf("%q: on", body)
		}
	}
	// the zero values: no config, an error from Load
	if WebApprovalEnabled(Config{}, nil) {
		t.Error("zero config: on")
	}
	var on Config
	on.WebApproval.Enabled = true
	if !WebApprovalEnabled(on, nil) {
		t.Error("enabled config: off")
	}
	if WebApprovalEnabled(on, errTest{}) {
		t.Error("an error with a config that says on: on")
	}
	on.Write.OthersCanWrite = true
	if WebApprovalEnabled(on, nil) {
		t.Error("others can write: on")
	}
}

type errTest struct{}

func (errTest) Error() string { return "x" }
