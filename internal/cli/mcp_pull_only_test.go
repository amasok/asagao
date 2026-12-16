package cli

import (
	"strings"
	"testing"
)

// asagao mcp --pull-only (Issue #272 段 2) stops before the server starts with --read-only,
// and with --allow-write naming a tool it hides.
func TestMCPPullOnlyRefused(t *testing.T) {
	writeCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--read-only", "--pull-only"}, "--read-only and --pull-only cannot be used together"},
		{[]string{"--pull-only", "--read-only", "--allow-write", "add_comment"}, "--pull-only"},
		{[]string{"--pull-only", "--allow-write", "duplicate_project"}, "duplicate_project cannot be used with --pull-only"},
		{[]string{"--pull-only", "--allow-write", "add_local_comment", "--allow-write", "create_task_from_template"}, "create_task_from_template"},
	} {
		out, err := runCLI(t, append([]string{"mcp"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v\n%s", tc.args, err, out)
		}
	}
}

// --pull-only gets to the server (mcpServer) as PullOnly.
func TestMCPPullOnlyOption(t *testing.T) {
	a := &app{}
	if s := a.mcpServer(mcpOptions{pullOnly: true}); !s.PullOnly || s.ReadOnly {
		t.Fatalf("PullOnly %v ReadOnly %v", s.PullOnly, s.ReadOnly)
	}
	if s := a.mcpServer(mcpOptions{}); s.PullOnly {
		t.Fatal("PullOnly without --pull-only")
	}
}

// --help says what --pull-only does.
func TestMCPPullOnlyHelp(t *testing.T) {
	writeCLIEnv(t)
	out, err := runCLI(t, "mcp", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--pull-only", "use --pull-only, or --read-only, to send nothing", "duplicate_project"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}
