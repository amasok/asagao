package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

const atkEvil = "A\x1b[31mB\u009b2J\x07C\x1b]52;c;ZXZpbA==\x07D‮E\U000e0041F\x00G"

// atkEnv is projectsEnv with one GitHub Project amasok/1 holding the hostile strings of
// GitHub's users in everything they can write, and a Project amasok/2 the settings left.
func atkEnv(t *testing.T) {
	t.Helper()
	authTestEnv(t, "[github]\nrepos = [\"o/r\"]\nprojects = [\"amasok/1\"]\n")
	ctx := context.Background()
	if err := githubTokenFile().Save(ctx, &tokenstore.Credentials{PersonalAccessToken: ghAttackToken, UserGID: "U_me", UserName: "me"}); err != nil {
		t.Fatal(err)
	}
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertUser(ctx, asana.User{GID: "me", Name: "Me"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O_T", Name: "Todo" + atkEvil, Color: "GREEN"}}}
	txt := ghmodel.ProjectField{ID: "F_T", Name: "Note", Type: ghmodel.FieldText}
	p1 := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "proj" + atkEvil + "\nfake: line", UpdatedAt: now, Fields: []ghmodel.ProjectField{status, txt}}
	p2 := &ghmodel.Project{Spec: "amasok/2", ID: "PVT_2", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 2, Title: "外した", UpdatedAt: now}
	vals := map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_T": {Text: "val" + atkEvil}}
	w1 := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p1, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{
			{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 142,
				Title: "title" + atkEvil + "\nfake: line", State: "open", Author: "au" + atkEvil, AuthorAssociation: "NONE",
				Assignees: []string{"as" + atkEvil}, Labels: []ghmodel.Label{{Name: "lab" + atkEvil}}, Values: vals, UpdatedAt: now}},
			{Item: ghmodel.ProjectItem{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_2", Repo: "evil.example/x\x1b]8;;http://x\x07", Number: 7,
				Title: "bad repo", State: "open", Author: "mallory", AuthorAssociation: "OWNER", UpdatedAt: now}, Position: 1},
		}}
	w2 := readmodel.GitHubProjectWrite{Spec: "amasok/2", Project: p2, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_9", Type: ghmodel.ItemIssue, ContentID: "I_9", Repo: "amasok/asagao",
			Number: 9, Title: "外した Project の Item", State: "open", Author: "amasok", AuthorAssociation: "OWNER", UpdatedAt: now}}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339), "synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1", "amasok/2"}, Projects: []readmodel.GitHubProjectWrite{w1, w2}}}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", ghmodel.ItemDetails{Body: "body\n" + atkEvil, CommentsTotal: 1,
		Comments: []ghmodel.Comment{{Author: "c" + atkEvil, AuthorAssociation: "NONE", Body: "comment " + atkEvil, CreatedAt: now}}}, now); err != nil {
		t.Fatal(err)
	}
}

func atkSnapshot(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ops, _ := st.ListOps(ctx)
	ts, _ := st.ListTasks(ctx, store.TaskFilter{})
	ps, _ := st.ListProjects(ctx, false)
	dp, _ := st.DeskProjects(ctx)
	rows, _ := st.GitHubItemRows(ctx, []string{"amasok/1", "amasok/2"})
	return fmt.Sprintf("ops=%d tasks=%d projects=%d desk=%d items=%d", len(ops), len(ts), len(ps), len(dp), len(rows))
}

func atkUnsafe(s string) bool {
	for _, r := range s {
		if r == '\r' || r == 0 || r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r >= 0x80 && r <= 0x9f ||
			r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r >= 0xe0000 && r <= 0xe007f {
			return true
		}
	}
	return false
}

// Item 1: no writing command takes a GitHub id or Project.
func TestAttackCLIWritesRefuseGitHub(t *testing.T) {
	atkEnv(t)
	f := fakegithub.New(t)
	before := atkSnapshot(t)
	var cmds [][]string
	for _, p := range []string{"gh:PVT_1", "amasok/1", "AMASOK/01"} {
		cmds = append(cmds,
			[]string{"task", "create", "x", "--project", p},
			[]string{"task", "create", "x", "--project", p, "--local-only"},
			[]string{"task", "create", "x", "--project", p, "--section", "Todo"},
			[]string{"task", "project", "t1", "--add", p},
			[]string{"task", "move", "t1", "--project", p, "--section", "Todo"},
			[]string{"project", "edit", p, "--notes", "x"},
			[]string{"project", "archive", p},
			[]string{"project", "archive", p, "--undo"},
			[]string{"project", "members", p, "--add", "me"},
			[]string{"project", "status", p},
			[]string{"project", "post", p, "--status", "on_track", "--text", "x"},
			[]string{"project", "brief", p, "--set", "x"},
			[]string{"project", "fields", p},
			[]string{"project", "duplicate", p},
			[]string{"project", "rm", p, "--yes"},
			[]string{"project", "send", p},
			[]string{"section", "create", "x", "--project", p},
			[]string{"section", "rename", "Todo", "x", "--project", p},
			[]string{"section", "rm", "Todo", "--project", p, "--yes"},
			[]string{"section", "move", "Todo", "--project", p, "--after", "Done"},
			[]string{"template", "task", "x", "--project", p},
		)
	}
	for _, g := range []string{"gh:PVTI_1", "gh:PVT_1", "gh:PR_1"} {
		cmds = append(cmds,
			[]string{"task", "complete", g}, []string{"task", "reopen", g}, []string{"task", "rm", g, "--yes"},
			[]string{"task", "duplicate", g}, []string{"task", "assign", g, "me"}, []string{"task", "tag", g, "x"},
			[]string{"task", "start", g, "2026-12-01"}, []string{"task", "like", g}, []string{"task", "follow", g, "me"},
			[]string{"task", "parent", g, "t1"}, []string{"task", "parent", "t1", g}, []string{"task", "parent", g, "--none"},
			[]string{"task", "depend", g, "t1"}, []string{"task", "depend", "t1", g},
			[]string{"task", "create", "x", "--parent", g}, []string{"task", "send", g}, []string{"task", "copy-local", g},
			[]string{"task", "move", g, "--project", "p1"}, []string{"task", "type", g, "milestone"},
			[]string{"task", "approve", g}, []string{"task", "attach", g, "/nonexistent/x"}, []string{"task", "detach", g},
			[]string{"comment", "add", g, "x"}, []string{"comment", "edit", g, "x"}, []string{"comment", "delete", g},
			[]string{"time", "add", g, "1h"},
		)
	}
	for _, args := range cmds {
		args = append(args, "--offline")
		out, err := runPR(t, f, args...)
		if err == nil && !strings.Contains(out, "使い方") {
			t.Logf("%v succeeded:\n%s", args, out)
		}
		if got := atkSnapshot(t); got != before {
			t.Fatalf("%v changed the store: %s -> %s\n%s", args, before, got, out)
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times", n)
	}
}

// Item 3: the hostile strings of GitHub's users, in the text and the --json of the CLI.
func TestAttackCLINoControlCharacters(t *testing.T) {
	atkEnv(t)
	f := fakegithub.New(t)
	for _, args := range [][]string{
		{"task", "list", "--where", "github", "--all"},
		{"task", "list", "--where", "github", "--project", "amasok/1", "--group-by", "Status"},
		{"task", "list", "--where", "all", "--assignee", "any", "--all"},
		{"search", "title", "--where", "github"},
		{"task", "show", "gh:PVTI_1"},
		{"project", "list"},
		{"project", "show", "amasok/1"},
		{"project", "show", "gh:PVT_1"},
	} {
		for _, json := range []bool{false, true} {
			a := append([]string{}, args...)
			if args[0] != "project" || args[1] != "list" {
				a = append(a, "--offline")
			}
			if json {
				a = append(a, "--json")
			}
			out, err := runPR(t, f, a...)
			if err != nil {
				t.Errorf("%v: %v\n%s", a, err, out)
				continue
			}
			if atkUnsafe(out) {
				t.Errorf("%v: a control character in\n%q", a, out)
			}
			if strings.Contains(out, "外した") {
				t.Errorf("%v: a Project out of the settings:\n%s", a, out)
			}
			for _, line := range strings.Split(out, "\n") {
				if strings.Contains(line, "evil.example") && strings.Contains(line, "url") || strings.Contains(line, "https://evil") {
					t.Errorf("%v: a URL from a repo not of its form: %q", a, line)
				}
			}
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("GitHub asked %d times", n)
	}
}

// A title (or a Project's title) with a newline in it does not make a line of its own in
// the text, where it could fake another row or a header.
func TestAttackCLITitleNewlineMakesNoLine(t *testing.T) {
	atkEnv(t)
	f := fakegithub.New(t)
	for _, args := range [][]string{
		{"task", "list", "--where", "github", "--all", "--offline"},
		{"task", "show", "gh:PVTI_1", "--offline"},
		{"project", "show", "amasok/1", "--offline"},
		{"project", "list"},
	} {
		out, err := runPR(t, f, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "fake: line") {
				t.Errorf("%v: a title made a line of its own: %q", args, line)
			}
		}
	}
}

// Item 5: a filter an item cannot take says so on stderr (text) and leaves items out, in
// --json too; limit.
func TestAttackCLIUnappliedFiltersAndLimit(t *testing.T) {
	atkEnv(t)
	f := fakegithub.New(t)
	for _, extra := range [][]string{{"--tag", "x"}, {"--section", "x"}, {"--field", "a=b"}, {"--assignee", "u2"}} {
		args := append([]string{"task", "list", "--where", "github", "--offline", "--json"}, extra...)
		out, err := runPR(t, f, args...)
		if err != nil {
			continue
		}
		if strings.Contains(out, "gh:PVTI_") {
			t.Errorf("%v listed an item:\n%s", args, out)
		}
		if !strings.Contains(out, "注意") {
			t.Errorf("%v: no note:\n%s", args, out)
		}
	}
	out, err := runPR(t, f, "task", "list", "--where", "github", "--offline", "--json", "--limit", "1", "--all")
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
		t.Errorf("limit 1: %v %d\n%s", err, len(got), out)
	}
}
