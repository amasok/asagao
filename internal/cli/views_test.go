package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
)

// viewsCLIEnv is a private data and config folder with an Asana project 1001 (新居) of
// three open tasks: two of mine (one tagged 急ぎ) and one of Partner's, and one completed.
func viewsCLIEnv(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "1"))
	must(st.UpsertUsers(ctx, []asana.User{{GID: "1", Name: "Me"}, {GID: "2", Name: "Partner"}}))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "9", Name: "WS"}}))
	must(st.UpsertProjects(ctx, "9", []asana.Project{{GID: "1001", Name: "新居", Members: []asana.Ref{{GID: "1"}}}}, "1"))
	must(st.ReplaceSections(ctx, "1001", []asana.Section{{GID: "11", Name: "家具"}}))
	in := []asana.Membership{{Project: &asana.Ref{GID: "1001"}, Section: &asana.Ref{GID: "11"}}}
	me, partner := &asana.Ref{GID: "1", Name: "Me"}, &asana.Ref{GID: "2", Name: "Partner"}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "101", Name: "ソファを買う", Assignee: me, Memberships: in, Tags: []asana.Ref{{GID: "501", Name: "急ぎ"}}},
		{GID: "102", Name: "棚を組む", Assignee: me, Memberships: in},
		{GID: "103", Name: "電気の契約", Assignee: partner, Memberships: in},
		{GID: "104", Name: "済んだこと", Assignee: me, Memberships: in, Completed: true},
	}))
	_ = st.Close()
}

func TestViewsCommands(t *testing.T) {
	viewsCLIEnv(t)
	must := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}

	must("views", "save", "急ぎ", "--project", "新居", "--tag", "急ぎ", "--mode", "board")
	must("views", "save", "担当者別", "--project", "新居", "--group-by", "assignee", "--status", "all")
	b, err := os.ReadFile(config.ViewsFilePath())
	if err != nil || !strings.Contains(string(b), `project = '1001'`) && !strings.Contains(string(b), `project = "1001"`) ||
		!strings.Contains(string(b), "501") || strings.Contains(string(b), "急ぎ\"]") {
		t.Fatalf("the view is saved by gids:\n%s", b)
	}

	out := must("views", "list")
	for _, w := range []string{"新居", "急ぎ", "mode=board tags=501", "担当者別", "status=all group_by=assignee"} {
		if !strings.Contains(out, w) {
			t.Errorf("list does not show %q:\n%s", w, out)
		}
	}
	js, _, err := runCLISplit(t, "views", "list", "--project", "1001", "--json")
	var got []usecase.ViewListing
	if err != nil || json.Unmarshal([]byte(js), &got) != nil || len(got) != 2 || got[0].ProjectName != "新居" || got[1].Number != 2 || got[0].Missing {
		t.Fatalf("list --json: %v\n%s", err, js)
	}

	// --view lists as the view says: the tagged task only, everyone's (a flat list).
	out = must("task", "list", "--project", "新居", "--view", "急ぎ")
	if !strings.Contains(out, "ソファを買う") || strings.Contains(out, "棚を組む") {
		t.Fatalf("--view 急ぎ:\n%s", out)
	}
	// Grouped by assignee, the completed task too (status all).
	out = must("task", "list", "--project", "新居", "--view", "担当者別")
	if !strings.Contains(out, "Partner") || !strings.Contains(out, "済んだこと") {
		t.Fatalf("--view 担当者別:\n%s", out)
	}

	// A taken name needs --force, which replaces it in its place.
	if out, err := runCLI(t, "views", "save", "急ぎ", "--project", "新居"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("taken name: %v\n%s", err, out)
	}
	must("views", "save", "急ぎ", "--project", "新居", "--assignee", "Partner", "--force")
	out = must("task", "list", "--project", "新居", "--view", "急ぎ")
	if !strings.Contains(out, "電気の契約") || strings.Contains(out, "ソファを買う") {
		t.Fatalf("overwritten view:\n%s", out)
	}
	if out := must("views", "list"); strings.Index(out, "急ぎ") > strings.Index(out, "担当者別") {
		t.Fatalf("overwriting kept the place:\n%s", out)
	}

	must("views", "rm", "急ぎ", "--project", "新居")
	if out, err := runCLI(t, "views", "rm", "急ぎ", "--project", "新居"); err == nil {
		t.Fatalf("removing it twice: %s", out)
	}
	if out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "急ぎ"); err == nil {
		t.Fatalf("a removed view lists: %s", out)
	}
}

func TestTaskListViewRefusesFlags(t *testing.T) {
	viewsCLIEnv(t)
	if out, err := runCLI(t, "views", "save", "v", "--project", "新居"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--project", "新居", "--view", "v", "--tag", "急ぎ"}, "--tag"},
		{[]string{"--project", "新居", "--view", "v", "--all"}, "--all"},
		{[]string{"--project", "新居", "--view", "v", "--group-by", "assignee"}, "--group-by"},
		{[]string{"--project", "新居", "--view", "v", "--include-subtasks"}, "--include-subtasks"},
		{[]string{"--project", "新居", "--view", "v", "--where", "all"}, "--where"},
		{[]string{"--view", "v"}, "--project"},
	} {
		out, err := runCLI(t, append([]string{"task", "list"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v\n%s", tc.args, err, out)
		}
	}
}

// The views of a project the cache no longer has are listed (missing) and can be removed
// by its gid.
func TestViewsOfMissingProject(t *testing.T) {
	viewsCLIEnv(t)
	if err := (config.ViewFile{}).SaveViews(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte("[[view]]\nproject = \"7777\"\nname = \"old\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "views", "list")
	if err != nil || !strings.Contains(out, "7777") || !strings.Contains(out, "old") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	js, _, err := runCLISplit(t, "views", "list", "--json")
	var got []usecase.ViewListing
	if err != nil || json.Unmarshal([]byte(js), &got) != nil || len(got) != 1 || !got[0].Missing || got[0].ProjectName != "" {
		t.Fatalf("list --json: %v\n%s", err, js)
	}
	if out, err := runCLI(t, "views", "rm", "old", "--project", "7777"); err != nil {
		t.Fatalf("rm: %v\n%s", err, out)
	}
	if out, _ := runCLI(t, "views", "list"); strings.Contains(out, "old") {
		t.Fatalf("removed:\n%s", out)
	}
	// Saving needs the project in the cache.
	if out, err := runCLI(t, "views", "save", "x", "--project", "7777"); err == nil {
		t.Fatalf("saved for a project the cache lacks:\n%s", out)
	}
}

// A views.toml with an unknown key is an error that shows no terminal control characters.
func TestViewsFileErrorIsSafe(t *testing.T) {
	viewsCLIEnv(t)
	if err := (config.ViewFile{}).SaveViews(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte("[[view]]\nproject = \"1001\"\nname = \"v\"\n\"x\x1b]0;pwn\x07\" = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(config.ViewsFilePath())
	for _, args := range [][]string{{"views", "list"}, {"views", "save", "w", "--project", "新居"}, {"task", "list", "--project", "新居", "--view", "v"}} {
		var out, errOut strings.Builder
		w := testWiring()
		if code := runApp(&app{wiring: w, baseURL: unreachableAsana(t)}, args, &out, &errOut); code == 0 {
			t.Fatalf("%v: an unknown key is read\n%s", args, out.String())
		}
		if !strings.Contains(errOut.String(), "error:") || strings.ContainsAny(errOut.String()+out.String(), "\x1b\x07") {
			t.Fatalf("%v: control characters shown: %q", args, errOut.String())
		}
	}
	if after, _ := os.ReadFile(config.ViewsFilePath()); string(after) != string(before) {
		t.Fatalf("the file was rewritten:\n%s", after)
	}
}

// The views of a project archived in Asana (still in the cache) are listed with its name,
// not as missing (the archived projects are not in ListProjects).
func TestViewsOfArchivedProject(t *testing.T) {
	viewsCLIEnv(t)
	if out, err := runCLI(t, "views", "save", "v", "--project", "新居"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "9", []asana.Project{{GID: "1001", Name: "新居", Archived: true, Members: []asana.Ref{{GID: "1"}}}}, "1"); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	js, _, err := runCLISplit(t, "views", "list", "--json")
	var got []usecase.ViewListing
	if err != nil || json.Unmarshal([]byte(js), &got) != nil || len(got) != 1 || got[0].Missing || got[0].ProjectName != "新居" {
		t.Fatalf("list --json: %v\n%s", err, js)
	}
	if out, _ := runCLI(t, "views", "list"); strings.Contains(out, "キャッシュに無い") || strings.Contains(out, "not in the cache") {
		t.Fatalf("archived shown as missing:\n%s", out)
	}
}

// A name no view can have is not found without reading the file: a broken views.toml is
// not the answer to it.
func TestViewsBadNameNotLookedFor(t *testing.T) {
	viewsCLIEnv(t)
	if err := (config.ViewFile{}).SaveViews(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte("not toml ["), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{" x", strings.Repeat("あ", 41), "a\tb"} {
		out, err := runCLI(t, "views", "rm", name, "--project", "1001")
		if err == nil || strings.Contains(err.Error(), "parse") {
			t.Errorf("%q: %v\n%s", name, err, out)
		}
	}
}
