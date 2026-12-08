package cli

import (
	"strings"
	"testing"
)

// asagao mcp --allow-write stops before the server starts on a wrong value, and with
// --read-only (Issue #188).
func TestMCPAllowWriteRefused(t *testing.T) {
	writeCLIEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--read-only", "--allow-write", "add_comment"}, "--read-only"},
		{[]string{"--allow-write", "update_tsk"}, "update_tsk"},
		{[]string{"--allow-write", "add_comment", "--allow-write", "get_task"}, "get_task"},
		{[]string{"--allow-write", ""}, "--allow-write"},
	} {
		out, err := runCLI(t, append([]string{"mcp"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v\n%s", tc.args, err, out)
		}
	}
}

// --help says how to write --allow-write.
func TestMCPAllowWriteHelp(t *testing.T) {
	writeCLIEnv(t)
	out, err := runCLI(t, "mcp", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--allow-write", "update_task:append_custom_fields=PR", "--read-only"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}
