package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// runArgs runs `asagao <args>` with ASAGAO_LANG=lang and settings that say nothing of the
// language, and returns what it printed and its error (Issue #212).
func runArgs(t *testing.T, lang string, args ...string) (string, error) {
	t.Helper()
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	w := Wiring{
		MigrateLegacyDirs: func() error { return nil },
		LoadSettings:      func() (settings.Config, error) { return settings.Default(), nil },
		Getenv:            func(k string) string { return map[string]string{"ASAGAO_LANG": lang}[k] },
	}
	root := newRoot(&app{wiring: w})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestUnknownSubcommandFails(t *testing.T) {
	out, err := runArgs(t, "en", "task", "lst")
	if err == nil {
		t.Fatalf("asagao task lst succeeded; printed %q", out)
	}
	msg := err.Error()
	for _, want := range []string{`unknown command "lst" for "asagao task"`, "Did you mean this?", "\tlist", "asagao task --help"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if strings.Contains(out, "Available Commands") {
		t.Errorf("the help was printed with the error: %q", out)
	}
	if _, err := runArgs(t, "ja", "task", "lst"); err == nil || !strings.Contains(err.Error(), "asagao task --help で確かめられます") {
		t.Errorf("ja: %v", err)
	}
}

func TestParentWithoutArgumentsPrintsHelp(t *testing.T) {
	out, err := runArgs(t, "en", "comment")
	if err != nil {
		t.Fatalf("asagao comment: %v", err)
	}
	if !strings.Contains(out, "Available Commands") || !strings.Contains(out, "asagao comment [command]") {
		t.Errorf("no help: %q", out)
	}
	if strings.Contains(out, "asagao comment [flags]") {
		t.Errorf("the usage says the group takes flags: %q", out)
	}
}

// A group of commands reads no settings when it only prints its help, as before.
func TestParentWithoutArgumentsReadsNoSettings(t *testing.T) {
	read := false
	root := newRoot(&app{wiring: Wiring{
		MigrateLegacyDirs: func() error { read = true; return nil },
		LoadSettings:      func() (settings.Config, error) { read = true; return settings.Default(), nil },
	}})
	root.SetOut(&bytes.Buffer{})
	root.SetArgs([]string{"time"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if read {
		t.Error("asagao time read the settings to print its help")
	}
}

func TestArgumentCountErrors(t *testing.T) {
	cases := []struct {
		lang string
		args []string
		want []string
	}{
		{"ja", []string{"comment", "add", "123"}, []string{"asagao comment add には <task-gid> <comment> が要ります", "asagao comment add --help"}},
		{"en", []string{"comment", "add", "123"}, []string{"asagao comment add needs <task-gid> <comment>", "see asagao comment add --help"}},
		{"ja", []string{"task", "show", "1", "2"}, []string{"asagao task show が受けつける引数は [<gid>] です", "2 個", "asagao task show --help"}},
		{"en", []string{"task", "show", "1", "2"}, []string{"asagao task show takes [<gid>] (got 2 arguments", "asagao task show --help"}},
		{"ja", []string{"agent-guide", "x"}, []string{"asagao agent-guide は引数を受けつけません", `"x"`}},
		{"en", []string{"agent-guide", "x"}, []string{"asagao agent-guide takes no arguments (got \"x\"", "asagao agent-guide --help"}},
		// A Use with flags in it ("projects [--team <team>]") still says it takes no arguments.
		{"en", []string{"template", "projects", "x"}, []string{"asagao template projects takes no arguments"}},
	}
	for _, c := range cases {
		out, err := runArgs(t, c.lang, c.args...)
		if err == nil {
			t.Errorf("%s %v succeeded: %q", c.lang, c.args, out)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s %v: %q lacks %q", c.lang, c.args, err.Error(), w)
			}
		}
		if strings.Contains(err.Error(), "arg(s)") {
			t.Errorf("%s %v: cobra's words are left: %q", c.lang, c.args, err.Error())
		}
	}
}

// The language of an error about the arguments follows the setting when the environment
// says nothing, and a word with control characters is quoted, not printed raw.
func TestArgumentErrorLanguageAndControls(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	i18n.SetDefault(i18n.Ja)
	root := newRoot(&app{wiring: Wiring{
		MigrateLegacyDirs: func() error { return nil },
		LoadSettings: func() (settings.Config, error) {
			cfg := settings.Default()
			cfg.UI.Language = "en"
			return cfg, nil
		},
		Getenv: func(string) string { return "" },
	}})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"agent-guide", "\x1b[31mred"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "takes no arguments") {
		t.Fatalf("not in the setting's English: %v", err)
	}
	if strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("a raw ESC in %q", err.Error())
	}
	_, err = runArgs(t, "en", "project", "brief")
	if err == nil || !strings.Contains(err.Error(), "needs <project> (see") {
		t.Errorf("project brief: %v (flags are not needed)", err)
	}
}

// Every command that groups others refuses an unknown subcommand, so a command added
// later is covered too (Issue #212).
func TestEveryParentRefusesUnknownSubcommands(t *testing.T) {
	var parents [][]string
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		for _, sub := range c.Commands() {
			p := append(append([]string{}, path...), sub.Name())
			// (one that runs itself, as project brief does, checks its own arguments; sync,
			// which takes none, refuses them as unknown subcommands)
			if sub.HasSubCommands() && (sub.Annotations[annParent] != "" || sub.Name() == "sync") {
				parents = append(parents, p)
			} else if sub.HasSubCommands() && sub.Args == nil {
				t.Errorf("asagao %s groups commands but takes any argument", strings.Join(p, " "))
			}
			walk(sub, p)
		}
	}
	walk(NewRoot(Wiring{}), nil)
	if len(parents) < 10 {
		t.Fatalf("only %d groups found: %v", len(parents), parents)
	}
	for _, p := range parents {
		_, err := runArgs(t, "en", append(append([]string{}, p...), "no-such-command")...)
		want := `unknown command "no-such-command" for "asagao ` + strings.Join(p, " ") + `"`
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("asagao %s no-such-command: %v, want %q", strings.Join(p, " "), err, want)
		}
	}
}

// Every command that runs says which arguments it takes (Issue #220): one that takes
// some names them in its Use, the others take none.
func TestEveryLeafChecksItsArguments(t *testing.T) {
	var leaves int
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
			if sub.HasSubCommands() {
				continue
			}
			leaves++
			if sub.Args == nil {
				t.Errorf("%s takes any argument", sub.CommandPath())
				continue
			}
			if sub.Args(sub, []string{"x"}) == nil && usedArgs(sub) == "" {
				t.Errorf("%s takes an argument its Use (%q) does not name", sub.CommandPath(), sub.Use)
			}
		}
	}
	walk(NewRoot(Wiring{}))
	if leaves < 50 {
		t.Fatalf("only %d commands found", leaves)
	}
}

func TestCommandsWithoutArgumentsRefuseThem(t *testing.T) {
	for _, path := range [][]string{{"mcp"}, {"keys"}, {"auth", "status"}, {"task", "list"}, {"completion", "bash"}} {
		args := append(append([]string{}, path...), "foo")
		_, err := runArgs(t, "en", args...)
		want := "asagao " + strings.Join(path, " ") + ` takes no arguments (got "foo"`
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("asagao %s: %v, want %q", strings.Join(args, " "), err, want)
		}
	}
	_, err := runArgs(t, "ja", "keys", "foo")
	if err == nil || !strings.Contains(err.Error(), "asagao keys は引数を受けつけません") {
		t.Errorf("asagao keys foo (ja): %v", err)
	}
}

func TestCompletionRefusesUnknownShell(t *testing.T) {
	_, err := runArgs(t, "en", "completion", "lst")
	if err == nil || !strings.Contains(err.Error(), `unknown command "lst" for "asagao completion"`) {
		t.Errorf("asagao completion lst: %v", err)
	}
}

// The script goes where the caller set the output after the root was made.
func TestCompletionScriptGoesToTheOutput(t *testing.T) {
	out, err := runArgs(t, "en", "completion", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "bash completion") {
		t.Errorf("asagao completion bash printed %.200q", out)
	}
}

// git scan and inbox read take any number of IDs: they are not refused.
func TestCommandsTakingManyArgumentsKeepThem(t *testing.T) {
	for _, path := range [][]string{{"git", "scan"}, {"inbox", "read"}, {"inbox", "unread"}} {
		c, rest, err := NewRoot(Wiring{}).Find(path)
		if err != nil || len(rest) != 0 {
			t.Fatalf("%v: %v %v", path, err, rest)
		}
		if err := c.Args(c, []string{"a", "b", "c"}); err != nil {
			t.Errorf("%s a b c: %v", c.CommandPath(), err)
		}
	}
}
