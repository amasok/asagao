package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// urlSlots lists, for every command, the positional arguments and the flags where an Asana
// URL is read as a gid (what asanaURLArgs would rewrite), as "path: <slot> (kind)".
func urlSlots(root *cobra.Command) []string {
	var out []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		path := strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), root.Name()))
		positional, variadic, flags := usePlaceholders(c.Use)
		for i, p := range positional {
			if urlConv(p) != nil {
				kind := "task"
				if projectPlaceholders[p] {
					kind = "project"
				}
				v := ""
				if variadic && i == len(positional)-1 {
					v = "..."
				}
				out = append(out, fmt.Sprintf("%s: arg%d <%s>%s (%s)", path, i, p, v, kind))
			}
		}
		flags["parent"], flags["project"] = "parent-gid", "project"
		for name, p := range flags {
			if urlConv(p) == nil || c.Flags().Lookup(name) == nil {
				continue
			}
			kind := "task"
			if projectPlaceholders[p] {
				kind = "project"
			}
			out = append(out, fmt.Sprintf("%s: --%s <%s> (%s)", path, name, p, kind))
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(root)
	slices.Sort(out)
	return out
}

// Every command's Use is read; what is read as a task or a project must be a task or a
// project: a text argument (a name, a note, a comment, a keyword, a question, a path) is
// never one of the slots. Reviewing the list is the point: a new command shows up here.
func TestAsanaURLSlotsAreOnlyTasksAndProjects(t *testing.T) {
	root := newTestRoot(unreachableAsana(t))
	slots := urlSlots(root)
	if len(slots) < 20 {
		t.Fatalf("only %d slots found: %v", len(slots), slots)
	}
	notText := []string{"<name>", "<text>", "<question", "<keyword", "<path>", "<file>", "<title>", "<new-name>", "<duration>", "<color>", "<template>", "<tag>", "<section>", "<user>", "<goal>", "<portfolio>", "<desk:"}
	for _, s := range slots {
		for _, bad := range notText {
			if strings.Contains(s, bad) {
				t.Errorf("a text is read as a URL: %s", s)
			}
		}
	}
	// the arguments of the commands that give a project a text or a task a text stay out
	has := func(sub string) bool {
		for _, s := range slots {
			if strings.Contains(s, sub) {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"task show: arg0 <gid>", "project show: arg0 <project>", "task create: --parent <parent-gid>", "pr link: arg0 <task-gid>"} {
		if !has(want) {
			t.Errorf("missing slot %q in %v", want, slots)
		}
	}
	t.Log("\n" + strings.Join(slots, "\n"))
}

// A text that is an Asana URL reaches the command untouched: the comment, the question,
// the keyword, the new name, the section and the tag.
func TestAsanaURLTextArgsUntouchedByUse(t *testing.T) {
	u := "https://app.asana.com/0/1210000000000001/1210000000000002"
	for _, tc := range []struct {
		use  string
		args []string
		want []string
	}{
		{"comment <asana-task-gid> <text>", []string{u, u}, []string{"1210000000000002", u}},
		{"rename <tag> <new-name>", []string{u, u}, []string{u, u}},
		{"search <keyword>...", []string{u, u}, []string{u, u}},
		{"create <name> [--team <team> | --local-only]", []string{u}, []string{u}},
		{"duplicate <project> [name] [--team <team>]", []string{u, u}, []string{"1210000000000001", u}},
		{"add <task-gid> <duration>", []string{u, u}, []string{"1210000000000002", u}},
		{"rm <section> --project <project> --yes", []string{u}, []string{u}},
		{"show [<task-gid> | <PR>]", []string{u}, []string{"1210000000000002"}},
		{"show [<task-gid> | <PR>]", []string{"owner/repo#1"}, []string{"owner/repo#1"}},
		{"api <path>", []string{u}, []string{u}},
		{"noargs", []string{u}, []string{u}},
		{"", []string{u}, []string{u}},
	} {
		cmd := &cobra.Command{Use: tc.use}
		args := slices.Clone(tc.args)
		asanaURLArgs(cmd, args)
		if !slices.Equal(args, tc.want) {
			t.Errorf("%q %v -> %v, want %v", tc.use, tc.args, args, tc.want)
		}
	}
}

// Flags: only a changed flag of a task or project placeholder is rewritten; other flags
// that hold a text are not, nor a flag that was not given (its default stays).
func TestAsanaURLFlagsAttack(t *testing.T) {
	u := "https://app.asana.com/0/1210000000000001/1210000000000002"
	var notes, title, section, parent, project string
	var add []string
	cmd := &cobra.Command{Use: "x <gid> [--notes <text>] [--title <title>] [--section <section>] [--add <task>]..."}
	cmd.Flags().StringVar(&notes, "notes", "", "")
	cmd.Flags().StringVar(&title, "title", u, "")
	cmd.Flags().StringVar(&section, "section", "", "")
	cmd.Flags().StringVar(&parent, "parent", u, "") // the default is not given: stays
	cmd.Flags().StringVar(&project, "project", "", "")
	cmd.Flags().StringSliceVar(&add, "add", nil, "")
	if err := cmd.ParseFlags([]string{"--notes", u, "--section", u, "--project", "  " + u + "\n", "--add", u + "x," + u + "?a=1"}); err != nil {
		t.Fatal(err)
	}
	asanaURLArgs(cmd, nil)
	if notes != u || title != u || section != u || parent != u {
		t.Errorf("a text flag was rewritten: notes %q title %q section %q parent %q", notes, title, section, parent)
	}
	if project != "1210000000000001" {
		t.Errorf("project %q", project)
	}
	if len(add) != 2 || add[0] != u+"x" || add[1] != "1210000000000002" {
		t.Errorf("add = %q", add)
	}
	// a flag that is not a string (bool, int) is left alone, whatever its name
	var b bool
	cmd = &cobra.Command{Use: "x"}
	cmd.Flags().BoolVar(&b, "parent", false, "")
	_ = cmd.ParseFlags([]string{"--parent"})
	asanaURLArgs(cmd, nil)
	if !b {
		t.Errorf("a bool flag was changed")
	}
}
