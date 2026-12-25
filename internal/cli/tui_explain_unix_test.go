//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// What the TUI gets of [explain] (tuiExplain; explain-command design.md 1.2 章).
func TestTUIExplainDeps(t *testing.T) {
	a := &app{wiring: testWiring()}
	if d := a.tuiExplain(); d.Start != nil || d.Refused || d.Name != "" {
		t.Errorf("without [explain]: %+v", d)
	}

	// others can write config.toml (config.Load empties the command and says why)
	a.cfg = settings.Config{ExplainRefused: "why"}
	if d := a.tuiExplain(); d.Start != nil || !d.Refused {
		t.Errorf("refused: %+v", d)
	}

	dir := t.TempDir()
	ran, script := filepath.Join(dir, "ran"), filepath.Join(dir, "my-explain")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$1\" >> "+ran+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.cfg = settings.Config{Explain: settings.ExplainConfig{Command: []string{script, "{gid}"}}}
	d := a.tuiExplain()
	if d.Start == nil || d.Refused || d.Name != "my-explain" {
		t.Fatalf("with a command: %+v", d)
	}
	run, err := d.Start("1210512345678901")
	if err != nil {
		t.Fatal(err)
	}
	if res := <-run.Done; res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := strings.TrimSpace(ranFor(t, ran)); got != "1210512345678901" {
		t.Errorf("the command got %q", got)
	}
}
