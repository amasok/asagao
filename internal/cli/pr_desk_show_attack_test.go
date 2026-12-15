package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// Attacks on a local-only task's pull requests in the CLI (Issue #263 段 2).

func deskPRAttackEnv(t *testing.T) *fakegithub.Server {
	t.Helper()
	prEnv(t)
	keepPull(t)
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	t.Setenv(desk.ActorEnv, "cli")
	return fakegithub.New(t)
}

// A desk task whose name holds terminal controls: pr show of the pull request, its --json
// and task show print none of them; a deleted desk task is no longer named by pr show.
func TestAttackDeskNameControlAndDeletedInPRShow(t *testing.T) {
	f := deskPRAttackEnv(t)
	g := decode[writeResult](t, runPROK(t, f, "--json", "task", "create", "危ない\x1b]0;owned\x07名前\x1b[2J", "--local-only")).TaskGID
	runPROK(t, f, "pr", "link", g, "o/r#7")
	for _, args := range [][]string{
		{"pr", "show", "o/r#7", "--offline"},
		{"pr", "show", "o/r#7", "--offline", "--json"},
		{"pr", "show", g, "--offline"},
		{"task", "show", g, "--offline"},
		{"task", "show", g, "--offline", "--json"},
	} {
		out := runPROK(t, f, args...)
		if strings.ContainsAny(out, "\x1b\x07") {
			t.Errorf("%v: a control character came out:\n%q", args, out)
		}
	}
	if out := runPROK(t, f, "pr", "show", "o/r#7", "--offline"); !strings.Contains(out, "危ない") {
		t.Errorf("the desk task is not named:\n%s", out)
	}

	runPROK(t, f, "task", "rm", g, "--yes")
	out := runPROK(t, f, "pr", "show", "o/r#7", "--offline")
	if strings.Contains(out, "危ない") || strings.Contains(out, g) {
		t.Errorf("a deleted desk task in pr show:\n%s", out)
	}
	out = runPROK(t, f, "pr", "show", "o/r#7", "--offline", "--json")
	if strings.Contains(out, g) {
		t.Errorf("a deleted desk task in pr show --json:\n%s", out)
	}
}
