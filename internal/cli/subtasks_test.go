package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// subtasksCLIEnv adds to p1 a milestone M with S (completed) under it, G under S, and D
// (open) under M.
func subtasksCLIEnv(t *testing.T) {
	t.Helper()
	path := writeCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertTasks(context.Background(), []asana.Task{
		{GID: "m", Name: "マイルストーン", ResourceSubtype: "milestone", Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1")}}},
		{GID: "s", Name: "終わった段", Completed: true, Workspace: ref("w1"), Parent: ref("m")},
		{GID: "g", Name: "孫", Workspace: ref("w1"), Parent: ref("s")},
		{GID: "d", Name: "残り", Workspace: ref("w1"), Parent: ref("m")},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTaskListIncludeSubtasks(t *testing.T) {
	subtasksCLIEnv(t)
	stdout, stderr, err := runCLISplit(t, "--json", "task", "list", "--project", "p1", "--type", "milestone", "--include-subtasks", "--offline")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var rows []readmodel.TaskSummary
	if err := json.Unmarshal([]byte(stdout), &rows); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.GID)
	}
	if !slices.Contains(got, "g") || slices.Contains(got, "s") || got[0] != "m" || len(got) != 3 {
		t.Errorf("rows = %v", got)
	}

	out, err := runCLI(t, "task", "list", "--project", "p1", "--type", "milestone", "--include-subtasks", "--offline")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// 孫 is two levels below the milestone (its completed parent is not listed)
	if !strings.Contains(out, "    孫") || !strings.Contains(out, "  残り") {
		t.Errorf("indent:\n%s", out)
	}
}

func TestTaskListSubtasksRefused(t *testing.T) {
	subtasksCLIEnv(t)
	for _, args := range [][]string{
		{"task", "list", "--type", "section"},
		{"task", "list", "--include-subtasks", "--where", "local"},
		{"task", "list", "--project", "p1", "--include-subtasks", "--group-by", "section"},
	} {
		if out, err := runCLI(t, args...); err == nil {
			t.Errorf("%v: not refused\n%s", args, out)
		}
	}
}

// task list --output writes what --json prints, 0600, and says so on stderr (#164).
func TestTaskListOutput(t *testing.T) {
	subtasksCLIEnv(t)
	args := []string{"task", "list", "--project", "p1", "--include-subtasks", "--offline"}
	want, _, err := runCLISplit(t, append([]string{"--json"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "tasks.json")
	stdout, stderr, err := runCLISplit(t, append(args, "--output", file)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	b, _ := os.ReadFile(file)
	fi, _ := os.Stat(file)
	if string(b) != want || fi.Mode().Perm() != 0o600 || stdout != "" || !strings.Contains(stderr, file) {
		t.Errorf("file %q (mode %v)\nwant %q\nstdout %q stderr %q", b, fi.Mode().Perm(), want, stdout, stderr)
	}
	// a plain list, and "-" for stdout
	stdout, _, err = runCLISplit(t, "task", "list", "--project", "p1", "--offline", "--output", "-")
	var rows []readmodel.TaskSummary
	if err != nil || json.Unmarshal([]byte(stdout), &rows) != nil || len(rows) == 0 {
		t.Errorf("--output -: %v %q", err, stdout)
	}
	// a symbolic link is refused, its target untouched
	target := filepath.Join(t.TempDir(), "keep.txt")
	_ = os.WriteFile(target, []byte("keep"), 0o644)
	link := filepath.Join(t.TempDir(), "link.json")
	_ = os.Symlink(target, link)
	if _, _, err := runCLISplit(t, append(args, "--output", link)...); err == nil {
		t.Error("symlink accepted")
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("target became %q", b)
	}
}

func TestTreeDepths(t *testing.T) {
	ref := func(gs ...string) []readmodel.TaskRef {
		var out []readmodel.TaskRef
		for _, g := range gs {
			out = append(out, readmodel.TaskRef{GID: g})
		}
		return out
	}
	tasks := []readmodel.TaskSummary{
		{GID: "m", Ancestors: ref("root")}, // its parent not listed: a row
		{GID: "a", Ancestors: ref("root", "m")},
		{GID: "g", Ancestors: ref("root", "m", "a", "hidden")},
	}
	if got := treeDepths(tasks); !slices.Equal(got, []int{0, 1, 3}) {
		t.Errorf("depths = %v", got)
	}
}
