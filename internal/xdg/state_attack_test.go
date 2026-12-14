package xdg

import (
	"path/filepath"
	"testing"
)

// StateDir and RuntimeDir (Issue #247 段 4): a relative or empty XDG_RUNTIME_DIR is not used.
func TestAttackStateAndRuntimeDir(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/xs")
	if got := StateDir(); got != "/tmp/xs/asagao" {
		t.Errorf("StateDir = %s", got)
	}
	t.Setenv("XDG_STATE_HOME", "")
	if got := StateDir(); filepath.Base(filepath.Dir(got)) != "state" {
		t.Errorf("default StateDir = %s", got)
	}
	for _, v := range []string{"", "run", "../run", "./run"} {
		t.Setenv("XDG_RUNTIME_DIR", v)
		if got := RuntimeDir(); got != "" {
			t.Errorf("XDG_RUNTIME_DIR=%q gave %s", v, got)
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", "/tmp/xr/../xr/")
	if got := RuntimeDir(); got != "/tmp/xr/asagao" {
		t.Errorf("RuntimeDir = %s", got)
	}
}
