package settings

import (
	"path/filepath"
	"slices"
	"testing"
)

// The commands of [agent] and [explain] have a leading ~/ of their first word replaced by
// the home folder, and nothing else (Issue #445: no shell reads the arguments).
func TestExpandedCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	argv := []string{"~/bin/x", "~/pages/{gid}", "~", "{gid}"}
	want := []string{filepath.Join(home, "bin/x"), "~/pages/{gid}", "~", "{gid}"}
	if got := (ExplainConfig{Command: argv}).ExpandedCommand(); !slices.Equal(got, want) {
		t.Errorf("explain: %q, want %q", got, want)
	}
	if got := (AgentConfig{Command: argv}).ExpandedCommand(); !slices.Equal(got, want) {
		t.Errorf("agent: %q, want %q", got, want)
	}
	if argv[0] != "~/bin/x" {
		t.Errorf("the settings were changed: %q", argv)
	}
	plain := []string{"my-explain", "{gid}"}
	if got := (ExplainConfig{Command: plain}).ExpandedCommand(); !slices.Equal(got, plain) {
		t.Errorf("bare name: %q", got)
	}
	if got := (ExplainConfig{}).ExpandedCommand(); got != nil {
		t.Errorf("no command: %q", got)
	}
	t.Setenv("HOME", "")
	if got := (ExplainConfig{Command: argv}).ExpandedCommand(); got != nil {
		t.Errorf("no home: %q", got)
	}
	if got := (ExplainConfig{Command: plain}).ExpandedCommand(); !slices.Equal(got, plain) {
		t.Errorf("no home, bare name: %q", got)
	}
}
