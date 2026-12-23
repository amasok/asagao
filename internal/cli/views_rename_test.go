package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// views rename changes the name only: the view keeps its number and what it sets, and one
// line is recorded with the view before and after (Issue #334).
func TestViewsRename(t *testing.T) {
	viewsCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "ja")
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	logPath := filepath.Join(t.TempDir(), "audit.log")
	run := func(args ...string) string {
		t.Helper()
		out, stderr, err := runAuditCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
		return out
	}
	run("views", "save", "担当者別", "--project", "新居", "--mode", "board", "--group-by", "assignee")
	run("views", "save", "b", "--project", "新居")
	run("views", "save", "c", "--project", "新居")
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := (config.ViewFile{}).LoadViews()
	if err != nil {
		t.Fatal(err)
	}

	if out := run("views", "rename", "担当者別", "担当別", "--project", "新居"); out != "ビュー「担当者別」の名前を「担当別」に変えました\n" {
		t.Errorf("said %q", out)
	}
	after, err := (config.ViewFile{}).LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	before[0].Name = "担当別"
	if len(after) != 3 || after[0].Mode != "board" || jsonOf(t, after) != jsonOf(t, before) {
		t.Fatalf("views %+v, want %+v", after, before)
	}

	ls := cliAuditLines(t, logPath)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	tg, _ := ls[0]["target"].(map[string]any)
	if ls[0]["event"] != "result" || ls[0]["place"] != "local" || ls[0]["by"] != "cli" || ls[0]["tool"] != "views rename" ||
		tg["kind"] != "view" || tg["gid"] != "1001" || tg["name"] != "担当別" || !strings.Contains(jsonOf(t, ls[0]["changes"]), "担当者別") {
		t.Fatalf("line = %v", ls[0])
	}
}

// A refused rename changes nothing and records nothing.
func TestViewsRenameRefusals(t *testing.T) {
	viewsCLIEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	for _, n := range []string{"a", "b"} {
		if out, err := runCLI(t, "views", "save", n, "--project", "新居"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	logPath := filepath.Join(t.TempDir(), "audit.log")
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := viewsFile(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"a", "b", "--project", "新居"}, "a view with this name exists"},
		{[]string{"x", "y", "--project", "新居"}, "no such view"},
		{[]string{"a", strings.Repeat("あ", 41), "--project", "新居"}, "at most 40"},
		{[]string{"a", "x\ny", "--project", "新居"}, "control"},
		{[]string{"a", "", "--project", "新居"}, "empty"},
		{[]string{"a", "y"}, "--project"},
		{[]string{"a", "y", "--project", "ない"}, "--project"},
		{[]string{"a", "--project", "新居"}, "<new name>"},
	} {
		_, _, err := runAuditCLI(t, append([]string{"views", "rename"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.args, err, tc.want)
		}
	}
	if now := viewsFile(t); now != was {
		t.Fatalf("the file changed:\n%s", now)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("a refused rename was recorded: %v", err)
	}
}

// A GitHub Project has no views to rename.
func TestViewsRenameGitHubProject(t *testing.T) {
	projectsEnv(t)
	t.Setenv("ASAGAO_LANG", "en")
	out, err := runPR(t, fakegithub.New(t), "views", "rename", "a", "b", "--project", "amasok/1")
	if err == nil || !strings.Contains(err.Error(), "a GitHub Project cannot have views") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(config.ViewsFilePath()); !os.IsNotExist(err) {
		t.Fatalf("the file exists: %v", err)
	}
}
