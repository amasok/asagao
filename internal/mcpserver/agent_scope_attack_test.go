package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Wrong arguments of ask_task's scope and of ask_project (Issue #262 stage 1): each is an
// error, none returns a text.
func TestAttackAskScopeArguments(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	long := strings.Repeat("あ", 2001)
	for name, c := range map[string]struct {
		prompt string
		args   map[string]string
	}{
		"scope in capitals":        {"ask_task", map[string]string{"task": "t1", "question": "q", "scope": "TREE"}},
		"scope with a newline":     {"ask_task", map[string]string{"task": "t1", "question": "q", "scope": "tree\nproject"}},
		"scope list":               {"ask_task", map[string]string{"task": "t1", "question": "q", "scope": "task,tree"}},
		"scope project":            {"ask_task", map[string]string{"task": "t1", "question": "q", "scope": "project"}},
		"scope marked":             {"ask_task", map[string]string{"task": "t1", "question": "q", "scope": "marked"}},
		"marked tasks":             {"ask_task", map[string]string{"task": "marked:t1,t2", "question": "q"}},
		"tree on a GitHub task":    {"ask_task", map[string]string{"task": "gh:PVTI_x", "question": "q", "scope": "tree"}},
		"tree on no task":          {"ask_task", map[string]string{"question": "q", "scope": "tree"}},
		"tree on an unknown task":  {"ask_task", map[string]string{"task": "999999", "question": "q", "scope": "tree"}},
		"tree without a question":  {"ask_task", map[string]string{"task": "t1", "scope": "tree"}},
		"project of spaces":        {"ask_project", map[string]string{"project": "   ", "question": "q"}},
		"project of a GitHub one":  {"ask_project", map[string]string{"project": "gh:PVT_x", "question": "q"}},
		"project without question": {"ask_project", map[string]string{"project": "p1", "question": "  "}},
		"project, a long question": {"ask_project", map[string]string{"project": "p1", "question": long}},
		"project, a task's gid":    {"ask_project", map[string]string{"project": "t1", "question": "q"}},
	} {
		text, err := getPrompt(t, cs, c.prompt, c.args)
		if err == nil {
			t.Errorf("%s: no error, got:\n%.300s", name, text)
		}
	}
	// A scope with spaces around it is the scope (as ParseAskScope trims).
	if text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "q", "scope": " tree "}); err != nil || !strings.Contains(text, "### Tree (") {
		t.Errorf("scope ' tree ': %v", err)
	}
}

// ask_project in a read-only server says so, and never asks the agent to call a tool for
// the Material section's sake.
func TestAttackAskProjectReadOnlyPreface(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true})
	text, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "q"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "read-only") || strings.Contains(text, "the Task section") {
		t.Errorf("preface:\n%.600s", text)
	}
}
