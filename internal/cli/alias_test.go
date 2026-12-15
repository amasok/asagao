package cli

import (
	"strings"
	"testing"
)

// tasks and show are task list and task show under the root, with their flags and
// arguments (Issue #232).
func TestRootAliases(t *testing.T) {
	writeCLIEnv(t)
	for _, c := range []struct{ alias, of []string }{
		{[]string{"tasks", "--assignee", "any"}, []string{"task", "list", "--assignee", "any"}},
		{[]string{"tasks", "--assignee", "any", "--json"}, []string{"task", "list", "--assignee", "any", "--json"}},
		{[]string{"show", "t1", "--offline"}, []string{"task", "show", "t1", "--offline"}},
	} {
		got, err := runCLI(t, c.alias...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.alias, err, got)
		}
		want, err := runCLI(t, c.of...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.of, err, want)
		}
		if got != want || got == "" {
			t.Errorf("%v printed\n%s\nbut %v\n%s", c.alias, got, c.of, want)
		}
	}
	if out, err := runCLI(t, "show", "t1", "t2"); err == nil {
		t.Errorf("show with two gids: %s", out)
	}
}

// list is not a command (it does not say what it lists): its error suggests task list.
func TestRootListSuggestsTaskList(t *testing.T) {
	writeCLIEnv(t)
	out, err := runCLI(t, "list")
	if err == nil {
		t.Fatalf("list ran: %s", out)
	}
	if !strings.Contains(err.Error(), "Did you mean this?\n\ttask list") {
		t.Errorf("list: %v", err)
	}
	// Only at the root: "asagao task list" is a command, and a word under task is not
	// told about task list.
	if _, err := runCLI(t, "project", "list2"); err != nil && strings.Contains(err.Error(), "task list") {
		t.Errorf("project list2: %v", err)
	}
}
