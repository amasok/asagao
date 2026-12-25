package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

func tomlArray(words ...string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = `"` + w + `"`
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// [explain] is refused when it is written wrong, each line of explain-command design.md
// 3 章 (Issue #445).
func TestExplainConfigRefused(t *testing.T) {
	many := make([]string, 33)
	for i := range many {
		many[i] = "{gid}"
	}
	many[0] = "x"
	for _, tc := range []struct{ toml, want string }{
		{`[explain]` + "\n" + `command = "my-explain open {gid}"`, `explain.command: 配列で書いてください (例: ["my-explain", "open", "{gid}"])`},
		{"[explain]\ncommand = []", "explain.command: 空です (コマンドと引数を配列で書いてください)"},
		{"[explain]\ncommand = " + tomlArray("my-explain", "open"), "explain.command: 引数のどこかに {gid} を書いてください"},
		{"[explain]\ncommand = " + tomlArray("my-explain", "{name}"), "explain.command: 引数のどこかに {gid} を書いてください"},
		{"[explain]\ncommand = " + tomlArray("{gid}", "{gid}"), "explain.command: 先頭 (動かすコマンド) に {gid} は書けません"},
		{"[explain]\ncommand = " + tomlArray("/bin/x-{gid}", "{gid}"), "explain.command: 先頭 (動かすコマンド) に {gid} は書けません"},
		{"[explain]\ncommand = " + tomlArray("", "{gid}"), "explain.command: 先頭 (動かすコマンド) が空です"},
		{"[explain]\ncommand = " + tomlArray("./x", "{gid}"), `explain.command: 先頭の "./x" は、名前だけ`},
		{"[explain]\ncommand = " + tomlArray("bin/x", "{gid}"), `explain.command: 先頭の "bin/x" は、名前だけ`},
		{"[explain]\ncommand = " + tomlArray("x", `{gid}\u0000`), "explain.command: 引数に NUL を含められません"},
		{"[explain]\ncommand = " + tomlArray(many...), "explain.command: 長すぎます (32 個まで、1 つ 1024 バイトまで)"},
		{"[explain]\ncommand = " + tomlArray("x", "{gid}"+strings.Repeat("a", 1020)), "explain.command: 長すぎます (32 個まで、1 つ 1024 バイトまで)"},
	} {
		err := agentConfig(t, tc.toml)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.80s: err = %v, want %q", tc.toml, err, tc.want)
		}
	}
	// An element of another type is the decoder's own error, not the advice for a string.
	if err := agentConfig(t, "[explain]\ncommand = [\"my-explain\", 1]"); err == nil || strings.Contains(err.Error(), "配列で書いてください") {
		t.Errorf("wrong element type: %v", err)
	}
	// In English too.
	err := agentConfig(t, "[explain]\ncommand = \"x {gid}\"")
	if got := i18n.Message(i18n.En, err); !strings.HasPrefix(got, "explain.command: write it as an array") {
		t.Errorf("English: %q", got)
	}
}

func TestExplainConfigAccepted(t *testing.T) {
	most := make([]string, 32)
	for i := range most {
		most[i] = "{gid}"
	}
	most[0] = "x"
	for _, toml := range []string{
		"",
		"[explain]",
		"[explain]\ncommand = " + tomlArray("my-explain", "open", "{gid}"),
		"[explain]\ncommand = " + tomlArray("~/bin/my-explain", "--task={gid}", "/pages/{gid}.html", "{name}"),
		"[explain]\ncommand = " + tomlArray("/opt/viewer", "{gid}"),
		"[explain]\ncommand = " + tomlArray("sbx", "exec", "box", "{gid}"), // the sbx checks are [agent]'s
		"[explain]\ncommand = " + tomlArray(most...),
		"[explain]\ncommand = " + tomlArray("x", "{gid}"+strings.Repeat("a", 1019)),
		// the two commands do not disturb each other
		"[agent]\ncommand = [\"claude\"]\n[explain]\ncommand = " + tomlArray("x", "{gid}"),
	} {
		if err := agentConfig(t, toml); err != nil {
			t.Errorf("%.80s: %v", toml, err)
		}
	}
}

// The [agent] errors still name agent.command (the first-word checks are shared).
func TestAgentCommandErrorsNameAgent(t *testing.T) {
	for _, toml := range []string{"[agent]\ncommand = []", "[agent]\ncommand = [\"./x\"]", "[agent]\ncommand = [\"x\", \"\\u0000\"]", "[agent]\ncommand = [\" \"]"} {
		if err := agentConfig(t, toml); err == nil || !strings.HasPrefix(err.Error(), "agent.command: ") {
			t.Errorf("%s: %v", toml, err)
		}
	}
}

// A config.toml that the group can write does not have its [explain] command run, and
// says why; one without [explain] gets no reason. Wrong settings leave no command either.
func TestExplainCommandOfWritableConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	const explain = "[explain]\ncommand = [\"my-explain\", \"{gid}\"]\n"
	write(explain, 0o600)
	cfg, err := Load()
	if err != nil || len(cfg.Explain.Command) != 2 || cfg.ExplainRefused != "" {
		t.Fatalf("own file: %v %+v %q", err, cfg.Explain, cfg.ExplainRefused)
	}
	write(explain, 0o620)
	cfg, err = Load()
	if err != nil || len(cfg.Explain.Command) != 0 || !strings.Contains(cfg.ExplainRefused, "ほかの人が書ける") ||
		!strings.Contains(cfg.ExplainRefused, "[explain]") || cfg.AgentRefused != "" {
		t.Fatalf("g+w file: %v %+v %q %q", err, cfg.Explain, cfg.ExplainRefused, cfg.AgentRefused)
	}
	write("[ui]\ntheme = \"dark\"\n", 0o620)
	cfg, err = Load()
	if err != nil || cfg.ExplainRefused != "" || cfg.Explain.Command != nil {
		t.Fatalf("g+w file without [explain]: %v %+v %q", err, cfg.Explain, cfg.ExplainRefused)
	}
	write(explain+"[ui]\ntheme = \"pink\"\n", 0o600)
	cfg, err = Load()
	if err == nil || cfg.Explain.Command != nil {
		t.Fatalf("wrong settings: %v %+v", err, cfg.Explain)
	}
}
