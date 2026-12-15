//go:build unix

package cli

import (
	"strings"
	"testing"
)

// Wrong use of `task ask --tree` and `project ask` (Issue #262 stage 1): refused before the
// agent runs, and nothing is printed.
func TestAttackAskScopeCLI(t *testing.T) {
	askEnv(t, "echo 答え")
	for name, args := range map[string][]string{
		"tree of a GitHub task":    {"task", "ask", "gh:PVTI_x", "--tree", "--prompt-only", "q"},
		"tree without a question":  {"task", "ask", "t1", "--tree", "--prompt-only"},
		"project of a GitHub one":  {"project", "ask", "gh:PVT_x", "--prompt-only", "q"},
		"project of an empty name": {"project", "ask", "", "--prompt-only", "q"},
		"project of spaces":        {"project", "ask", "   ", "--prompt-only", "q"},
		"project without args":     {"project", "ask", "--prompt-only"},
		"project, question 2001":   {"project", "ask", "p1", "--prompt-only", strings.Repeat("あ", 2001)},
	} {
		out, _, err := runAskCLI(t, "", args...)
		if err == nil || strings.Contains(out, "<<<ASAGAO-TASK-") {
			t.Errorf("%s: err %v, out:\n%.300s", name, err, out)
		}
	}
	// A question with control characters does not make a heading.
	out, _, err := runAskCLI(t, "", "project", "ask", "p1", "--prompt-only", "a\x1b[31mb")
	if err != nil || strings.Contains(out, "\x1b") {
		t.Errorf("escape in the question: %v %q", err, out)
	}
}
