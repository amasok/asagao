package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The limit of a word is in bytes, not in characters; other ways to write the table give
// the same advice for a string.
func TestAttackExplainConfig(t *testing.T) {
	for _, tc := range []struct{ toml, want string }{
		{"[explain]\ncommand = " + tomlArray("x", "{gid}"+strings.Repeat("あ", 340)), "explain.command: 長すぎます"},
		{"[explain]\ncommand = " + tomlArray("/"+strings.Repeat("a", 1024), "{gid}"), "explain.command: 長すぎます"},
		{`explain.command = "x {gid}"`, "explain.command: 配列で書いてください"},
		{`explain = { command = "x {gid}" }`, "explain.command: 配列で書いてください"},
		{`explain = { command = [] }`, "explain.command: 空です"},
		{"[explain]\ncommand = " + tomlArray("x", "{GID}", "{ gid }"), "explain.command: 引数のどこかに {gid}"},
	} {
		if err := agentConfig(t, tc.toml); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.80s: err = %v, want %q", tc.toml, err, tc.want)
		}
	}
}

// A config.toml that is a link, or lies in a folder others can write, does not have its
// [explain] command run either, although the file itself is private.
func TestAttackExplainCommandOfReplaceableConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	const body = "[explain]\ncommand = [\"my-explain\", \"{gid}\"]\n"
	check := func(what string) {
		t.Helper()
		cfg, err := Load()
		if err != nil || len(cfg.Explain.Command) != 0 || cfg.ExplainRefused == "" {
			t.Errorf("%s: %v %+v %q", what, err, cfg.Explain, cfg.ExplainRefused)
		}
	}
	setup := func() string {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		path := FilePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}

	path := setup()
	target := filepath.Join(t.TempDir(), "real.toml")
	if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	check("a link")

	path = setup()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	check("a folder others can write")
}
