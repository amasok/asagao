package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// Issue #271: views save --column (repeated, in order) is saved and shown by views list;
// an unknown column is an error and writes nothing.
func TestViewsSaveColumns(t *testing.T) {
	viewsCLIEnv(t)
	if out, err := runCLI(t, "views", "save", "今日", "--project", "新居", "--column", "Due", "--column", " tags "); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "views", "save", "素", "--project", "新居", "--column", "none"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "views", "save", "決めない", "--project", "新居"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := runCLI(t, "views", "list")
	if err != nil || !strings.Contains(out, "columns=due,tags") || !strings.Contains(out, "columns=none") {
		t.Fatalf("views list: %v\n%s", err, out)
	}
	b, err := os.ReadFile(config.ViewsFilePath())
	if err != nil || strings.Count(string(b), "columns =") != 2 {
		t.Fatalf("file:\n%s", b)
	}

	for _, cols := range [][]string{{"foo"}, {"none", "due"}, {"due", "due"}, {"field:見積もり"}} {
		args := []string{"views", "save", "bad", "--project", "新居"}
		for _, c := range cols {
			args = append(args, "--column", c)
		}
		if out, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "columns") {
			t.Errorf("%q: %v\n%s", cols, err, out)
		}
	}
	if after, _ := os.ReadFile(config.ViewsFilePath()); string(after) != string(b) {
		t.Errorf("a refused view was written:\n%s", after)
	}
}
