package cli

import (
	"strings"
	"testing"
)

// The CLI names the fields of local-only data with its flags (--due, ...), not with MCP's
// arguments (due_on, ...); MCP keeps its words.
func TestDeskFieldsInCLIWords(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "project", "create", "下書き", "--local-only")
	lp := decode[projectWriteResult](t, out).ProjectGID

	mcpFields := []string{"due_on", "start_on", "completed", "assignee,", "notes,", "custom_fields", "owner,", "archived"}
	for _, c := range []struct {
		args []string
		want []string
	}{
		// (an assignee is not refused as a field now: a local task has its own, Issue #296)
		{[]string{"task", "field", g, "作業ステータス", "未着手"}, []string{"カスタムフィールド", "--due", "担当者、前提 (task depend)）"}},
		{[]string{"project", "edit", lp, "--owner", "me"}, []string{"--owner", "--name", "--color"}},
	} {
		_, _, err := runCLISplit(t, c.args...)
		if err == nil {
			t.Errorf("%v should be refused", c.args)
			continue
		}
		msg := cliMessage(err)
		for _, w := range mcpFields {
			if strings.Contains(msg, w) {
				t.Errorf("%v: %q says %q (MCP's field)", c.args, msg, w)
			}
		}
		for _, w := range c.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%v: %q should say %q", c.args, msg, w)
			}
		}
		if strings.Contains(err.Error(), "--") {
			t.Errorf("%v: MCP's words %q changed", c.args, err.Error())
		}
	}
}
