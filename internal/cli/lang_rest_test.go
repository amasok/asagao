package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// In English, the rest of the commands print no Japanese either (the data is ASCII), on
// stdout, stderr and in their errors, whether they work offline or refuse to (#184 段 12).
func TestRestOfCommandsInEnglish(t *testing.T) {
	langCLIEnv(t)
	withLang(t, i18n.En)
	said := func(args ...string) string {
		t.Helper()
		out, errOut, err := runCLISplit(t, args...)
		msg := ""
		if err != nil {
			msg = cliMessage(err)
		}
		t.Logf("%v\n%s%s%s", args, out, errOut, msg)
		noJapanese(t, args, out, errOut, msg)
		return out + errOut + msg
	}

	said("project", "list")
	said("project", "show", "Home")
	said("project", "teams")
	said("project", "archive", "Home", "--dry-run")
	if out := said("goal", "list"); !strings.Contains(out, "Goals are not fetched yet") {
		t.Errorf("goal list:\n%s", out)
	}
	said("portfolio", "list")
	said("section", "mine")
	said("tag", "list")
	said("inbox")
	said("searches", "list")
	said("searches", "save", "mine", "--assignee", "me")
	said("searches", "list")
	said("searches", "run", "mine")
	said("context")
	said("time", "list", "t1")
	said("template", "tasks", "Home")
	said("template", "projects")
	said("api", "/users/me")
	said("api", "-X", "DELETE", "/tasks/t1")
	said("pr", "show", "amasok/asagao#1")
	said("outbox", "list")

	// --dry-run, as text and in JSON (its descriptions are for people, so translated)
	t.Setenv("TMPDIR", t.TempDir())
	for _, args := range [][]string{
		{"task", "complete", "t1", "--dry-run"},
		{"task", "create", "Buy a rug", "--project", "Home", "--dry-run"},
		{"task", "tag", "t1", "--remove", "urgent", "--dry-run"},
		{"comment", "add", "t1", "Measured", "--dry-run"},
		{"section", "create", "Later", "--project", "Home", "--dry-run"},
		{"project", "edit", "Home", "--due", "2026-12-31", "--dry-run"},
		{"time", "add", "t1", "30", "--dry-run"},
		{"--json", "task", "complete", "t1", "--dry-run"},
		{"--json", "task", "create", "Notes", "--local-only", "--dry-run"},
	} {
		out := said(args...)
		want := "these changes would have been made"
		if args[0] == "--json" {
			want = `"description": "`
		}
		if !strings.Contains(out, want) {
			t.Errorf("%v: no %q:\n%s", args, want, out)
		}
	}

	// git: scan a repository's commits and install the hook (in English, the hook's
	// comment too)
	if _, err := exec.LookPath("git"); err == nil {
		repo := t.TempDir()
		gitIn(t, repo, "init", "-q")
		gitIn(t, repo, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "Fix the legs, closes asana:t1")
		t.Chdir(repo)
		said("git", "scan")
		said("git", "install-hook")
		hook, err := os.ReadFile(filepath.Join(repo, ".git", "hooks", "post-commit"))
		if err == nil {
			noJapanese(t, []string{"post-commit hook"}, string(hook))
			if !isOurHook(string(hook)) {
				t.Errorf("the English hook is not recognized as ours:\n%s", hook)
			}
		}
	}

	// reset last: refused with a change not sent, then forced (backed up first)
	said("task", "complete", "t2")
	said("reset")
	said("reset", "--force")
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// The hooks written by older versions (in Japanese) are still ours, as are the English
// ones.
func TestHookScriptEitherLanguageIsOurs(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if s := hookScript(l, "/bin/asagao"); !isOurHook(s) {
			t.Errorf("%v: not ours:\n%s", l, s)
		}
	}
	if i18n.HasJapanese(hookScript(i18n.En, "/bin/asagao")) {
		t.Error("the English hook has Japanese")
	}
	// the hook installed by the versions before #184, as written then
	old := "#!/bin/sh\n" +
		"# asagao-git-hook: `asagao git install-hook` が入れた post-commit hook です。\n" +
		"# コミットメッセージの #<タスクID> でタスクにコメントし、fixes #<タスクID> で完了にします。\n" +
		"# 外すには `asagao git uninstall-hook`。\n" +
		"asagao='/bin/asagao'\n" +
		"if [ ! -x \"$asagao\" ]; then\n" +
		"\tasagao=$(command -v asagao) || exit 0\n" +
		"fi\n" +
		"\"$asagao\" git scan --hook HEAD\n" +
		"exit 0\n"
	if !isOurHook(old) {
		t.Errorf("the hook of older versions is not ours:\n%s", old)
	}
	if hookScript(i18n.Ja, "/bin/asagao") != old {
		t.Errorf("the Japanese hook changed:\n%s", hookScript(i18n.Ja, "/bin/asagao"))
	}
}

// What a delete asks about counts in English, one or many.
func TestDeleteSummaryPluralsInEnglish(t *testing.T) {
	one := deleteSummary(i18n.En, readmodel.DeletePlan{Name: "Sofa", Subtasks: 1, Queued: 1})
	two := deleteSummary(i18n.En, readmodel.DeletePlan{Name: "Sofa", Subtasks: 2, Queued: 2})
	if !strings.Contains(one, "1 subtask (") || !strings.Contains(one, "1 unsent change goes") ||
		!strings.Contains(two, "2 subtasks") || !strings.Contains(two, "2 unsent changes go") {
		t.Errorf("one %q, two %q", one, two)
	}
}

// The lines of `pr` (a pull request and how fresh the list is) in English.
func TestPullLinesInEnglish(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, p := range []readmodel.PullSummary{
		{ID: "PR_1", Pending: true},
		{ID: "PR_2", Missing: true},
		{ID: "PR_3", Missing: true, Repo: "amasok/asagao", Number: 3},
		{ID: "PR_4", Repo: "amasok/asagao", Number: 4, Title: "Fix", State: pullreq.StateOpen, ReviewDecision: "CHANGES_REQUESTED",
			CI: pullreq.CIFailure, UnresolvedThreads: 2, External: true, Author: "bob", Link: "manual", Actor: "cli:agent"},
		{ID: "PR_5", Repo: "amasok/asagao", Number: 5, Title: "Done", State: pullreq.StateMerged},
	} {
		if s := pullLine(i18n.En, p); i18n.HasJapanese(s) || s == "" {
			t.Errorf("%s: %q", p.ID, s)
		}
	}
	for _, v := range []readmodel.GitHubView{
		{InUse: true, SyncedAt: now.Add(-3 * time.Hour)},
		{InUse: true, Error: "boom", AskedAt: now.Add(-time.Minute)},
		{InUse: true, LoginProblem: true, Error: "401"},
		{InUse: true, PausedUntil: now.Add(time.Hour)},
		{},
	} {
		if s := freshnessLine(i18n.En, v, nil, now); i18n.HasJapanese(s) {
			t.Errorf("%+v: %q", v, s)
		}
	}
	if s := pullLine(i18n.En, readmodel.PullSummary{Repo: "a/b", Number: 1, State: pullreq.StateOpen, UnresolvedThreads: 2}); !strings.Contains(s, "a/b#1") {
		t.Errorf("%q", s)
	}
}
