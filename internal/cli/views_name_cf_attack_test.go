package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// A view's name with an invisible format character (Unicode Cf) is refused by views save
// (also with --force), writes nothing, and views rm / task list --view with it find nothing
// (#276).
func TestViewsSaveNameCfAttack(t *testing.T) {
	viewsCLIEnv(t)
	names := map[string]string{
		"zwsp": "a" + string(rune(0x200b)) + "b",
		"zwj":  "ab" + string(rune(0x200d)),
		"bom":  string(rune(0xfeff)) + "ab",
		"shy":  "a" + string(rune(0x00ad)) + "b",
		"rlo":  "a" + string(rune(0x202e)) + "b",
	}
	for label, n := range names {
		for _, extra := range [][]string{nil, {"--force"}} {
			args := append([]string{"views", "save", n, "--project", "新居"}, extra...)
			if out, err := runCLI(t, args...); err == nil {
				t.Errorf("%s %v: accepted\n%s", label, extra, out)
			}
		}
	}
	if _, err := os.Stat(config.ViewsFilePath()); err == nil {
		t.Fatal("a refused view created the file")
	}

	// "ab" saved: the look-alike names must not pick it.
	if out, err := runCLI(t, "views", "save", "ab", "--project", "新居"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for label, n := range names {
		if out, err := runCLI(t, "views", "rm", n, "--project", "新居"); err == nil {
			t.Errorf("%s: rm removed with a look-alike name\n%s", label, out)
		}
		if out, err := runCLI(t, "task", "list", "--project", "新居", "--view", n); err == nil {
			t.Errorf("%s: --view picked a view\n%s", label, out)
		}
	}
	b, err := os.ReadFile(config.ViewsFilePath())
	if err != nil || !strings.Contains(string(b), "ab") {
		t.Fatalf("the view is gone: %v\n%s", err, b)
	}
}
