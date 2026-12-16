package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The value given never shows in the error, in either language nor with --json, and the
// store is not opened (Issue #281).
func TestStartArgsAttackNoValueInOutput(t *testing.T) {
	for _, args := range [][]string{
		{"--json", "--project", "SECRET\x1b[31m"},
		{"--json", "--task", "SECRETたすく"},
		{"--json", "--view", "SECRET", "--project", " "},
		{"--json", "--task", "local:SECRET"},
		{"--json", "--task", "https://app.asana.com/0/1/SECRET"},
		{"--task", "gh:new:SECRET"},
		{"--view", "SECRETonly"},
		{"--project", strings.Repeat("SECRET", 60)},
	} {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		stdout, stderr, err := runCLISplit(t, args...)
		if err == nil {
			t.Errorf("%q: no error", args)
			continue
		}
		all := stdout + stderr + i18n.Message(i18n.Ja, err) + i18n.Message(i18n.En, err) + err.Error()
		if strings.Contains(all, "SECRET") || strings.Contains(all, "\x1b") {
			t.Errorf("%q: value in output: %q", args, all)
		}
	}
}

// Boundary of the size: 256 bytes pass the check, 257 do not.
func TestStartArgsAttackSizeBoundary(t *testing.T) {
	_, _, err := startParsed(t, "--project", strings.Repeat("a", 256))
	if err != nil {
		t.Errorf("256 bytes: %v", err)
	}
	_, _, err = startParsed(t, "--project", strings.Repeat("a", 257))
	if err == nil {
		t.Errorf("257 bytes passed")
	}
	// a task of 257 bytes
	_, _, err = startParsed(t, "--task", "desk:"+strings.Repeat("a", 252))
	if err == nil {
		t.Errorf("257-byte task passed")
	}
}
