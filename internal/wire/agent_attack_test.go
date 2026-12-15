package wire

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// The attack tests of Issue #173 stage 1: wire.Asker's refusals.

func TestAskerAttackRefusals(t *testing.T) {
	if _, err := Asker(settings.Config{}, false); !errors.Is(err, ErrNoAgent) {
		t.Errorf("no [agent]: %v", err)
	}
	// Written by someone else: the reason is the settings'.
	refused := settings.Config{AgentRefused: "設定ファイルをほかの人が書けるので [agent] command を使いません"}
	if _, err := Asker(refused, false); err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") {
		t.Errorf("refused: %v", err)
	}
	// Refused wins even if something is left in the command or the folder.
	refused.Agent = settings.AgentConfig{Command: []string{"claude"}, ExchangeDir: "/x"}
	if a, err := Asker(refused, false); err == nil || a != nil {
		t.Errorf("refused with a command: %v %v", a, err)
	}
	// Only the shared folder: its Asker, which checks the folder for each question and
	// calls it by the setting's name.
	missing := filepath.Join(t.TempDir(), "missing")
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: missing}}, false)
	if err != nil || a == nil {
		t.Fatalf("exchange_dir only: %v %v", a, err)
	}
	if _, err := a.Ask(context.Background(), "q"); err == nil || !strings.Contains(err.Error(), "[agent] exchange_dir のフォルダ") {
		t.Errorf("exchange_dir missing: %v", err)
	}
	// A command is the Asker.
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"claude", "-p"}, Timeout: "1m"}}, false); err != nil || a == nil {
		t.Errorf("command: %v %v", a, err)
	}
	// An empty (non-nil) command is no command.
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{}}}, false); a != nil || !errors.Is(err, ErrNoAgent) {
		t.Errorf("empty command: %v %v", a, err)
	}
}

func TestAskerAttackNoHomeForTilde(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"~/bin/claude"}}}, false)
	if a != nil || err == nil || !strings.Contains(err.Error(), "展開できません") {
		t.Errorf("%v %v", a, err)
	}
	// A command without ~ does not need a home folder.
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"claude"}}}, false); a == nil || err != nil {
		t.Errorf("%v %v", a, err)
	}
}

func TestAgentConfigAttackHelpers(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	c := settings.AgentConfig{Command: []string{"~/bin/x", "~/arg"}}
	got := c.ExpandedCommand()
	if got[0] != "/home/someone/bin/x" || got[1] != "~/arg" || c.Command[0] != "~/bin/x" {
		t.Errorf("expanded %v (original %v)", got, c.Command)
	}
	for tm, want := range map[string]string{"": "5m0s", "10s": "10s", "30m": "30m0s", "9s": "5m0s", "31m": "5m0s", "junk": "5m0s", "-1m": "5m0s"} {
		if d := (settings.AgentConfig{Timeout: tm}).TimeoutDuration(); d.String() != want {
			t.Errorf("timeout %q = %v, want %s", tm, d, want)
		}
	}
}
