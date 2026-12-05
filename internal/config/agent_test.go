package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func agentConfig(t *testing.T, toml string) error {
	t.Helper()
	cfg := Default()
	if err := parse([]byte(toml), &cfg); err != nil {
		return err
	}
	return validate(cfg)
}

// [agent] is refused when it is written wrong (Issue #173, design.md 2 章).
func TestAgentConfigRefused(t *testing.T) {
	for _, tc := range []struct{ toml, want string }{
		{"[agent]\ncommand = [\"claude\"]\nexchange_dir = \"/tmp/x\"", "どちらか 1 つ"},
		{"[agent]\ncommand = []", "空です"},
		{"[agent]\ncommand = [\"\"]", "先頭"},
		{"[agent]\ncommand = [\"claude\", \"a\\u0000b\"]", "NUL"},
		{"[agent]\ncommand = [\"./bin/claude\"]", "名前だけ"},
		{"[agent]\ncommand = [\"bin/claude\"]", "名前だけ"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"5s\"", "agent.timeout"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"31m\"", "agent.timeout"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"soon\"", "agent.timeout"},
		{"[agent]\nexchange_dir = \"share/ask\"", "agent.exchange_dir"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"box\", \"claude\", \"-p\"]", "-i が要ります"},
		{"[agent]\ncommand = [\"sbx\", \"--no-input\", \"exec\", \"-it\", \"box\", \"claude\", \"-p\"]", "-t は使えません"},
		{"[agent]\ncommand = [\"/usr/local/bin/sbx\", \"exec\", \"-i\", \"--tty\", \"box\", \"claude\"]", "-t は使えません"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"--interactive=false\", \"box\", \"claude\"]", "-i が要ります"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"-e\", \"-i\", \"box\", \"claude\"]", "-i が要ります"}, // -i is -e's value
	} {
		err := agentConfig(t, tc.toml)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.toml, err, tc.want)
		}
	}
}

func TestAgentConfigAccepted(t *testing.T) {
	for _, toml := range []string{
		"",
		"[agent]\ncommand = [\"claude\", \"-p\", \"--tools\", \"\", \"--strict-mcp-config\"]\ntimeout = \"10s\"",
		"[agent]\ncommand = [\"~/bin/claude\"]\ntimeout = \"30m\"",
		"[agent]\ncommand = [\"/opt/claude\"]",
		"[agent]\nexchange_dir = \"~/share/ask\"",
		"[agent]\ncommand = [\"sbx\", \"--no-input\", \"exec\", \"-i\", \"box\", \"claude\", \"-p\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-ti\", \"box\"]\n", // -t refused below, not here
		"[agent]\ncommand = [\"sbx\", \"exec\", \"--interactive\", \"box\", \"claude\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-e\", \"X=1\", \"-i\", \"box\", \"claude\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"--env=X\", \"-w\", \"/w\", \"-i\", \"box\", \"tool\", \"-t\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-i\", \"box\", \"tool\", \"-t\"]",
		"[agent]\ncommand = [\"sbx\", \"ls\"]",
	} {
		err := agentConfig(t, toml)
		if strings.Contains(toml, "-ti") {
			if err == nil {
				t.Errorf("%s: -t was let through", toml)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", toml, err)
		}
	}
}

// A config.toml that the group can write does not have its command run.
func TestAgentCommandOfWritableConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[agent]\ncommand = [\"claude\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil || len(cfg.Agent.Command) != 1 || cfg.AgentRefused != "" {
		t.Fatalf("own file: %v %+v %q", err, cfg.Agent, cfg.AgentRefused)
	}
	if err := os.Chmod(path, 0o620); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load()
	if err != nil || len(cfg.Agent.Command) != 0 || !strings.Contains(cfg.AgentRefused, "ほかの人が書ける") {
		t.Fatalf("g+w file: %v %+v %q", err, cfg.Agent, cfg.AgentRefused)
	}
}
