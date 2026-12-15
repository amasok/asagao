package cli

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/config"
)

// The commands that delete something answer to both rm and delete (#216, design 2.1).
func TestDeleteCommandsTakeRmAndDelete(t *testing.T) {
	root := newTestRoot("")
	for _, c := range []struct {
		parent []string
		name   string // the name the command is listed under
	}{
		{[]string{"task"}, "rm"},
		{[]string{"project"}, "rm"},
		{[]string{"project", "brief"}, "rm"},
		{[]string{"section"}, "rm"},
		{[]string{"tag"}, "rm"},
		{[]string{"searches"}, "rm"},
		{[]string{"comment"}, "delete"},
		{[]string{"time"}, "delete"},
	} {
		path := strings.Join(append(append([]string{}, c.parent...), c.name), " ")
		want, _, err := root.Find(append(append([]string{}, c.parent...), c.name))
		if err != nil || want.Name() != c.name {
			t.Fatalf("%s: not found (%v)", path, err)
		}
		for _, verb := range []string{"rm", "delete"} {
			got, rest, err := root.Find(append(append([]string{}, c.parent...), verb, "123"))
			if err != nil || got != want || len(rest) != 1 {
				t.Errorf("%s: %q should run %q, got %q (rest %v, %v)", path, verb, path, got.CommandPath(), rest, err)
			}
		}
	}
	// task detach keeps its name: rm and delete under task are the task delete (design 2.2)
	detach, _, err := root.Find([]string{"task", "detach"})
	if err != nil || detach.Name() != "detach" {
		t.Fatalf("task detach: not found (%v)", err)
	}
	if len(detach.Aliases) != 0 {
		t.Errorf("task detach should have no aliases: %v", detach.Aliases)
	}
}

// Every command with --yes also takes -y, which means the same (#216, design 3.2).
func TestEveryYesFlagTakesY(t *testing.T) {
	root := newTestRoot("")
	var withYes []string
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if f := c.LocalNonPersistentFlags().Lookup("yes"); f != nil {
			withYes = append(withYes, c.CommandPath())
			if f.Shorthand != "y" {
				t.Errorf("%s: --yes has no -y", c.CommandPath())
			}
			if err := c.ParseFlags([]string{"-y"}); err != nil {
				t.Errorf("%s -y: %v", c.CommandPath(), err)
			} else if yes, _ := c.Flags().GetBool("yes"); !yes {
				t.Errorf("%s: -y does not set --yes", c.CommandPath())
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	sort.Strings(withYes)
	want := []string{
		"asagao chat apply", // Issue #262 段 4
		"asagao comment delete",
		"asagao local send",
		"asagao project fields",
		"asagao project rm",
		"asagao reset",
		"asagao section rm",
		"asagao tag rm",
		"asagao task copy-local",
		"asagao task detach",
		"asagao task rm",
		"asagao time delete",
	}
	if strings.Join(withYes, "\n") != strings.Join(want, "\n") {
		t.Errorf("commands with --yes:\n%s\nwant (the 10 of design 3.1 and reset):\n%s",
			strings.Join(withYes, "\n"), strings.Join(want, "\n"))
	}
}

// reset goes ahead over unsent changes with --yes, -y or the former --force (#216, design 3.2).
func TestResetYesYAndForce(t *testing.T) {
	for _, flag := range []string{"--yes", "-y", "--force"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			ctx := context.Background()
			if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			dbPath := filepath.Join(config.DataDir(), "store.db")
			st := createStoreAt(t, dbPath)
			now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.Local)
			if _, err := createTaskGID(ctx, localFor(st), createOpts{name: "牛乳を買う"}, now); err != nil {
				t.Fatal(err)
			}
			_ = st.Close()

			out, err := runCLI(t, "reset", flag)
			if err != nil {
				t.Fatalf("reset %s: %v\n%s", flag, err, out)
			}
			// --force is not deprecated: scripts using it see no new warning (design 3.2)
			if strings.Contains(strings.ToLower(out), "deprecated") {
				t.Errorf("reset %s should print no deprecation warning:\n%s", flag, out)
			}
			st = createStoreAt(t, dbPath)
			defer st.Close()
			if n, _ := st.UnsentCount(ctx); n != 0 {
				t.Fatalf("reset %s should drop the unsent change: %d left", flag, n)
			}
		})
	}
}

// The help of reset lists --yes (with -y) first and --force as its former name.
func TestResetHelpListsYesFirst(t *testing.T) {
	out, err := runCLI(t, "reset", "--help")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(out, "Flags:")
	if i < 0 {
		t.Fatalf("reset --help has no Flags section:\n%s", out)
	}
	flags := out[i:]
	yes, force := strings.Index(flags, "-y, --yes"), strings.Index(flags, "--force")
	if yes < 0 || force < 0 || yes > force || !strings.Contains(out, "The same as --yes") {
		t.Errorf("reset --help:\n%s", out)
	}
}
