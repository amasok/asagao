package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// withLang runs the rest of the test with the CLI in l (the root decides it from
// ASAGAO_LANG), and puts the default language back to Japanese after it. Not with
// t.Parallel: it changes the environment and i18n's default.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("ASAGAO_LANG", l.String())
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// langCLIEnv is an offline CLI with no login and ASCII data only: project p1 "Home" with
// section s1 "Furniture", and tasks t1 "Buy a sofa" (due, tagged, with a comment) and t2
// "Buy curtains", both assigned to me. The desk writes as a person (cli).
func langCLIEnv(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASANA_TOKEN", "")
	t.Setenv("ASANA_CLIENT_ID", "")
	t.Setenv(desk.ActorEnv, "cli")
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	for _, dir := range []string{config.DataDir(), config.ConfigDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(config.FilePath(), []byte("[auth]\ntoken_store = \"file\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(config.DataDir(), "store.db")
	st := createStoreAt(t, path)
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "Home", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "Furniture"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "urgent"}}); err != nil {
		t.Fatal(err)
	}
	p1 := []asana.Membership{{Project: &asana.Ref{GID: "p1", Name: "Home"}, Section: &asana.Ref{GID: "s1", Name: "Furniture"}}}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "Buy a sofa", DueOn: "2020-01-05", Assignee: &asana.Ref{GID: "me", Name: "Me"}, Workspace: &asana.Ref{GID: "w1"},
			Memberships: p1, Tags: []asana.Ref{{GID: "g1", Name: "urgent"}}},
		{GID: "t2", Name: "Buy curtains", Assignee: &asana.Ref{GID: "me", Name: "Me"}, Workspace: &asana.Ref{GID: "w1"}, Memberships: p1},
	}); err != nil {
		t.Fatal(err)
	}
	return path
}

// noJapanese fails the test when what a command printed has Japanese in it.
func noJapanese(t *testing.T, args []string, outs ...string) {
	t.Helper()
	for _, s := range outs {
		if i18n.HasJapanese(s) {
			t.Errorf("%v printed Japanese in English:\n%s", args, s)
		}
	}
}

// In English, the task commands and the desk's print no Japanese (the data is ASCII), on
// stdout, stderr and in their errors (#184 段 11).
func TestTaskAndDeskCommandsInEnglish(t *testing.T) {
	langCLIEnv(t)
	withLang(t, i18n.En)
	run := func(args ...string) string {
		t.Helper()
		out, errOut := mustRun(t, args...)
		t.Logf("%v\n%s%s", args, out, errOut) // (go test -v shows what it said)
		noJapanese(t, args, out, errOut)
		return out
	}
	fails := func(args ...string) {
		t.Helper()
		out, errOut, err := runCLISplit(t, args...)
		if err == nil {
			t.Fatalf("%v should fail\n%s%s", args, out, errOut)
		}
		t.Logf("%v\n%s%serror: %s", args, out, errOut, cliMessage(err))
		noJapanese(t, args, out, errOut, cliMessage(err))
	}

	run("task", "list", "--assignee", "any")
	run("task", "list", "--project", "Home", "--group-by", "section")
	run("task", "list", "--project", "Home", "--include-subtasks")
	if out := run("task", "list", "--where", "local"); !strings.Contains(out, "No matching tasks") { // none yet
		t.Errorf("an empty list in English:\n%s", out)
	}
	run("task", "show", "t1", "--offline")
	run("task", "create", "Buy a lamp", "--project", "Home")
	run("task", "complete", "t2")
	run("task", "move", "t1", "--section", "Furniture")
	run("task", "tag", "t1", "--remove", "urgent")
	run("task", "start", "t1", "2019-12-30")
	run("comment", "add", "t1", "Measured the room")
	run("outbox", "list")
	run("outbox", "discarded")
	run("tag", "list")

	created := run("--json", "task", "create", "Draft notes", "--local-only")
	g := decode[struct {
		TaskGID string `json:"task_gid"`
	}](t, created).TaskGID
	if !strings.HasPrefix(g, "desk:") {
		t.Fatalf("a local task's gid: %q\n%s", g, created)
	}
	run("task", "create", "Outline", "--local-only")
	run("task", "list", "--where", "local")
	run("task", "show", g)
	run("task", "complete", g)
	run("local", "comment", "t1", "The room is 4m wide")
	run("local", "thread", "t1")
	run("task", "show", "t1", "--offline")
	run("task", "copy-local", "t1")
	run("local", "export", "--output", filepath.Join(t.TempDir(), "desk.json"))
	fails("project", "rm", desk.DefaultProjectName(i18n.En)) // (asks for --yes)
	if out := run("task", "send", g, "--project", "Home"); !strings.Contains(out, `Sent "Draft notes" to Asana (→ Home)`) {
		t.Errorf("task send in English:\n%s", out)
	}

	fails("task", "send", "t1", "--project", "Home")
	fails("task", "copy-local", g)
	fails("task", "list", "--type", "nothing")
	fails("task", "list", "--section", "Furniture")
	fails("task", "move", "t1", "--section", "Furniture", "--my-tasks", "--project", "Home")
	fails("comment", "delete", "1234")
	fails("local", "comment", g, "not on a local task")
	fails("outbox", "retry", "x")
}

// The --json output does not depend on the language: the same store gives the same JSON
// in Japanese and English, but for the notes for people (local_note: design.md 5 章, a
// note in JSON follows the language as MCP's Note does).
func TestTaskJSONSameInEnglish(t *testing.T) {
	notes := regexp.MustCompile(`(?m)^\s*"local_note": .*$`)
	langCLIEnv(t)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	mustRun(t, "local", "comment", "t1", "A note to compare")
	for _, args := range [][]string{
		{"--json", "task", "list", "--assignee", "any"},
		{"--json", "task", "show", "t1", "--offline"},
		{"--json", "local", "thread", "t1"},
	} {
		ja, _ := mustRun(t, args...)
		t.Setenv("ASAGAO_LANG", "en")
		en, _ := mustRun(t, args...)
		t.Setenv("ASAGAO_LANG", "ja")
		i18n.SetDefault(i18n.Ja)
		if strings.Contains(en, `"local_note"`) && !strings.Contains(en, `"local_note": "local_subtasks and local_thread are kept`) {
			t.Errorf("%v: local_note not in English:\n%s", args, en)
		}
		if ja, en := notes.ReplaceAllString(ja, ""), notes.ReplaceAllString(en, ""); ja != en {
			t.Errorf("%v differs by language:\nja: %s\nen: %s", args, ja, en)
		}
	}
}
