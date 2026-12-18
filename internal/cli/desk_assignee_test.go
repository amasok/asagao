package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A local task's own assignee in the CLI (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee
// design.md 10 章 2・4・7): the same as MCP's, by who runs it.
func TestDeskAssigneeCLI(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "人の手順", "--local-only")
	mine := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "まだ", "--local-only", "--assignee", "none")
	none := decode[writeResult](t, out).TaskGID
	if _, _, err := runCLISplit(t, "task", "create", "x", "--local-only", "--assignee", "Partner"); !errors.Is(err, desk.ErrAssignee) {
		t.Errorf("--assignee Partner: %v", err)
	}

	// An agent running the CLI makes its own tasks, and asks the user with me.
	t.Setenv(desk.ActorEnv, "agent")
	out, _ = mustRun(t, "--json", "task", "create", "AI の手順", "--local-only")
	own := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "確認して", "--local-only", "--assignee", "me")
	asked := decode[writeResult](t, out).TaskGID
	for g, want := range map[string][2]string{
		mine: {"me", desk.ByCLI}, none: {"", ""}, own: {"agent", desk.ByCLIAgent}, asked: {"me", desk.ByCLIAgent},
	} {
		var got *readmodel.TaskSummary
		for _, x := range deskTasks(t, path) {
			if x.GID == g {
				got = &x
			}
		}
		if got == nil || got.LocalAssignee != want[0] || got.LocalAssigneeBy != want[1] {
			t.Errorf("%s: %+v, want %v", g, got, want)
		}
	}
	// It may not complete, take or delete the task it gave the user.
	for _, args := range [][]string{
		{"task", "complete", asked},
		{"task", "assign", asked, "agent"},
		{"task", "assign", asked, "none"},
		{"task", "delete", asked, "--yes"},
	} {
		if _, _, err := runCLISplit(t, args...); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("%v: %v, want ErrProtected", args, err)
		}
	}
	// The user may.
	t.Setenv(desk.ActorEnv, "cli")
	mustRun(t, "task", "assign", asked, "agent")

	// The list: narrowed by the local assignee; agent and none without --where read the
	// local tasks too, and are refused with --where asana.
	text, _ := mustRun(t, "task", "list", "--assignee", "agent")
	if !strings.Contains(text, "AI の手順 @AI") || !strings.Contains(text, "確認して @AI") || strings.Contains(text, "人の手順") {
		t.Errorf("--assignee agent:\n%s", text)
	}
	text, _ = mustRun(t, "task", "list", "--where", "local", "--assignee", "me")
	if !strings.Contains(text, "人の手順 @自分") || strings.Contains(text, "AI の手順") || strings.Contains(text, "まだ") {
		t.Errorf("--where local --assignee me:\n%s", text)
	}
	text, _ = mustRun(t, "task", "list", "--assignee", "none")
	if !strings.Contains(text, "まだ") || strings.Contains(text, "人の手順") {
		t.Errorf("--assignee none:\n%s", text)
	}
	if _, _, err := runCLISplit(t, "task", "list", "--where", "asana", "--assignee", "agent"); err == nil {
		t.Error("--where asana --assignee agent: no error")
	}
	// task show says who decided it.
	text, _ = mustRun(t, "task", "show", asked)
	if !strings.Contains(text, "AI（cli が ") {
		t.Errorf("task show:\n%s", text)
	}
}
