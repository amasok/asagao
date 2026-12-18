package desk

import (
	"errors"
	"strings"
	"testing"
)

// The dependencies a change names, checked before any task is read (Issue #296,
// design.md 3.2).
func TestCheckDeps(t *testing.T) {
	ok := "desk:0123456789abcdef"
	many := make([]string, MaxDependencies+1)
	for i := range many {
		many[i] = ok
	}
	for _, c := range []struct {
		name string
		ch   TaskChanges
		bad  bool
	}{
		{"none", TaskChanges{}, false},
		{"one", TaskChanges{AddDeps: []string{ok}}, false},
		{"30 in all", TaskChanges{AddDeps: many[:15], RemoveDependents: many[:15]}, false},
		{"31 in all", TaskChanges{AddDeps: many[:16], AddDependents: many[:15]}, true},
		{"asana", TaskChanges{AddDeps: []string{"1234567890"}}, true},
		{"local:", TaskChanges{RemoveDeps: []string{"local:x"}}, true},
		{"upper hex", TaskChanges{AddDependents: []string{"desk:0123456789ABCDEF"}}, true},
		{"short", TaskChanges{AddDeps: []string{"desk:0123"}}, true},
	} {
		err := c.ch.CheckDeps()
		if (err != nil) != c.bad || (err != nil && !errors.Is(err, ErrDependency)) {
			t.Errorf("%s: %v", c.name, err)
		}
		if err := c.ch.CheckText(); (err != nil) != c.bad {
			t.Errorf("%s: CheckText %v", c.name, err)
		}
	}
	// a gid of another form is not said back (it is the agent's text)
	err := TaskChanges{AddDeps: []string{"\x1b[31mevil"}}.CheckDeps()
	if err == nil || strings.Contains(err.Error(), "evil") {
		t.Errorf("said back: %v", err)
	}
	if !(TaskChanges{RemoveDependents: []string{ok}}).HasDeps() || (TaskChanges{AddDeps: []string{ok}}).Empty() {
		t.Error("HasDeps / Empty")
	}
}

// An agent may not take an incomplete protected task off as a dependency (design.md 4.2).
func TestCheckAgentWriteUnblock(t *testing.T) {
	mine := Guarded{Assignee: AssigneeMe, AssigneeBy: ByTUI, OpenDependents: 1}
	if err := CheckAgentWrite("mcp:x", mine, AgentWrite{Unblock: true}); !errors.Is(err, ErrProtected) {
		t.Errorf("incomplete: %v", err)
	}
	if err := CheckAgentWrite(ByTUI, mine, AgentWrite{Unblock: true}); err != nil {
		t.Errorf("the user: %v", err)
	}
	mine.Completed = true
	if err := CheckAgentWrite("mcp:x", mine, AgentWrite{Unblock: true}); err != nil {
		t.Errorf("completed: %v", err)
	}
}
