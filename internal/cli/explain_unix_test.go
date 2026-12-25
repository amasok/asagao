//go:build unix

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/poll"
)

// The tests of asagao explain (Issue #445, explain-command design.md 10 章の 6): fake
// commands that are small scripts written by the tests, on a private config, with no
// store and no Asana.

// explainEnv is a private config with [explain] command = [script of body, "{gid}"] (no
// [explain] for an empty body), in a terminal a person uses (no agent's variable). The
// script appends the gid it got to the file ran.
func explainEnv(t *testing.T, body string) (ran string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, k := range []string{"ASANA_TOKEN", "ASANA_CLIENT_ID", "ASAGAO_ACTOR", "CLAUDECODE", "GEMINI_CLI", "ASAGAO_LANG", "ASAGAO_REQUIRE_APPROVAL"} {
		t.Setenv(k, "")
	}
	if err := os.MkdirAll(config.ConfigDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ran = filepath.Join(dir, "ran")
	toml := "[auth]\ntoken_store = \"file\"\n[ui]\nlanguage = \"ja\"\n"
	if body != "" {
		script := filepath.Join(dir, "my-explain")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$1\" >> "+ran+"\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		toml += "[explain]\ncommand = [\"" + script + "\", \"{gid}\"]\n"
	}
	if err := os.WriteFile(config.FilePath(), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	return ran
}

// runExplainCmd runs asagao explain with args; after (nil: the real clock) is the clock
// it waits with.
func runExplainCmd(t *testing.T, after func(time.Duration) <-chan time.Time, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newRoot(&app{wiring: testWiring(), baseURL: unreachableAsana(t), explainAfter: after})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"explain"}, args...))
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func ranFor(t *testing.T, ran string) string {
	t.Helper()
	b, err := os.ReadFile(ran)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// The command ends with 0: nothing is said, and it got the gid. No store is made.
func TestExplainRunsTheCommand(t *testing.T) {
	ran := explainEnv(t, "echo shown-nowhere; echo warning >&2; exit 0")
	out, errOut, err := runExplainCmd(t, nil, "1210512345678901")
	if err != nil || out != "" || errOut != "" {
		t.Fatalf("%v %q %q", err, out, errOut)
	}
	if got := ranFor(t, ran); got != "1210512345678901\n" {
		t.Errorf("ran for %q", got)
	}
	if _, _, err := runExplainCmd(t, nil, "desk:0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if got := ranFor(t, ran); got != "1210512345678901\ndesk:0123456789abcdef\n" {
		t.Errorf("ran for %q", got)
	}
	if es, _ := os.ReadDir(config.DataDir()); len(es) != 0 {
		t.Errorf("the data folder was written: %d entries", len(es))
	}
}

// An Asana task URL is read as its gid, as in the other commands.
func TestExplainTakesAsanaURL(t *testing.T) {
	ran := explainEnv(t, "exit 0")
	if _, _, err := runExplainCmd(t, nil, "https://app.asana.com/0/1210000000000001/1210000000000002"); err != nil {
		t.Fatal(err)
	}
	if got := ranFor(t, ran); got != "1210000000000002\n" {
		t.Errorf("ran for %q", got)
	}
}

// The command ends other than with 0: the one line is the error (exit code 1).
func TestExplainSaysWhyItFailed(t *testing.T) {
	explainEnv(t, `printf '\033[2Jpage for %s not found\nmore\n' "$1" >&2; exit 1`)
	out, _, err := runExplainCmd(t, nil, "desk:0123456789abcdef")
	if err == nil || err.Error() != "説明を開けません: [2Jpage for desk:0123456789abcdef not found" || out != "" {
		t.Fatalf("%v %q", err, out)
	}
	if got := i18n.Message(i18n.En, err); got != "the explanation cannot be opened: [2Jpage for desk:0123456789abcdef not found" {
		t.Errorf("English: %q", got)
	}
	explainEnv(t, "exit 3")
	if _, _, err := runExplainCmd(t, nil, "1"); err == nil || err.Error() != "説明を開けません: my-explain が 3 で終わりました" {
		t.Fatalf("%v", err)
	}
}

func TestExplainCommandNotFound(t *testing.T) {
	explainEnv(t, "")
	missing := filepath.Join(t.TempDir(), "no-such-explain")
	if err := os.WriteFile(config.FilePath(), []byte("[auth]\ntoken_store = \"file\"\n[ui]\nlanguage = \"ja\"\n[explain]\ncommand = [\""+missing+"\", \"{gid}\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runExplainCmd(t, nil, "1"); err == nil || err.Error() != "説明を開けません: no-such-explain が見つかりません" {
		t.Fatalf("%v", err)
	}
}

// Without [explain], and with settings others can write, nothing is run and the reason
// is the error.
func TestExplainWithoutSettings(t *testing.T) {
	explainEnv(t, "")
	if _, _, err := runExplainCmd(t, nil, "1"); err == nil || err.Error() != "config.toml に [explain] command がありません" {
		t.Fatalf("no [explain]: %v", err)
	}
	ran := explainEnv(t, "exit 0")
	if err := os.Chmod(config.FilePath(), 0o662); err != nil {
		t.Fatal(err)
	}
	_, _, err := runExplainCmd(t, nil, "1")
	if err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") || !strings.Contains(err.Error(), "[explain]") {
		t.Fatalf("writable config: %v", err)
	}
	if got := ranFor(t, ran); got != "" {
		t.Errorf("ran for %q", got)
	}
}

// An agent does not run the command; the error names the variable that says it is one.
func TestExplainRefusesAgents(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"ASAGAO_ACTOR", "agent", "asagao explain は、エージェントからは動かせません (ASAGAO_ACTOR が入っています)"},
		{"CLAUDECODE", "1", "asagao explain は、エージェントからは動かせません (CLAUDECODE が入っています)"},
		{"GEMINI_CLI", "1", "asagao explain は、エージェントからは動かせません (GEMINI_CLI が入っています)"},
	} {
		ran := explainEnv(t, "exit 0")
		t.Setenv(tc.name, tc.value)
		out, _, err := runExplainCmd(t, nil, "1")
		if err == nil || err.Error() != tc.want || out != "" {
			t.Errorf("%s: %v %q", tc.name, err, out)
		}
		if got := ranFor(t, ran); got != "" {
			t.Errorf("%s: ran for %q", tc.name, got)
		}
		t.Setenv(tc.name, "")
	}
	// refused before the settings are looked at: also without [explain]
	explainEnv(t, "")
	t.Setenv("CLAUDECODE", "1")
	if _, _, err := runExplainCmd(t, nil, "1"); err == nil || !strings.Contains(err.Error(), "エージェントからは動かせません") {
		t.Errorf("no [explain]: %v", err)
	}
}

// A gid of another form is refused and nothing is run; the gid is the one argument.
func TestExplainRefusesOtherGIDs(t *testing.T) {
	ran := explainEnv(t, "exit 0")
	for _, g := range []string{"t1", "local:abc", "gh:PVTI_x", "../1", "1 2", "desk:XYZ", "", "１２３"} {
		if _, _, err := runExplainCmd(t, nil, "--", g); err == nil || err.Error() != "gid の形が正しくありません (数字か desk:…)" {
			t.Errorf("%q: %v", g, err)
		}
	}
	if _, _, err := runExplainCmd(t, nil, "--", "--help"); err == nil || err.Error() != "gid の形が正しくありません (数字か desk:…)" {
		t.Errorf("--help as a gid: %v", err)
	}
	if _, _, err := runExplainCmd(t, nil); err == nil {
		t.Error("no gid: no error")
	}
	if _, _, err := runExplainCmd(t, nil, "1", "2"); err == nil {
		t.Error("two gids: no error")
	}
	if got := ranFor(t, ran); got != "" {
		t.Errorf("ran for %q", got)
	}
}

// After explain.Patience the waiting stops, saying so on the standard error, with exit
// code 0; the command is not stopped: it goes on when it is let go, after asagao returned.
func TestExplainStopsWaiting(t *testing.T) {
	dir := t.TempDir()
	gate, marker := filepath.Join(dir, "gate"), filepath.Join(dir, "marker")
	if err := syscall.Mkfifo(gate, 0o600); err != nil {
		t.Fatal(err)
	}
	explainEnv(t, "read x < "+gate+"; echo late >&2; echo went-on > "+marker)
	var asked time.Duration
	after := func(d time.Duration) <-chan time.Time {
		asked = d
		c := make(chan time.Time, 1)
		c <- time.Time{}
		return c
	}
	out, errOut, err := runExplainCmd(t, after, "1")
	if err != nil || out != "" || errOut != "説明のコマンドがまだ動いています (止めません)\n" {
		t.Fatalf("%v %q %q", err, out, errOut)
	}
	if asked != 10*time.Second {
		t.Errorf("waited %s", asked)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the command went on before it was let go")
	}
	// the command is still there, reading the gate: it is let go and ends by itself
	f, err := os.OpenFile(gate, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	// (another process writes the marker: there is nothing to be told by)
	poll.Until(t, "the command wrote to its standard error and went on", func() bool {
		b, err := os.ReadFile(marker)
		return err == nil && string(b) == "went-on\n"
	})
}
