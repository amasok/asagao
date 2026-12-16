package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// Issue #270: a view's where says whose tasks task list --view lists: local the local-only
// ones placed in the project, none (all) Asana's and the local-only ones, asana Asana's.
func TestTaskListViewWhere(t *testing.T) {
	viewsCLIEnv(t)
	must := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	must("task", "create", "手元のメモ", "--local-only", "--project", "新居")

	must("views", "save", "手元", "--project", "新居", "--where", " LOCAL ")
	must("views", "save", "両方", "--project", "新居")
	must("views", "save", "全部", "--project", "新居", "--where", "all")
	must("views", "save", "Asana", "--project", "新居", "--where", "asana")
	b, err := os.ReadFile(config.ViewsFilePath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), "where =") != 2 || !strings.Contains(string(b), `where = "local"`) && !strings.Contains(string(b), `where = 'local'`) {
		t.Fatalf("where written (all is not):\n%s", b)
	}

	for view, want := range map[string]struct{ local, asana bool }{
		"手元": {true, false}, "両方": {true, true}, "全部": {true, true}, "Asana": {false, true},
	} {
		out := must("task", "list", "--project", "新居", "--view", view)
		if strings.Contains(out, "手元のメモ") != want.local || strings.Contains(out, "ソファを買う") != want.asana {
			t.Errorf("--view %s (local %v, asana %v):\n%s", view, want.local, want.asana, out)
		}
	}

	if out := must("views", "list"); !strings.Contains(out, "where=local") || !strings.Contains(out, "where=asana") || strings.Contains(out, "where=all") {
		t.Errorf("views list:\n%s", out)
	}

	// --where with --view is an error, whatever its value (asana too).
	for _, w := range []string{"asana", "local", "all"} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "手元", "--where", w)
		if err == nil || !strings.Contains(err.Error(), "--where") {
			t.Errorf("--where %s: %v\n%s", w, err, out)
		}
	}
	// github is not a view's where.
	if out, err := runCLI(t, "views", "save", "gh", "--project", "新居", "--where", "github"); err == nil || !strings.Contains(err.Error(), "where") {
		t.Errorf("--where github: %v\n%s", err, out)
	}
}
