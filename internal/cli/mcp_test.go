package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/mcpserver"
)

// asagao mcp --tool-prefix stops before the server starts on a wrong value, before
// --read-only with --allow-write and before --allow-write is read (Issue #258).
func TestMCPToolPrefixRefused(t *testing.T) {
	writeCLIEnv(t)
	for _, v := range []string{" ", "asagao_ ", "Asagao_", "asagao-", "abcdefghij0123456", "un", "a\x1b"} {
		for _, rest := range [][]string{nil, {"--read-only", "--allow-write", "add_comment"}, {"--allow-write", "nothing"}} {
			args := append([]string{"mcp", "--tool-prefix", v}, rest...)
			out, err := runCLI(t, args...)
			if err == nil || !strings.Contains(err.Error(), "--tool-prefix") {
				t.Errorf("%q: %v\n%s", args, err, out)
			}
		}
	}
}

// A value of --allow-write written with the prefix is refused as before, with a sentence
// that --allow-write takes the name without it.
func TestMCPAllowWriteWithPrefix(t *testing.T) {
	writeCLIEnv(t)
	for _, tc := range []struct {
		args []string
		hint bool
	}{
		{[]string{"--tool-prefix", "asagao_", "--allow-write", "asagao_add_comment"}, true},
		{[]string{"--tool-prefix", "asagao_", "--allow-write", "asagao_update_task:completed"}, true},
		{[]string{"--tool-prefix", "asagao_", "--allow-write", "asagao_nothing"}, false},
		{[]string{"--allow-write", "asagao_add_comment"}, false},
		{[]string{"--tool-prefix", "zz_", "--allow-write", "asagao_add_comment"}, false},
	} {
		out, err := runCLI(t, append([]string{"mcp"}, tc.args...)...)
		if err == nil {
			t.Fatalf("%q: taken\n%s", tc.args, out)
		}
		msg := i18n.Message(i18n.En, err)
		if got := strings.Contains(msg, "--allow-write takes the name without --tool-prefix"); got != tc.hint {
			t.Errorf("%q: %s", tc.args, msg)
		}
		if tc.hint && !strings.Contains(msg, "--tool-prefix: add_comment)") && !strings.Contains(msg, "--tool-prefix: update_task)") {
			t.Errorf("%q: %s", tc.args, msg)
		}
		if ja := i18n.Message(i18n.Ja, err); tc.hint && !strings.Contains(ja, "--tool-prefix を付けない名前") {
			t.Errorf("%q: %s", tc.args, ja)
		}
	}
}

// The server is given the prefix, and the line said when it starts names the tools with it.
func TestMCPToolPrefixServer(t *testing.T) {
	writeCLIEnv(t)
	p, err := mcpserver.ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{lang: i18n.En}
	if got := a.mcpServer(mcpOptions{toolPrefix: p}).ToolPrefix.String(); got != "asagao_" {
		t.Fatalf("ToolPrefix = %q", got)
	}
	if got := a.mcpServer(mcpOptions{}).ToolPrefix.String(); got != "" {
		t.Fatalf("ToolPrefix = %q", got)
	}
	en := tMCPToolPrefixNotice.F(i18n.En, "asagao_")
	ja := tMCPToolPrefixNotice.F(i18n.Ja, "asagao_")
	for _, s := range []string{en, ja} {
		if strings.Contains(s, "\n") || !strings.Contains(s, "asagao_add_comment") || !strings.Contains(s, "--tool-prefix") {
			t.Errorf("notice: %s", s)
		}
	}
	out, err := runCLI(t, "mcp", "--help")
	if err != nil || !strings.Contains(out, "--tool-prefix") {
		t.Fatalf("help: %v\n%s", err, out)
	}
}
