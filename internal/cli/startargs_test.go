package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/tui"
)

// startParsed parses args as the root does (flags, then the Asana URLs as gids) and gives
// where the TUI would start.
func startParsed(t *testing.T, args ...string) (*cobra.Command, tui.StartAt, error) {
	t.Helper()
	a := &app{wiring: testWiring()}
	root := newRoot(a)
	cmd, rest, err := root.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	asanaURLArgs(cmd, cmd.Flags().Args())
	if cmd != root {
		return cmd, tui.StartAt{}, nil
	}
	start, err := a.startArgs(cmd)
	return cmd, start, err
}

// Every check of design.md 1.3 refuses before the store is opened (the TUI is not
// started), and the error never shows the value given.
func TestStartArgsRefused(t *testing.T) {
	long := strings.Repeat("あ", 90) // 270 bytes
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--project", ""}, "--project"},
		{[]string{"--project", "   "}, "--project"},
		{[]string{"--view", "x", "--project", " "}, "--project"},
		{[]string{"--task", ""}, "--task"},
		{[]string{"--project", long}, "256"},
		{[]string{"--view", "SECRETv", "--project", "p\x1b[31m"}, "--project"},
		{[]string{"--project", "SECRET\nx"}, "--project"},
		{[]string{"--project", "SECRET\tx"}, "--project"},
		{[]string{"--project", "SECRET‮x"}, "--project"},
		{[]string{"--project", "SECRET\xffx"}, "--project"},
		{[]string{"--project", "p", "--view", "SECRET\x07"}, "--view"},
		{[]string{"--task", "SECRET見積もり"}, "--task"},
		{[]string{"--task", "https://app.asana.com/0/1210000000000001/list"}, "--task"},
		{[]string{"--task", "gh:new:SECRET"}, "--task"},
		{[]string{"--task", "gh:new:abcdefghijklmnopqrstuv"}, "gh:new:"},
		{[]string{"--task", "gh:PVT_SECRET"}, "--task"}, // a Project, not an item
		{[]string{"--task", "gh:PR_SECRET"}, "--task"},
		{[]string{"--task", "local:SECRET"}, "local:"},
		{[]string{"--view", "SECRET"}, "--view"},
	} {
		dir := t.TempDir()
		t.Setenv("XDG_DATA_HOME", dir)
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		_, err := runCLI(t, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.args, err)
			continue
		}
		msg := i18n.Message(i18n.Ja, err) + i18n.Message(i18n.En, err)
		if strings.Contains(msg, "SECRET") || strings.Contains(msg, "\x1b") || strings.Contains(msg, long) {
			t.Errorf("%q: the value is in the error: %q", c.args, msg)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "asagao", "store.db")); statErr == nil {
			t.Errorf("%q: the store was opened", c.args)
		}
	}
}

// What passes reaches the TUI as it was given (a name trimmed, an Asana URL as its gid).
func TestStartArgsGiven(t *testing.T) {
	taskURL := "https://app.asana.com/0/1210000000000001/1210000000000002"
	projectURL := "https://app.asana.com/0/1210000000000001/list"
	for _, c := range []struct {
		args []string
		want tui.StartAt
	}{
		{nil, tui.StartAt{}},
		{[]string{"--project", projectURL}, tui.StartAt{Project: "1210000000000001"}},
		{[]string{"--task", taskURL}, tui.StartAt{Task: "1210000000000002"}},
		{[]string{"--project", " 窓口 ", "--view", " 今週 "}, tui.StartAt{Project: "窓口", View: "今週"}},
		{[]string{"--task", "desk:01JG0000000000000000000000", "--view", "v"}, tui.StartAt{Task: "desk:01JG0000000000000000000000", View: "v"}},
		{[]string{"--task", "gh:PVTI_lADOAbc", "--offline"}, tui.StartAt{Task: "gh:PVTI_lADOAbc"}},
		{[]string{"--project", "家族👨‍👩‍👧"}, tui.StartAt{Project: "家族👨‍👩‍👧"}},
		{[]string{"--project", "gh:PVT_kwDO", "--task", "1203455468597469"}, tui.StartAt{Project: "gh:PVT_kwDO", Task: "1203455468597469"}},
	} {
		_, got, err := startParsed(t, c.args...)
		if err != nil || got != c.want {
			t.Errorf("%q: %+v %v", c.args, got, err)
		}
	}
}

// The root's --project before a command is the command's, as before (cobra passes it on).
func TestStartArgsSubcommandProject(t *testing.T) {
	for _, args := range [][]string{{"task", "list", "--project", "X"}, {"--project", "X", "task", "list"}} {
		cmd, _, err := startParsed(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Name() != "list" {
			t.Fatalf("%q: %s", args, cmd.CommandPath())
		}
		if v, _ := cmd.Flags().GetString("project"); v != "X" {
			t.Errorf("%q: --project = %q", args, v)
		}
	}
	// chat list's --task is a switch: not read as a URL
	cmd, _, err := startParsed(t, "chat", "list", "--task")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := cmd.Flags().GetBool("task"); !v {
		t.Errorf("chat --task = %v", v)
	}
}
