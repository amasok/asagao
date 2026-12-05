package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The attack tests of Issue #173 stage 1 (design.md 2 章): [agent] read from config.toml.

func TestAgentAttackSbxVariants(t *testing.T) {
	refused := map[string]string{
		`["sbx", "exec", "box"]`: "-i が要ります",
		`["sbx"]`:                "", // not exec: nothing is known
		`["sbx", "exec"]`:        "-i が要ります",
		`["sbx", "exec", "-t", "-i", "box", "x"]`:                     "-t は使えません",
		`["sbx", "exec", "-it", "box", "x"]`:                          "-t は使えません",
		`["sbx", "exec", "--tty", "-i", "box"]`:                       "-t は使えません",
		`["sbx", "exec", "--tty=true", "-i", "box"]`:                  "-t は使えません",
		`["sbx", "exec", "-i", "--tty=1", "box"]`:                     "-t は使えません",
		`["sbx", "exec", "--interactive=false", "-t", "box"]`:         "-t は使えません",
		`["sbx", "exec", "--interactive=0", "box", "x"]`:              "-i が要ります",
		`["sbx", "exec", "-w", "-i", "box", "x"]`:                     "-i が要ります", // -i is -w's value
		`["sbx", "exec", "--workdir", "-i", "box", "x"]`:              "-i が要ります",
		`["sbx", "exec", "--user", "-i", "box", "x"]`:                 "-i が要ります",
		`["sbx", "exec", "--env-file", "-i", "box", "x"]`:             "-i が要ります",
		`["sbx", "exec", "--detach-keys", "-i", "box", "x"]`:          "-i が要ります",
		`["/usr/local/bin/sbx", "exec", "box", "x"]`:                  "-i が要ります",
		`["sbx", "-D", "--no-input", "exec", "-i", "-t", "box", "x"]`: "-t は使えません",
	}
	for argv, want := range refused {
		err := agentConfig(t, "[agent]\ncommand = "+argv)
		if want == "" {
			if err != nil {
				t.Errorf("%s: %v", argv, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", argv, err, want)
		}
	}
	for _, argv := range []string{
		`["sbx", "exec", "-i", "box", "claude", "-p", "-t"]`,
		`["sbx", "exec", "-i", "--", "box", "claude", "-t"]`,
		`["sbx", "exec", "-i", "box", "--tty"]`,
		`["sbx", "exec", "-ie", "A=1", "box", "x"]`,
		`["sbx", "exec", "--interactive=true", "--env", "A=1", "box", "x"]`,
		`["sbx", "exec", "--tty=false", "-i", "box", "x"]`,
		`["sbx", "exec", "-i", "--interactive=false", "-i", "box", "x"]`,
		`["sbx", "exec", "-u", "root", "-w", "/w", "-i", "box", "x"]`,
		`["sbx", "--no-input", "exec", "-i", "box", "claude", "-p"]`,
		`["not-sbx", "exec", "box"]`,
		`["/opt/sbx/bin/sbx", "exec", "-i", "box"]`,
	} {
		if err := agentConfig(t, "[agent]\ncommand = "+argv); err != nil {
			t.Errorf("%s: %v", argv, err)
		}
	}
}

func TestAgentAttackTimeoutBounds(t *testing.T) {
	ok := []string{"10s", "30m", "1m", "5m", "1800s", "0.5m", "10s1ms", "29m59s"}
	bad := []string{"9s", "9.999s", "30m1s", "31m", "0", "0s", "-5m", "1h", "5", "5 m", "5min", "1e3s", "", "inf"}
	for _, v := range ok {
		if err := agentConfig(t, "[agent]\ncommand = [\"claude\"]\ntimeout = \""+v+"\""); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range bad {
		err := agentConfig(t, "[agent]\ncommand = [\"claude\"]\ntimeout = \""+v+"\"")
		if v == "" { // not set: the default
			if err != nil {
				t.Errorf("empty: %v", err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestAgentAttackWrongTypes(t *testing.T) {
	for _, toml := range []string{
		"[agent]\ncommand = \"claude -p\"",                            // a string for the shell: never
		"[agent]\ncommand = [1, 2]",                                   // not strings
		"[agent]\ncommand = [[\"a\"]]",                                // nested
		"[agent]\ntimeout = 300",                                      // a number
		"[agent]\nexchange_dir = 5",                                   // not a path
		"agent = \"claude\"",                                          // not a table
		"[agent]\ncommand = [\"claude\"]\n[agent]\ncommand = [\"x\"]", // twice
	} {
		if err := agentConfig(t, toml); err == nil {
			t.Errorf("%q accepted", toml)
		}
	}
}

func TestAgentAttackCommandWords(t *testing.T) {
	for _, tc := range []struct {
		toml string
		ok   bool
	}{
		{`["claude", "-p", ""]`, true}, // an empty later word is the user's
		{`["claude", " "]`, true},
		{`[" "]`, false},
		{`["~/"]`, false},
		{`["~/bin/x"]`, true},
		{`["~x"]`, true},
		{`["../claude"]`, false},
		{`["a/b"]`, false},
		{`["/"]`, true},
		{`["claude", "a\u0000"]`, false},
		{`["cla\u0000ude"]`, false},
	} {
		err := agentConfig(t, "[agent]\ncommand = "+tc.toml)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", tc.toml, err, tc.ok)
		}
	}
	for _, d := range []string{"~/x", "/abs/x", "/"} {
		if err := agentConfig(t, "[agent]\nexchange_dir = \""+d+"\""); err != nil {
			t.Errorf("exchange_dir %q: %v", d, err)
		}
	}
	for _, d := range []string{"x", "./x", "../x", "a\\u0000b", "~x"} {
		if err := agentConfig(t, "[agent]\nexchange_dir = \""+d+"\""); err == nil {
			t.Errorf("exchange_dir %q accepted", d)
		}
	}
}

// config.toml that others can write: a command is not used, with every combination of the
// group and other write bits; the read bits do not matter; an exchange_dir is not refused.
func TestAgentAttackWritableModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	for _, tc := range []struct {
		mode    os.FileMode
		refused bool
	}{
		{0o600, false}, {0o640, false}, {0o644, false}, {0o400, false}, {0o700, false},
		{0o620, true}, {0o602, true}, {0o660, true}, {0o666, true}, {0o622, true}, {0o672, true},
	} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := FilePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("[agent]\ncommand = [\"claude\", \"-p\"]\ntimeout = \"1m\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, tc.mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("%o: %v", tc.mode, err)
		}
		if tc.refused {
			if len(cfg.Agent.Command) != 0 || !strings.Contains(cfg.AgentRefused, "ほかの人が書ける") {
				t.Errorf("%o: command %v refused %q", tc.mode, cfg.Agent.Command, cfg.AgentRefused)
			}
		} else if len(cfg.Agent.Command) != 2 || cfg.AgentRefused != "" {
			t.Errorf("%o: command %v refused %q", tc.mode, cfg.Agent.Command, cfg.AgentRefused)
		}
		if cfg.Agent.Timeout != "1m" {
			t.Errorf("%o: the rest of [agent] was dropped: %+v", tc.mode, cfg.Agent)
		}
	}
}

// The exchange folder is not the command: a group-writable file with only exchange_dir, or
// no [agent], is not refused.
func TestAgentAttackWritableWithoutCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	for _, body := range []string{"[agent]\nexchange_dir = \"/tmp/x\"\n", "", "[github]\nprojects = []\n"} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := FilePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o666); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load()
		if err != nil || cfg.AgentRefused != "" {
			t.Errorf("%q: %v %q", body, err, cfg.AgentRefused)
		}
	}
	// No file at all.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if cfg, err := Load(); err != nil || cfg.AgentRefused != "" || cfg.Agent.Command != nil {
		t.Errorf("no file: %v %+v", err, cfg.Agent)
	}
}

// A bad [agent] fails Load (it is not silently dropped).
func TestAgentAttackLoadFailsOnBadAgent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"[agent]\ncommand = []\n", "[agent]\ncommand = [\"a\"]\nexchange_dir = \"/x\"\n"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Errorf("%q loaded", body)
		}
	}
}
