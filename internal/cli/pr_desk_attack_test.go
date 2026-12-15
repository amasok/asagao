package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// Linking pull requests to desk tasks from the CLI, and the dry run of a send to GitHub that
// says how many stay behind (Issue #263 段 1).

func TestAttackPRLinkDeskTaskAndGitHubDryRun(t *testing.T) {
	f, g := sendGitHubEnv(t, "cli")
	send := []string{"task", "send", g, "--github-project", "amasok/1", "--dry-run"}

	out, err := runPR(t, f, send...)
	if err != nil || strings.Contains(out, "引き継ぎません") {
		t.Fatalf("none linked: %v\n%s", err, out)
	}
	out, err = runPR(t, f, append([]string{"--json"}, send...)...)
	if err != nil || strings.Contains(out, "pull_requests") {
		t.Fatalf("none linked (json): %v\n%s", err, out)
	}

	f.Answer("PullByNumber", prJSON("PR_7", "o/r", 7, "stranger"))
	if out, err := runPR(t, f, "pr", "link", g, "o/r#7"); err != nil || !strings.Contains(out, "結び付けました") {
		t.Fatalf("link: %v\n%s", err, out)
	}
	// a subtask's, and the same one again on the task: once
	sub := decode[writeResult](t, runPROK(t, f, "--json", "task", "create", "子", "--parent", g)).TaskGID
	f.Answer("PullByNumber", prJSON("PR_8", "o/r", 8, "stranger"))
	if out, err := runPR(t, f, "pr", "link", sub, "o/r#8"); err != nil {
		t.Fatalf("link to the subtask: %v\n%s", err, out)
	}
	if out, err := runPR(t, f, "pr", "link", sub, "o/r#7"); err != nil {
		t.Fatalf("link the same to the subtask: %v\n%s", err, out)
	}
	out, err = runPR(t, f, send...)
	if err != nil || !strings.Contains(out, "結び付いた PR 2 件は引き継ぎません") {
		t.Fatalf("two linked: %v\n%s", err, out)
	}
	out, err = runPR(t, f, append([]string{"--json"}, send...)...)
	if err != nil || !strings.Contains(out, "desk_keep_pull_requests") {
		t.Fatalf("two linked (json): %v\n%s", err, out)
	}
	var any map[string]any
	if json.Unmarshal([]byte(out), &any) != nil {
		t.Fatalf("not json: %s", out)
	}

	// unlink one: the count follows
	if out, err := runPR(t, f, "pr", "unlink", sub, "o/r#8"); err != nil || !strings.Contains(out, "外しました") {
		t.Fatalf("unlink: %v\n%s", err, out)
	}
	if out, err := runPR(t, f, send...); err != nil || !strings.Contains(out, "結び付いた PR 1 件は引き継ぎません") {
		t.Fatalf("one left: %v\n%s", err, out)
	}

	// Not a task to link: gone, or the wrong shape.
	for _, task := range []string{"desk:ffffffffffffffff", "desk:" + strings.Repeat("a", 200)} {
		if _, err := runPR(t, f, "pr", "link", task, "o/r#7"); err == nil || !strings.Contains(err.Error(), "ローカルのタスク (desk:)") {
			t.Errorf("%.20s: %v", task, err)
		}
	}

	// Sent to GitHub: linking is refused in its own words, and the links are not shown.
	answerCreate(f)
	if out, err := runPR(t, f, "task", "send", g, "--github-project", "amasok/1"); err != nil || !strings.Contains(out, "下書きとして送りました") {
		t.Fatalf("send: %v\n%s", err, out)
	}
	if _, err := runPR(t, f, "pr", "link", g, "o/r#7"); err == nil || !strings.Contains(err.Error(), "GitHub に送ったローカルのタスクには結べません") {
		t.Errorf("link after the send: %v", err)
	}
	if _, err := runPR(t, f, "pr", "unlink", g, "o/r#7"); err == nil || !strings.Contains(err.Error(), "GitHub に送ったローカルのタスクには結べません") {
		t.Errorf("unlink after the send: %v", err)
	}
}

func runPROK(t *testing.T, f *fakegithub.Server, args ...string) string {
	t.Helper()
	out, err := runPR(t, f, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}
