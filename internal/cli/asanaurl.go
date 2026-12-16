package cli

import (
	"strings"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
)

// Asana URLs as arguments (Issue #239): where a command asks for a task or a project, the
// URL Asana shows in the browser is read as its gid, as the MCP tools do. What a command
// asks for is read from its Use: a positional argument or a flag whose placeholder is a
// task's (<gid>, <task>, <task-gid>, <asana-task-gid>, <parent-gid>) or a project's
// (<project>); a flag of a list (--add <task>...) has each of its values read.
// The flags --parent and --project always are. Any other argument (a name, a text) is
// kept as it is, a URL or not.

var (
	taskPlaceholders    = map[string]bool{"gid": true, "task": true, "task-gid": true, "asana-task-gid": true, "parent-gid": true}
	projectPlaceholders = map[string]bool{"project": true}
)

// sliceValue is a flag of a list (pflag.SliceValue: StringSlice, StringArray).
type sliceValue interface {
	GetSlice() []string
	Replace([]string) error
}

// urlConv is how an argument with placeholder p is read (nil: as it is).
func urlConv(p string) func(string) string {
	switch {
	case taskPlaceholders[p]:
		return usecase.TaskArg
	case projectPlaceholders[p]:
		return usecase.ProjectArg
	}
	return nil
}

// usePlaceholders reads use (a command's Use) into the placeholders of its positional
// arguments, in order (variadic: the last one ends in "..."), and of its flags by name.
func usePlaceholders(use string) (positional []string, variadic bool, flags map[string]string) {
	flags = map[string]string{}
	words := strings.Fields(use)
	if len(words) > 0 {
		words = words[1:] // the command's name
	}
	flag := ""
	for _, w := range words {
		t := strings.TrimLeft(w, "[(")
		if strings.HasPrefix(t, "--") {
			flag = strings.TrimRight(strings.SplitN(strings.TrimPrefix(t, "--"), "=", 2)[0], "])")
			continue
		}
		if !strings.HasPrefix(t, "<") {
			if t != "|" {
				flag = ""
			}
			continue
		}
		t = strings.TrimRight(t, "])")
		dots := strings.HasSuffix(t, "...")
		t = strings.TrimSuffix(t, "...")
		name, _, _ := strings.Cut(strings.TrimPrefix(t, "<"), ">")
		if flag != "" {
			flags[flag] = name
			flag = ""
			continue
		}
		positional = append(positional, name)
		variadic = dots
	}
	return positional, variadic, flags
}

// asanaURLArgs rewrites, in place, the Asana URLs of cmd's task and project arguments
// (args, as cobra gives them to the command) and flags as their gids.
func asanaURLArgs(cmd *cobra.Command, args []string) {
	positional, variadic, flags := usePlaceholders(cmd.Use)
	for i := range args {
		j := i
		if j >= len(positional) {
			if !variadic || len(positional) == 0 {
				break
			}
			j = len(positional) - 1
		}
		if conv := urlConv(positional[j]); conv != nil {
			args[i] = conv(args[i])
		}
	}
	flags["parent"], flags["project"] = "parent-gid", "project"
	if cmd == cmd.Root() { // the TUI's --task (Issue #281); chat's --task is a switch
		flags["task"] = "task"
	}
	for name, p := range flags {
		conv := urlConv(p)
		f := cmd.Flags().Lookup(name)
		if conv == nil || f == nil || !f.Changed {
			continue
		}
		if sv, ok := f.Value.(sliceValue); ok { // --add <task>...
			vs := sv.GetSlice()
			out := make([]string, len(vs))
			changed := false
			for i, v := range vs {
				out[i] = conv(v)
				changed = changed || out[i] != v
			}
			if changed {
				_ = sv.Replace(out)
			}
			continue
		}
		if f.Value.Type() != "string" {
			continue
		}
		if v := f.Value.String(); conv(v) != v {
			_ = f.Value.Set(conv(v))
		}
	}
}
