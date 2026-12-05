package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// Attack tests of --redact (#169): no name or gid of a person may be left anywhere.

var cliRedactLeaks = []string{"Other-Person", "Third-Person", "u2", "u3", "gid-people", "My-Name", `"gid": "me"`}

func cliNoLeak(t *testing.T, what, s string, leaks ...string) {
	t.Helper()
	for _, l := range leaks {
		if strings.Contains(s, l) {
			t.Errorf("%s: %q left in\n%s", what, l, s)
		}
	}
}

// redactTreeEnv is writeCLIEnv with me set, and tasks of u2 / u3 in p1: a parent pa with
// subtasks pb (and its subtask pc), followers, a people field and stories.
func redactTreeEnv(t *testing.T, setMe bool) {
	t.Helper()
	path := writeCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if setMe {
		must(st.UpsertUser(ctx, asana.User{GID: "me", Name: "My-Name"}))
		must(st.SetMeGID(ctx, "me"))
	} else {
		must(st.SetMeGID(ctx, "")) // before the first sync
	}
	o2, o3 := asana.Ref{GID: "u2", Name: "Other-Person"}, asana.Ref{GID: "u3", Name: "Third-Person"}
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	people := asana.CustomField{GID: "cfp", Name: "Owner", ResourceSubtype: "people", PeopleValue: []asana.Ref{{GID: "gid-people", Name: "Other-Person"}, o3}}
	must(st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: asana.CustomField{GID: "cfp", Name: "Owner", ResourceSubtype: "people"}}}))
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "pa", Name: "親", Assignee: &o2, Followers: []asana.Ref{o2, o3}, Workspace: ref("w1"),
			Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}, CustomFields: []asana.CustomField{people}},
		{GID: "pb", Name: "子", Assignee: &o3, Followers: []asana.Ref{o3}, Workspace: ref("w1"), Parent: ref("pa")},
		{GID: "pc", Name: "孫", Assignee: &o2, Workspace: ref("w1"), Parent: ref("pb")},
	}))
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	must(st.ReplaceStories(ctx, "pa", []asana.Story{
		{GID: "c1", Type: "comment", Text: "確認", CreatedBy: &o2, CreatedAt: at},
		{GID: "a1", Type: "system", Text: "Other-Person assigned to Third-Person", CreatedBy: &o3, CreatedAt: at},
	}, at))
}

func TestRedactAttackListShapes(t *testing.T) {
	redactTreeEnv(t, true)
	file := filepath.Join(t.TempDir(), "o.json")
	for name, args := range map[string][]string{
		"include-subtasks": {"--json", "task", "list", "--project", "p1", "--assignee", "any", "--include-subtasks", "--offline", "--redact"},
		"group-by section": {"--json", "task", "list", "--project", "p1", "--assignee", "any", "--group-by", "section", "--offline", "--redact"},
		"limit":            {"--json", "task", "list", "--project", "p1", "--assignee", "any", "--limit", "1", "--offline", "--redact"},
		"search":           {"--json", "search", "親", "--assignee", "any", "--redact"},
	} {
		out, stderr, err := runCLISplit(t, args...)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, stderr)
			continue
		}
		cliNoLeak(t, name, out, cliRedactLeaks...)
		cliNoLeak(t, name+" stderr", stderr, cliRedactLeaks...)
		if !strings.Contains(out, "親") && name != "limit" {
			t.Errorf("%s: no task in output\n%s", name, out)
		}
	}
	// --output, tree and grouped, to a file (stdout has no name either)
	for name, args := range map[string][]string{
		"output tree":    {"task", "list", "--project", "p1", "--assignee", "any", "--include-subtasks", "--offline", "--redact", "--output", file},
		"output grouped": {"task", "list", "--project", "p1", "--assignee", "any", "--group-by", "section", "--offline", "--redact", "--output", file},
	} {
		_ = os.Remove(file)
		out, stderr, err := runCLISplit(t, args...)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, stderr)
			continue
		}
		cliNoLeak(t, name+" stdout", out+stderr, cliRedactLeaks...)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		cliNoLeak(t, name+" file", string(b), cliRedactLeaks...)
	}
}

func TestRedactAttackShowAll(t *testing.T) {
	redactTreeEnv(t, true)
	out, stderr, err := runCLISplit(t, "--json", "task", "show", "pa", "--offline", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	cliNoLeak(t, "show pa", out, cliRedactLeaks...)
	var d struct {
		Stories []struct{ Type, Text, HTMLText string } `json:"stories"`
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	for _, s := range d.Stories {
		if s.Type != "comment" && (s.Text != "" || s.HTMLText != "") {
			t.Errorf("activity text left: %+v", s)
		}
	}
	// a subtask shown alone
	out, stderr, err = runCLISplit(t, "--json", "task", "show", "pb", "--offline", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	cliNoLeak(t, "show pb", out, cliRedactLeaks...)
	// without --redact the names are there, and the next run too (nothing stored)
	out, _, err = runCLISplit(t, "--json", "task", "show", "pa", "--offline")
	if err != nil || !strings.Contains(out, "Other-Person") || !strings.Contains(out, "Other-Person assigned to Third-Person") {
		t.Errorf("without --redact: %v\n%s", err, out)
	}
}

// Before the first sync nobody is "me": no crash, everyone gets another role's word.
func TestRedactAttackNoMeYet(t *testing.T) {
	redactTreeEnv(t, false)
	for _, args := range [][]string{
		{"--json", "task", "list", "--project", "p1", "--assignee", "any", "--offline", "--redact"},
		{"--json", "task", "show", "pa", "--offline", "--redact"},
		{"--json", "search", "親", "--assignee", "any", "--redact"},
	} {
		out, stderr, err := runCLISplit(t, args...)
		if err != nil {
			t.Errorf("%v: %v\n%s", args, err, stderr)
			continue
		}
		cliNoLeak(t, strings.Join(args, " "), out, cliRedactLeaks...)
		if strings.Contains(out, "自分") {
			t.Errorf("%v: someone is 自分 with no me:\n%s", args, out)
		}
	}
}

// Refused combinations leave no file and print no name.
func TestRedactAttackRefusals(t *testing.T) {
	redactTreeEnv(t, true)
	file := filepath.Join(t.TempDir(), "o.json")
	out, stderr, err := runCLISplit(t, "task", "list", "--project", "p1", "--group-by", "assignee", "--redact", "--output", file, "--offline")
	if err == nil {
		t.Errorf("group-by assignee with --output not refused:\n%s", out)
	}
	if _, serr := os.Stat(file); serr == nil {
		t.Errorf("a file was written for a refused call")
	}
	cliNoLeak(t, "refusal", out+stderr, "Other-Person", "Third-Person")
	for _, args := range [][]string{
		{"search", "親", "--redact"},
		{"task", "list", "--project", "p1", "--redact", "--offline"},
	} {
		if _, err := runCLI(t, args...); err == nil {
			t.Errorf("%v: not refused", args)
		}
	}
}

// GitHub Projects: items in a list and shown alone, whose author and assignees are logins.
func TestRedactAttackGitHubItems(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	for _, args := range [][]string{
		{"--json", "task", "list", "--offline", "--where", "github", "--redact"},
		{"--json", "task", "list", "--offline", "--where", "all", "--redact"},
		{"--json", "task", "show", "gh:PVTI_1", "--offline", "--redact"},
		{"--json", "task", "show", "gh:PVTI_2", "--offline", "--redact"},
		{"--json", "search", "Projects", "--where", "github", "--redact"},
	} {
		out, err := runPR(t, f, args...)
		if err != nil {
			t.Errorf("%v: %v\n%s", args, err, out)
			continue
		}
		cliNoLeak(t, strings.Join(args, " "), out, `"author": "mallory"`, `"author": "amasok"`, `"author":"mallory"`, `"author":"amasok"`, `"me"`, `"mallory"`)
	}
	out, err := runPR(t, f, "--json", "task", "show", "gh:PVTI_1", "--offline")
	if err != nil || !strings.Contains(out, "amasok") {
		t.Errorf("without --redact: %v\n%s", err, out)
	}
}

// Pull requests linked to an Asana task: author, reviewers and the people asked.
func TestRedactAttackShowPulls(t *testing.T) {
	prEnv(t)
	keepPull(t)
	if st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db")); err != nil {
		t.Fatal(err)
	} else {
		if err := st.SetMeGID(context.Background(), "me"); err != nil { // not this test's point (see TestRedactAttackNoMeYet)
			t.Fatal(err)
		}
		st.Close()
	}
	f := fakegithub.New(t)
	out, err := runPR(t, f, "--json", "task", "show", prCLITask, "--offline", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cliNoLeak(t, "pulls", out, "stranger", "bob", "carol")
	if !strings.Contains(out, "pull_requests") {
		t.Errorf("no pull_requests:\n%s", out)
	}
	out, err = runPR(t, f, "--json", "task", "show", prCLITask, "--offline")
	if err != nil || !strings.Contains(out, "stranger") {
		t.Errorf("without --redact: %v\n%s", err, out)
	}
}
