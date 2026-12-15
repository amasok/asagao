package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/asana"
)

// Issue #239: the CLI takes the URL of a task or a project where it asks for one, as MCP.
func TestCLITakesAsanaURLs(t *testing.T) {
	path := writeCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "1210000000000001", Name: "URL のプロジェクト"}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "1210000000000002", Name: "照明を買う", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "1210000000000001"}}}}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, u := range []string{
		"https://app.asana.com/0/1210000000000001/1210000000000002",
		"https://app.asana.com/1/1209999999999999/project/1210000000000001/task/1210000000000002?focus=true",
	} {
		out, err := runCLI(t, "task", "show", u, "--offline")
		if err != nil || !strings.Contains(out, "照明を買う") {
			t.Errorf("task show %s: %v\n%s", u, err, out)
		}
	}
	out, err := runCLI(t, "project", "show", "https://app.asana.com/1/1209999999999999/project/1210000000000001/list", "--offline")
	if err != nil || !strings.Contains(out, "URL のプロジェクト") {
		t.Errorf("project show: %v\n%s", err, out)
	}
	// another host is not Asana's
	if out, err := runCLI(t, "task", "show", "https://app.asana.com.evil.example/0/1/1210000000000002", "--offline"); err == nil {
		t.Errorf("another host's URL read:\n%s", out)
	}
}

// What a command asks for is read from its Use: only its task and project arguments and
// flags are rewritten; a text that is a URL is kept.
func TestAsanaURLArgsByUse(t *testing.T) {
	taskURL := "https://app.asana.com/0/1210000000000001/1210000000000002"
	projectURL := "https://app.asana.com/0/1210000000000001/list"
	var before, section, project, parent string
	var add []string
	cmd := &cobra.Command{Use: "move <gid> <text> (--section <section> | --before <gid>) [--add <task>]..."}
	cmd.Flags().StringVar(&before, "before", "", "")
	cmd.Flags().StringVar(&section, "section", "", "")
	cmd.Flags().StringVar(&project, "project", "", "")
	cmd.Flags().StringVar(&parent, "parent", "", "")
	cmd.Flags().StringSliceVar(&add, "add", nil, "")
	if err := cmd.ParseFlags([]string{"--before", taskURL, "--section", taskURL, "--project", projectURL,
		"--parent", taskURL, "--add", taskURL + ",123"}); err != nil {
		t.Fatal(err)
	}
	args := []string{taskURL, taskURL}
	asanaURLArgs(cmd, args)
	if args[0] != "1210000000000002" || args[1] != taskURL {
		t.Errorf("args = %v", args)
	}
	if before != "1210000000000002" || section != taskURL || project != "1210000000000001" || parent != "1210000000000002" {
		t.Errorf("before %q section %q project %q parent %q", before, section, project, parent)
	}
	if !slices.Equal(add, []string{"1210000000000002", "123"}) {
		t.Errorf("add = %v", add)
	}

	// variadic: every argument
	cmd = &cobra.Command{Use: "done <gid>..."}
	args = []string{taskURL, "123", taskURL}
	asanaURLArgs(cmd, args)
	if !slices.Equal(args, []string{"1210000000000002", "123", "1210000000000002"}) {
		t.Errorf("variadic: %v", args)
	}
	// the rest of a question is text
	cmd = &cobra.Command{Use: "ask <gid> [question...]"}
	args = []string{taskURL, taskURL}
	asanaURLArgs(cmd, args)
	if args[0] != "1210000000000002" || args[1] != taskURL {
		t.Errorf("ask: %v", args)
	}
}
