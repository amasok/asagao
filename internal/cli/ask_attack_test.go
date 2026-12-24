//go:build unix

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// The attack tests of Issue #173 stage 1 (design.md 7 章): `task ask` with fake agents
// that are small scripts written by the tests, offline, on a private store and config.

// askEnv is writeCLIEnv with [agent] command = [script body] in the config (no [agent] for
// an empty body). It returns the store path and the script's path.
func askEnv(t *testing.T, body string) (path, script string) {
	t.Helper()
	path = writeCLIEnv(t)
	toml := "[auth]\ntoken_store = \"file\"\n"
	if body != "" {
		script = filepath.Join(t.TempDir(), "agent.sh")
		if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		toml += "[agent]\ncommand = [\"" + script + "\"]\ntimeout = \"1m\"\n"
	}
	if err := os.WriteFile(config.FilePath(), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, script
}

func runAsk(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newTestRoot(unreachableAsana(t))
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(append([]string{"task", "ask"}, args...))
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// The answer of a fake agent goes to the standard output; the agent got the text (the
// question and the task) on its standard input; a stale cache is said.
func TestAskAttackAnswerAndText(t *testing.T) {
	askEnv(t, "cat")
	out, errOut, err := runAsk(t, "", "t1", "何を", "決める？")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for _, want := range []string{"## 質問\n何を 決める？\n", "名前: ソファを買う / gid: t1", "<<<ASAGAO-TASK-", "キャッシュのもの"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "ファイルを書いたり") || strings.Contains(out, "道具を呼ばないでください") {
		t.Errorf("the command's preface is expected:\n%.500s", out)
	}
	if !strings.Contains(errOut, "キャッシュの内容で聞きます") {
		t.Errorf("stderr: %q", errOut)
	}
	if strings.Contains(out, "キャッシュの内容で聞きます") {
		t.Error("the notice went to the answer")
	}
}

// --prompt-only works without [agent], runs nothing even with one, and prints the text.
func TestAskAttackPromptOnly(t *testing.T) {
	askEnv(t, "")
	out, _, err := runAsk(t, "", "t1", "--prompt-only", "返信を書いて")
	if err != nil || !strings.Contains(out, "## 質問\n返信を書いて\n") || !strings.Contains(out, "gid: t1") {
		t.Fatalf("no [agent]: %v\n%s", err, out)
	}
	if !strings.HasSuffix(out, ">>>\n") {
		t.Errorf("the end of the text: %q", out[max(0, len(out)-40):])
	}

	marker := filepath.Join(t.TempDir(), "ran")
	askEnv(t, "echo ran >> "+marker+"; echo ran")
	out, _, err = runAsk(t, "", "t1", "--prompt-only", "q")
	if err != nil || strings.Contains(out, "ran\n") && !strings.Contains(out, "## 質問") {
		t.Fatalf("%v\n%s", err, out)
	}
	ranOnce(t, marker)
}

// ranOnce asks a question that runs the agent, which adds a line to marker each time it
// runs: the questions before it ran nothing.
func ranOnce(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); err == nil {
		t.Error("the agent ran before it was asked")
	}
	if _, errOut, err := runAsk(t, "", "t1", "q"); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "ran\n" {
		t.Errorf("the agent ran for more than the one question: %q %v", b, err)
	}
}

// Without [agent] the question is refused, saying so, before anything is read.
func TestAskAttackNoAgent(t *testing.T) {
	askEnv(t, "")
	out, _, err := runAsk(t, "", "t1", "q")
	if err == nil || !strings.Contains(err.Error(), "[agent]") || out != "" {
		t.Fatalf("%v %q", err, out)
	}
}

// A config.toml that others can write: the question is refused with the reason, and
// --prompt-only still works.
func TestAskAttackWritableConfig(t *testing.T) {
	askEnv(t, "echo hi")
	if err := os.Chmod(config.FilePath(), 0o662); err != nil {
		t.Fatal(err)
	}
	_, _, err := runAsk(t, "", "t1", "q")
	if err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") {
		t.Fatalf("%v", err)
	}
	if out, _, err := runAsk(t, "", "t1", "--prompt-only", "q"); err != nil || !strings.Contains(out, "## 質問") {
		t.Fatalf("prompt-only: %v", err)
	}
}

func TestAskAttackQuestionFromStdin(t *testing.T) {
	askEnv(t, "cat")
	out, _, err := runAsk(t, "  標準入力の質問\n二行目  \n", "t1")
	if err != nil || !strings.Contains(out, "## 質問\n標準入力の質問\n二行目\n") {
		t.Fatalf("%v\n%s", err, out)
	}
	for name, in := range map[string]string{
		"empty":      "",
		"blank":      " \n\t ",
		"controls":   "\x1b\x07\x00",
		"too long":   strings.Repeat("あ", 2001),
		"huge":       strings.Repeat("a", 5<<20),
		"huge utf-8": strings.Repeat("あ", 2<<20),
	} {
		out, _, err := runAsk(t, in, "t1")
		if err == nil || out != "" {
			t.Errorf("%s: err=%v out=%.40q", name, err, out)
		}
	}
	// 2000 characters are fine.
	if _, _, err := runAsk(t, strings.Repeat("あ", 2000), "t1"); err != nil {
		t.Errorf("2000 characters: %v", err)
	}
	// An argument question wins over the standard input.
	out, _, err = runAsk(t, "stdin", "t1", "arg")
	if err != nil || !strings.Contains(out, "## 質問\narg\n") || strings.Contains(out, "stdin") {
		t.Errorf("%v\n%s", err, out)
	}
}

// GitHub's items, tasks that are not there, and bad questions run nothing.
func TestAskAttackRefusals(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	askEnv(t, "echo ran >> "+marker+"; cat")
	for _, args := range [][]string{
		{"gh:PVTI_x", "q"}, {"gh:PVTI_x", "--prompt-only", "q"},
		{"nope", "q"}, {"nope", "--prompt-only", "q"},
		{"t1", strings.Repeat("あ", 2001)}, {"desk:none", "q"},
	} {
		out, errOut, err := runAsk(t, "", args...)
		if err == nil || out != "" {
			t.Errorf("%v: err=%v out=%.40q", args, err, out)
		}
		if strings.HasPrefix(args[0], "gh:") && (!errors.Is(err, usecase.ErrAskGitHub) || errOut != "") {
			t.Errorf("%v: GitHub's item is refused before anything is fetched: %v %q", args, err, errOut)
		}
	}
	ranOnce(t, marker)
	if _, _, err := runAsk(t, ""); err == nil {
		t.Error("no task")
	}
}

// A local-only task is asked about as it is, and nothing is queued.
func TestAskAttackDeskTask(t *testing.T) {
	path, _ := askEnv(t, "cat")
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.DeskCreateTask(context.Background(), desk.NewTask{Name: "手元の用事", NotesMD: "**大事** なメモ"}, desk.ByTUI, time.Now())
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runAsk(t, "", g, "q")
	if err != nil || !strings.Contains(out, "手元の用事") || !strings.Contains(out, "**大事** なメモ") {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(errOut, "キャッシュの内容") || strings.Contains(out, "キャッシュのもの") {
		t.Errorf("a local-only task is said to be a stale cache: %q", errOut)
	}
	st, err = openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n, _ := st.UnsentCount(context.Background()); n != 0 {
		t.Errorf("%d outbox entries", n)
	}
}

// The agent's failure, its terminal controls, and a big answer.
func TestAskAttackAgentMisbehaves(t *testing.T) {
	askEnv(t, "echo 'bad \x1b[31m red' >&2; exit 4")
	out, _, err := runAsk(t, "", "t1", "q")
	if err == nil || !strings.Contains(err.Error(), "終わりの状態 4") || out != "" || strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("failure: %v %q", err, out)
	}

	askEnv(t, "printf 'ok \\033]8;;http://x\\033\\\\link\\033[31m\\n'")
	out, _, err = runAsk(t, "", "t1", "q")
	if err != nil || strings.ContainsRune(out, 0x1b) || !strings.Contains(out, "ok") {
		t.Errorf("controls: %v %q", err, out)
	}

	askEnv(t, "yes あいうえお | head -c 300000")
	out, errOut, err := runAsk(t, "", "t1", "q")
	if err != nil || len(out) > 64<<10+1 || !strings.Contains(errOut, "64 KiB") {
		t.Errorf("big: %v len=%d stderr=%q", err, len(out), errOut)
	}

	askEnv(t, "printf 'no newline at the end'")
	out, _, err = runAsk(t, "", "t1", "q")
	if err != nil || out != "no newline at the end\n" {
		t.Errorf("newline: %v %q", err, out)
	}
	askEnv(t, "printf 'with newline\\n'")
	out, _, _ = runAsk(t, "", "t1", "q")
	if out != "with newline\n" {
		t.Errorf("doubled newline: %q", out)
	}
}
