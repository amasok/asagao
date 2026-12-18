package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on the guard through the CLI (Issue #296 stage 1): who the CLI is comes from the
// environment, and an agent's mark wins over a claim to be the user.
func TestAttackCLIGuardWhoever(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "project", "create", "確認の箱", "--local-only")
	project := decode[projectWriteResult](t, out).ProjectGID
	if project == "" {
		t.Fatalf("no project gid in %s", out)
	}

	// An agent that also says it is a person is still an agent.
	t.Setenv("CLAUDECODE", "1")
	t.Setenv(desk.ActorEnv, "human")
	out, _ = mustRun(t, "--json", "task", "create", "確認して", "--local-only", "--project", project, "--assignee", "me")
	asked := decode[writeResult](t, out).TaskGID

	for _, args := range [][]string{
		{"task", "complete", asked},
		{"task", "assign", asked, "agent"},
		{"task", "assign", asked, "NONE"},
		{"task", "delete", asked, "--yes"},
		{"task", "send", asked, "--project", "p1", "--dry-run"},
		{"task", "send", asked, "--project", "p1"},
		{"project", "send", project, "--dry-run"},
		{"project", "rm", project, "--yes"},
	} {
		if _, _, err := runCLISplit(t, args...); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("%v: %v, want ErrProtected", args, err)
		}
	}
	// A huge assignee is refused on one short line.
	_, _, err := runCLISplit(t, "task", "assign", asked, strings.Repeat("あ", 1024)+"\n\x1b[31m")
	if err == nil || strings.ContainsAny(err.Error(), "\n\x1b") || len([]rune(err.Error())) > 600 {
		t.Errorf("huge assignee: %v", err)
	}
	// Still there, untouched.
	text, _ := mustRun(t, "task", "list", "--where", "local", "--assignee", "me")
	if !strings.Contains(text, "確認して @自分") {
		t.Errorf("list:\n%s", text)
	}

	// Only without any mark is it the user: then everything is allowed.
	t.Setenv("CLAUDECODE", "")
	t.Setenv(desk.ActorEnv, "cli")
	mustRun(t, "task", "complete", asked)
	mustRun(t, "project", "rm", project, "--yes")
}
