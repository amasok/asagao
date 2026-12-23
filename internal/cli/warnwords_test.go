package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// addWarnWords adds [local] send_warn_words to the settings of the test's environment.
func addWarnWords(t *testing.T, list string) {
	t.Helper()
	path := config.FilePath()
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(old, "\n[local]\nsend_warn_words = "+list+"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The dry runs of the sends say the words of [local] send_warn_words in what is sent
// (Issue #328), one line more and nothing else.
func TestSendWarnWordsCLI(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "窓口", "--local-only")
	out, _ := mustRun(t, "--json", "task", "create", "社内の手順", "--local-only", "--project", "窓口")
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "comment", "add", g, "極秘の話")
	task := []string{"task", "send", g, "--project", "p1", "--dry-run"}
	project := []string{"project", "send", "窓口", "--dry-run"}
	taskBefore, _ := mustRun(t, task...)
	projectBefore, _ := mustRun(t, project...)
	jsonBefore, _ := mustRun(t, append([]string{"--json"}, task...)...)
	if strings.Contains(taskBefore+projectBefore+jsonBefore, "warn") || strings.Contains(taskBefore+projectBefore, "! ") {
		t.Errorf("without words:\n%s%s%s", taskBefore, projectBefore, jsonBefore)
	}

	addWarnWords(t, `["社内", "極秘"]`)
	if got, _ := mustRun(t, task...); got != taskBefore+"! 「社内」が名前にあります\n" {
		t.Errorf("task:\n%s", got)
	}
	if got, _ := mustRun(t, append(task, "--with-comments")...); !strings.Contains(got, "! 「社内」が名前にあります。ほか 1 語\n") {
		t.Errorf("task with comments:\n%s", got)
	}
	if got, _ := mustRun(t, project...); got != projectBefore+"! 「社内」が「社内の手順」の名前にあります\n" {
		t.Errorf("project:\n%s", got)
	}
	for _, args := range [][]string{task, project} {
		got, _ := mustRun(t, append([]string{"--json"}, args...)...)
		s := decode[dryRunResult](t, got).Send
		if s == nil || len(s.WarnWords) != 1 || s.WarnWords[0].Word != "社内" || s.WarnWords[0].Where != usecase.WarnInName {
			t.Errorf("%v: %s", args, got)
		}
	}
}

func TestSendWarnWordsGitHubCLI(t *testing.T) {
	f, g := sendGitHubEnv(t, "cli")
	addWarnWords(t, `["手順"]`)
	out, err := runPR(t, f, "task", "send", g, "--github-project", "amasok/1", "--dry-run")
	if err != nil || !strings.HasSuffix(out, "! 「手順」が名前にあります\n") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestSendWarnWordsCommentCLI(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv(desk.ActorEnv, "agent")
	out, _ := mustRun(t, "--json", "local", "comment", "t1", "ＡＢＣを報告します")
	g := decode[writeResult](t, out).CommentID
	addWarnWords(t, `["abc"]`)
	if got, _ := mustRun(t, "local", "send", g, "--dry-run"); !strings.Contains(got, "! 「abc」がコメントにあります\n") {
		t.Errorf("%s", got)
	}
}
