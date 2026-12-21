package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// deskViewsCLIEnv is viewsCLIEnv plus two local projects, 調査メモ (with an open task due in
// 2 days, an open one due in 30 days, a completed one due in 2 days and one without a date)
// and 上げる (sent to Asana). It returns their gids.
func deskViewsCLIEnv(t *testing.T) (memo, sent string) {
	t.Helper()
	viewsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	day := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	if memo, err = st.DeskCreateProject(ctx, desk.NewProject{Name: "調査メモ"}, desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	if sent, err = st.DeskCreateProject(ctx, desk.NewProject{Name: "上げる"}, desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	for _, nt := range []desk.NewTask{
		{ProjectGID: memo, Name: "今週の用事", DueOn: day(2)},
		{ProjectGID: memo, Name: "来月の用事", DueOn: day(30)},
		{ProjectGID: memo, Name: "済んだ用事", DueOn: day(2), Completed: true},
		{ProjectGID: memo, Name: "日付なしの用事"},
	} {
		if _, err := st.DeskCreateTask(ctx, nt, desk.ByTUI, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeskProjectSent(ctx, sent, "5555", desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	return memo, sent
}

func viewsFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(config.ViewsFilePath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// Design.md 9 章 5: task list --project <local> --view lists the local project's open
// tasks due this week, and no others.
func TestDeskViewTaskListEndToEnd(t *testing.T) {
	memo, _ := deskViewsCLIEnv(t)
	must := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	// by name, with a spelled-out where local, and the column as the user types it
	must("views", "save", "今週", "--project", "調査メモ", "--mode", "calendar", "--status", "due_week", "--column", "Due", "--where", "local")
	b := viewsFile(t)
	// (where local is kept: a local project's view may show its references too, Issue #313)
	if !strings.Contains(b, memo) || !strings.Contains(b, `"due"`) && !strings.Contains(b, `'due'`) ||
		!strings.Contains(b, `where = 'local'`) && !strings.Contains(b, `where = "local"`) || strings.Contains(b, "Due") {
		t.Fatalf("views.toml:\n%s", b)
	}
	for _, proj := range []string{"調査メモ", memo} {
		out := must("task", "list", "--project", proj, "--view", "今週")
		if !strings.Contains(out, "今週の用事") {
			t.Errorf("%s: the task due this week is missing:\n%s", proj, out)
		}
		for _, no := range []string{"来月の用事", "済んだ用事", "日付なしの用事", "ソファ"} {
			if strings.Contains(out, no) {
				t.Errorf("%s: %q is listed:\n%s", proj, no, out)
			}
		}
	}
	js, _, err := runCLISplit(t, "task", "list", "--project", memo, "--view", "今週", "--json")
	if err != nil || !strings.Contains(js, "今週の用事") || strings.Contains(js, "来月の用事") {
		t.Fatalf("--json: %v\n%s", err, js)
	}
}

// views save / list / rm of a local project, end to end (design.md 4 章, 9 章 3・4・3b).
func TestDeskViewsCommandsEndToEnd(t *testing.T) {
	memo, sent := deskViewsCLIEnv(t)
	must := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	must("views", "save", "未完了", "--project", memo, "--mode", "board")
	must("views", "save", "なし", "--project", "調査メモ", "--column", "none")
	must("views", "save", "今週", "--project", "調査メモ", "--status", "due_week", "--column", "Due")
	if b := viewsFile(t); !strings.Contains(b, memo) || strings.Contains(b, "Due") {
		t.Fatalf("views.toml:\n%s", b)
	}

	// A taken name, still, needs --force.
	if _, err := runCLI(t, "views", "save", "今週", "--project", memo); err == nil {
		t.Fatal("overwritten without --force")
	}

	out := must("views", "list")
	for _, w := range []string{"調査メモ (ローカル)", "未完了", "今週", "columns=due"} {
		if !strings.Contains(out, w) {
			t.Errorf("list does not say %q:\n%s", w, out)
		}
	}
	js, _, err := runCLISplit(t, "views", "list", "--project", memo, "--json")
	var got []usecase.ViewListing
	if err != nil || json.Unmarshal([]byte(js), &got) != nil || len(got) != 3 {
		t.Fatalf("list --json: %v\n%s", err, js)
	}
	for _, l := range got {
		if !l.Local || l.Missing || l.Sent || l.ProjectName != "調査メモ" {
			t.Errorf("%+v", l)
		}
	}
	if got[2].Columns[0] != "due" {
		t.Errorf("columns %v", got[2].Columns)
	}

	// Can't save for a sent or never existing local project; nothing is written.
	before := viewsFile(t)
	for _, p := range []string{sent, "desk:0000000000000000", "desk:XYZ", "desk:8F3A1C0E5B7D2A94", "desk:", "desk:../../x"} {
		if out, err := runCLI(t, "views", "save", "x", "--project", p); err == nil {
			t.Errorf("saved to %s: %s", p, out)
		}
	}
	if viewsFile(t) != before {
		t.Fatal("a refused save changed views.toml")
	}
}

// What a local project's view cannot have is refused by the CLI, and the file is not
// written (design.md 9 章 4).
func TestDeskViewsSaveRefusals(t *testing.T) {
	memo, _ := deskViewsCLIEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--tag", "急ぎ"}, "tags"},
		{[]string{"--tag-match", "all"}, "tag"},
		{[]string{"--assignee", "me"}, "assignees"},
		{[]string{"--field", "Priority=高"}, "fields"},
		{[]string{"--group-by", "assignee"}, "group_by"},
		{[]string{"--where", "github"}, "where"},
		{[]string{"--column", "tags"}, "columns"},
		{[]string{"--column", "assignee"}, "columns"},
		{[]string{"--column", "field:Priority"}, "columns"},
		{[]string{"--column", "due", "--column", "tags"}, "columns"},
	} {
		out, err := runCLI(t, append([]string{"views", "save", "x", "--project", memo}, tc.args...)...)
		if err == nil {
			t.Errorf("%v saved: %s", tc.args, out)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: the error does not name %q: %v", tc.args, tc.want, err)
		}
		if strings.ContainsAny(err.Error(), "\x1b\x00\x07") {
			t.Errorf("%v: control characters in %q", tc.args, err)
		}
	}
	if _, err := os.Stat(config.ViewsFilePath()); !os.IsNotExist(err) {
		t.Fatalf("a refused view wrote views.toml: %v\n%s", err, viewsFile(t))
	}
}

// Control characters and long text after desk: never get into the file or the error
// (design.md 1.2).
func TestDeskViewsAttackProjectArg(t *testing.T) {
	deskViewsCLIEnv(t)
	for _, p := range []string{
		"desk:8f3a1c0e5b7d2a9\x1b[2J", "desk:8f3a1c0e5b7d2a94\x1b[2J", "desk:8f3a1c0e5b7d2a94\n",
		"desk:" + strings.Repeat("a", 5000), "desk:8f3a1c0e5b7d2a94/../..", "desk:8f3a1c0e5b7d2a940",
		"DESK:8f3a1c0e5b7d2a94", " desk:8f3a1c0e5b7d2a94",
	} {
		for _, args := range [][]string{
			{"views", "save", "x", "--project", p},
			{"views", "list", "--project", p},
			{"views", "rm", "x", "--project", p},
			{"task", "list", "--project", p, "--view", "x"},
		} {
			out, err := runCLI(t, args...)
			if err == nil && args[1] != "list" {
				t.Errorf("%q %v passed: %s", p, args[:2], out)
			}
			if err != nil && len(err.Error()) > 1500 {
				t.Errorf("%v: a %d-byte error", args[:2], len(err.Error()))
			}
			for _, s := range []string{out, errString(err)} {
				if strings.ContainsAny(s, "\x1b\x00") {
					t.Errorf("%v: control characters in %q", args[:2], s)
				}
			}
		}
	}
	if b := viewsFile(t); b != "" {
		t.Fatalf("views.toml was written:\n%s", b)
	}
}

// Hand-written files: a local view with what it cannot have makes the whole file
// unreadable, and nothing is saved or removed (design.md 1.3, 9 章 1).
func TestDeskViewsHandWrittenFile(t *testing.T) {
	memo, _ := deskViewsCLIEnv(t)
	write := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(config.ViewsFilePath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.ViewsFilePath(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good := "[[view]]\nproject = \"1001\"\nname = \"a\"\n"
	for key, body := range map[string]string{
		"tags":      `tags = ["501"]`,
		"tag_match": `tag_match = "any"`,
		"assignees": `assignees = ["any"]`,
		"fields":    `fields = ["1:2"]`,
		"group_by":  `group_by = "assignee"`,
		"where":     `where = "github"`,
		"where all": `where = "all"`,
		"columns":   `columns = ["tags"]`,
	} {
		file := good + "\n[[view]]\nproject = \"" + memo + "\"\nname = \"b\"\n" + body + "\n"
		write(file)
		for _, args := range [][]string{
			{"views", "list"},
			{"views", "save", "c", "--project", "新居"},
			{"views", "rm", "a", "--project", "新居"},
		} {
			if out, err := runCLI(t, args...); err == nil {
				t.Errorf("%s: %v worked on the bad file: %s", key, args, out)
			} else if !strings.Contains(err.Error(), strings.Fields(key)[0]) {
				t.Errorf("%s: %v: the error does not name the key: %v", key, args, err)
			}
		}
		if b := viewsFile(t); b != file {
			t.Errorf("%s: the file was changed:\n%s", key, b)
		}
	}
	// where local and the due / none columns are fine
	write(good + "\n[[view]]\nproject = \"" + memo + "\"\nname = \"b\"\nwhere = \"local\"\ncolumns = [\"due\"]\n")
	if out, err := runCLI(t, "views", "list"); err != nil || !strings.Contains(out, "b") {
		t.Fatalf("%v\n%s", err, out)
	}
	// 15 / 17 digits, upper case
	for _, p := range []string{"desk:8f3a1c0e5b7d2a9", "desk:8f3a1c0e5b7d2a944", "desk:8F3A1C0E5B7D2A94"} {
		write("[[view]]\nproject = \"" + p + "\"\nname = \"b\"\n")
		if out, err := runCLI(t, "views", "list"); err == nil || !strings.Contains(err.Error(), "project") {
			t.Errorf("%s: %v\n%s", p, err, out)
		}
	}
}

// The listing of a deleted and of a sent local project's views (design.md 5 章), and they
// can be removed by gid.
func TestDeskViewsListMissingAndSent(t *testing.T) {
	memo, sent := deskViewsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	gone, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "消す"}, desk.ByTUI, time.Now())
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	// saved while they are there (the sent one cannot be saved: it is written by hand)
	if out, err := runCLI(t, "views", "save", "g", "--project", gone); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "views", "save", "m", "--project", memo); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b := viewsFile(t) + "\n[[view]]\nproject = \"" + sent + "\"\nname = \"s\"\n"
	if err := os.WriteFile(config.ViewsFilePath(), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DeskDeleteProject(ctx, gone, desk.ByTUI, time.Now(), nil)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "views", "list")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{gone + " (ありません)", sent + " (上げました)", "調査メモ (ローカル)"} {
		if !strings.Contains(out, w) {
			t.Errorf("list does not say %q:\n%s", w, out)
		}
	}
	js, _, err := runCLISplit(t, "views", "list", "--json")
	var ls []usecase.ViewListing
	if err != nil || json.Unmarshal([]byte(js), &ls) != nil || len(ls) != 3 {
		t.Fatalf("%v\n%s", err, js)
	}
	flags := map[string][3]bool{}
	for _, l := range ls {
		flags[l.Name] = [3]bool{l.Local, l.Missing, l.Sent}
	}
	if flags["g"] != [3]bool{true, true, false} || flags["s"] != [3]bool{true, true, true} || flags["m"] != [3]bool{true, false, false} {
		t.Errorf("flags %v", flags)
	}
	for _, key := range []string{`"missing"`, `"sent"`, `"local"`} {
		if !strings.Contains(js, key) {
			t.Errorf("--json lacks %s:\n%s", key, js)
		}
	}
	// removed by the gid, though the project is gone / sent
	for p, n := range map[string]string{gone: "g", sent: "s"} {
		if out, err := runCLI(t, "views", "rm", n, "--project", p); err != nil {
			t.Errorf("rm %s: %v\n%s", p, err, out)
		}
	}
	// a view of the gone project is not listed by --view, nor can anything be saved to it
	if out, err := runCLI(t, "views", "save", "again", "--project", gone); err == nil {
		t.Errorf("saved to a deleted project: %s", out)
	}
}
