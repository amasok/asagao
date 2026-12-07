package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// The refusals the CLI shows for local-only data are said in its words, in Japanese with
// its commands and flags, not in MCP's (its tools and arguments, in English) (Issue #118).
func TestDeskErrorsInCLIWords(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "もう一つ", "--local-only")
	other := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "project", "create", "下書き", "--local-only")
	lp := decode[projectWriteResult](t, out).ProjectGID

	mcpWords := []string{"send_to_asana", "copy_to_local", "local_only", "set_parent", "list_projects",
		"get_context", "my_tasks", "cannot", "works on Asana only", "pass the gid"}
	for _, args := range [][]string{
		{"task", "assign", g, "Partner"},                               // a field a local task does not have
		{"task", "duplicate", g},                                       // a use case of Asana only
		{"task", "move", g, "--project", "新"},                          // a part of an Asana project's name
		{"task", "send", g, "--project", lp},                           // to a local project
		{"task", "send", g, "--parent", other},                         // under a local task
		{"task", "create", "x", "--local-only", "--parent", "local:x"}, // a local task under one not in Asana yet
		{"task", "create", "x", "--local-only", "--project", "無い"},
		{"task", "create", "x", "--local-only", "--assignee", "Partner"},
		{"task", "depend", "t1", "--add", g},
		{"task", "project", "t1", "--add", lp},
		{"task", "parent", g, "local:x"},
		{"task", "parent", "t1", g},
		{"task", "move", "t1", "--project", desk.DefaultProjectName(i18n.Ja)},
		{"task", "copy-local", "t1", "--section", "x"},
	} {
		_, _, err := runCLISplit(t, args...)
		if err == nil {
			t.Errorf("%v should be refused", args)
			continue
		}
		msg := cliMessage(err)
		for _, w := range mcpWords {
			if strings.Contains(msg, w) {
				t.Errorf("%v: %q says %q (MCP's words)", args, msg, w)
			}
		}
		if !strings.ContainsAny(msg, "てにをはでがす") {
			t.Errorf("%v: %q is not Japanese", args, msg)
		}
	}
}

// cliMessage puts the CLI's words in place of an error's own inside a wrapped one, and
// leaves other errors as they are.
func TestCLIMessage(t *testing.T) {
	if got := cliMessage(errors.New("plain")); got != "plain" {
		t.Errorf("plain: %q", got)
	}
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	_, _, err := runCLISplit(t, "task", "duplicate", g)
	if err == nil {
		t.Fatal("duplicate of a local task was not refused")
	}
	wrapped := errors.Join(errors.New("前置き"), err)
	if got := cliMessage(wrapped); !strings.HasPrefix(got, "前置き\n") || strings.Contains(got, "send_to_asana") {
		t.Errorf("wrapped: %q", got)
	}
}
