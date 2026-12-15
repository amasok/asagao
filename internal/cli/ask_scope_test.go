//go:build unix

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// The wider scopes on the command line (Issue #262 段 1): `task ask --tree` and
// `project ask`, with --prompt-only (no [agent]) and with a fake agent.

func runAskCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newTestRoot(unreachableAsana(t))
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func TestAskTreeAndProjectCLI(t *testing.T) {
	askEnv(t, "")
	out, errOut, err := runAskCLI(t, "", "task", "ask", "t1", "--tree", "--prompt-only", "残りは？")
	if err != nil || !strings.Contains(out, "## 材料 (木: ") || !strings.Contains(out, "### 木 (") || !strings.Contains(out, "gid: t1") {
		t.Errorf("task ask --tree: %v %s\n%s", err, errOut, out)
	}
	out, _, err = runAskCLI(t, "", "task", "ask", "t1", "--prompt-only", "q")
	if err != nil || strings.Contains(out, "### 木") || !strings.Contains(out, "\n## タスク\n") {
		t.Errorf("task ask: %v\n%s", err, out)
	}
	out, errOut, err = runAskCLI(t, "", "project", "ask", "p1", "--prompt-only", "遅れは？")
	if err != nil || !strings.Contains(out, "## 材料 (プロジェクト: ") || !strings.Contains(out, "(gid p1、キャッシュから") ||
		!strings.Contains(out, "## 質問\n遅れは？\n") {
		t.Errorf("project ask: %v %s\n%s", err, errOut, out)
	}
	// The question from stdin, as task ask reads it.
	out, _, err = runAskCLI(t, "標準入力の質問", "project", "ask", "p1", "--prompt-only")
	if err != nil || !strings.Contains(out, "## 質問\n標準入力の質問\n") {
		t.Errorf("project ask from stdin: %v\n%s", err, out)
	}
	if _, _, err := runAskCLI(t, "", "project", "ask", "ないプロジェクト", "--prompt-only", "q"); err == nil {
		t.Error("an unknown project")
	}
	// Without --prompt-only, [agent] is needed.
	if _, _, err := runAskCLI(t, "", "project", "ask", "p1", "q"); err == nil {
		t.Error("project ask without [agent]")
	}
}

// project ask hands the text to the agent and prints its answer.
func TestAskProjectCLIAgent(t *testing.T) {
	askEnv(t, "grep -c 'プロジェクト: ' >/dev/null && echo 答えです")
	out, errOut, err := runAskCLI(t, "", "project", "ask", "p1", "q")
	if err != nil || out != "答えです\n" {
		t.Errorf("%v %s\n%q", err, errOut, out)
	}
}
