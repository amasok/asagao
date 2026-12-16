package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #270: a view whose where has no Asana does not fetch the project from Asana (the
// project's tasks are not cached yet, and the fake Asana sees no request); one that has
// Asana does.
func TestViewWhereLocalDoesNotFetchAsana(t *testing.T) {
	path := projectCLIEnv(t)
	t.Setenv(auth.EnvToken, "test-pat")
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	err = st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "2002", Name: "趣味2", Members: []asana.Ref{{GID: "me"}}}}, "me")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Me("me", "Me")
	srv.EventsExpired("T1")
	srv.Data("/projects/2002/sections", `[{"gid":"s9","name":"Todo"}]`)
	srv.Data("/projects/2002/custom_field_settings", `[]`)
	srv.Data("/status_updates", `[]`)
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("project") != "2002" {
			fakeasana.WriteError(w, http.StatusNotFound, "not here")
			return
		}
		fakeasana.WriteData(w, `[{"gid":"x1","name":"見積もりを出す","assignee":{"gid":"me"},"memberships":[{"project":{"gid":"2002"},"section":{"gid":"s9"}}]}]`)
	})
	requests := srv.Paths
	for _, args := range [][]string{
		{"views", "save", "手元", "--project", "趣味2", "--where", " LOCAL "},
		{"views", "save", "Asana", "--project", "趣味2", "--where", "asana"},
	} {
		if _, stderr, err := runLazyCLI(t, srv.URL, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
	}
	n := len(requests())
	stdout, stderr, err := runLazyCLI(t, srv.URL, "task", "list", "--project", "趣味2", "--view", "手元")
	if err != nil || strings.Contains(stdout, "見積もりを出す") || strings.Contains(stderr, "取得") {
		t.Fatalf("local view: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	if got := requests()[n:]; len(got) != 0 {
		t.Fatalf("a local view asked Asana: %v", got)
	}
	if s := lazyState(t, path, "2002"); s == readmodel.TasksAll {
		t.Fatalf("2002 state %q: fetched", s)
	}
	// Control: an asana view fetches.
	stdout, _, err = runLazyCLI(t, srv.URL, "task", "list", "--project", "趣味2", "--view", "Asana")
	if err != nil || !strings.Contains(stdout, "見積もりを出す") {
		t.Fatalf("asana view: %v\n%s", err, stdout)
	}
}

// A views.toml written before where (no key) is read, listed and used as before; a
// hand-written where asagao does not take stops the file being read (and says which).
func TestViewsOldFileAndBadWhere(t *testing.T) {
	viewsCLIEnv(t)
	old := "[[view]]\nproject = \"1001\"\nname = \"old\"\nmode = \"board\"\n"
	if err := os.MkdirAll(filepath.Dir(config.ViewsFilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ViewsFilePath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "old")
	if err != nil || !strings.Contains(out, "ソファを買う") {
		t.Fatalf("old file: %v\n%s", err, out)
	}
	if out, err = runCLI(t, "views", "list"); err != nil || strings.Contains(out, "where") {
		t.Fatalf("views list: %v\n%s", err, out)
	}
	for _, w := range []string{"github", "Local", "both", " local"} {
		bad := old + "\n[[view]]\nproject = \"1001\"\nname = \"bad\"\nwhere = \"" + w + "\"\n"
		if err := os.WriteFile(config.ViewsFilePath(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := runCLI(t, "views", "list"); err == nil || !strings.Contains(err.Error(), "where") {
			t.Errorf("where %q listed: %v\n%s", w, err, out)
		}
		if out, err := runCLI(t, "task", "list", "--project", "新居", "--view", "old"); err == nil {
			t.Errorf("where %q: --view worked: %s", w, out)
		}
	}
}

// views list --json carries where (and leaves it out for none/all); an escape sequence or
// a huge where given to save is refused without echoing it whole.
func TestViewsListWhereJSONAndHugeWhere(t *testing.T) {
	viewsCLIEnv(t)
	for _, args := range [][]string{
		{"views", "save", "手元", "--project", "新居", "--where", "local"},
		{"views", "save", "両方", "--project", "新居", "--where", "All"},
	} {
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	js, _, err := runCLISplit(t, "views", "list", "--project", "1001", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var raw []map[string]any
	if err := json.Unmarshal([]byte(js), &raw); err != nil || len(raw) != 2 {
		t.Fatalf("%v\n%s", err, js)
	}
	for _, v := range raw {
		w, has := v["where"]
		if (v["name"] == "手元") != has || (has && w != "local") {
			t.Errorf("%v: where %v (%v)", v["name"], w, has)
		}
	}
	for _, in := range []string{"x" + strings.Repeat("あ", 5000), "\x1b[31mred\x07"} {
		_, err := runCLI(t, "views", "save", "bad", "--project", "新居", "--where", in)
		if err == nil {
			t.Fatalf("saved where %.10q", in)
		}
		if len(err.Error()) > 1000 || strings.ContainsAny(err.Error(), "\x1b\x07") {
			t.Errorf("error echoes the where: %d bytes %q", len(err.Error()), err.Error())
		}
	}
	if b, _ := os.ReadFile(config.ViewsFilePath()); strings.Contains(string(b), "bad") {
		t.Errorf("a refused view was written:\n%s", b)
	}
}
