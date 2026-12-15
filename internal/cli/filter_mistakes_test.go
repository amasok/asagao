package cli

import (
	"strings"
	"testing"
)

// A misspelt tag or field, a filter that contradicts itself, and a negative number are
// errors naming the flag (#237), as MCP has them: task list and search alike.
func TestTaskFilterMistakesAreErrors(t *testing.T) {
	groupByCLIEnv(t)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"--tag", "notag"}, []string{"--tag", "notag"}},
		{[]string{"--field", "存在しない=x"}, []string{"--field", "存在しない"}},
		{[]string{"--overdue", "--completed"}, []string{"--completed", "overdue"}},
		{[]string{"--due-after", "2026-12-01", "--due-before", "2026-11-01"}, []string{"--due-after"}},
		{[]string{"--modified-within", "-3"}, []string{"--modified-within:"}},
		{[]string{"--limit", "-1"}, []string{"--limit"}},
	} {
		for _, cmd := range [][]string{{"task", "list", "--offline"}, {"search", "ソファ"}} {
			args := append(append([]string{}, cmd...), tc.args...)
			out, err := runCLI(t, args...)
			if err == nil {
				t.Errorf("%v: should be refused\n%s", args, out)
				continue
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%v: error %q should mention %s", args, err, w)
				}
			}
		}
	}
}
