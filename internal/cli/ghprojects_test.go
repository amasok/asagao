package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// projectsEnv is prEnv whose settings sync the GitHub Project amasok/1, with amasok/1 and
// amasok/2 (taken out of the settings, not synced since) in GitHub's cache:
// amasok/1 has PVTI_1 (amasok/asagao#142, control characters in its title) and PVTI_2 (a
// pull request of other/lib by its OWNER: external); amasok/2 has PVTI_9.
func projectsEnv(t *testing.T) { t.Helper(); projectsEnvWith(t, false) }

// projectsEnvWith is projectsEnv; writable: the viewer may change amasok/1, which has
// the options Todo and Done (O_D) and a date field 締め切り (F_D) (Issue #106).
func projectsEnvWith(t *testing.T, writable bool) {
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
	// a tag the cache has: an unknown one is an error, not a filter (#237)
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "g9", Name: "日用品"}}); err != nil {
		t.Fatal(err)
	}
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O_T", Name: "Todo", Color: "GREEN"}}}
	p1 := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1, Title: "asagao\x1b[31m",
		UpdatedAt: now, Fields: []ghmodel.ProjectField{status}}
	if writable {
		p1.CanUpdate = true
		p1.Fields[0].Options = append(p1.Fields[0].Options, ghmodel.FieldOption{ID: "O_D", Name: "Done"})
		p1.Fields = append(p1.Fields, ghmodel.ProjectField{ID: "F_D", Name: "締め切り", Type: ghmodel.FieldDate})
	}
	p2 := &ghmodel.Project{Spec: "amasok/2", ID: "PVT_2", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 2, Title: "外した", UpdatedAt: now}
	w1 := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p1, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{
			{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 142,
				Title: "Projects を読む\x1b]0;x\x07", State: "open", Author: "amasok", AuthorAssociation: "OWNER", Assignees: []string{"me"},
				Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}, UpdatedAt: now}},
			{Item: ghmodel.ProjectItem{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_2", Repo: "other/lib", Number: 7, Title: "外の PR",
				State: "open", Author: "mallory", AuthorAssociation: "OWNER", UpdatedAt: now}, Position: 1},
		}}
	w2 := readmodel.GitHubProjectWrite{Spec: "amasok/2", Project: p2, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_9", Type: ghmodel.ItemIssue, ContentID: "I_9", Repo: "amasok/asagao",
			Number: 9, Title: "外した Project の Item", State: "open", Author: "amasok", AuthorAssociation: "OWNER", UpdatedAt: now}}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339),
		"synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1", "amasok/2"}, Projects: []readmodel.GitHubProjectWrite{w1, w2}}}, now); err != nil {
		t.Fatal(err)
	}
}

// task list keeps its default; --where github lists the settings' Project's items, marked,
// without control characters; a filter items cannot take leaves them out, said on stderr
// (the --json stays a list).
func TestTaskListGitHubItems(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "task", "list", "--offline")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "◇") || strings.Contains(out, "Projects を読む") {
		t.Errorf("the default lists items:\n%s", out)
	}
	out, err = runPR(t, f, "task", "list", "--offline", "--where", "github")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"◇ amasok/1", "Projects を読む", "外の PR", "Todo"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.ContainsAny(out, "\x1b\x07") || strings.Contains(out, "外した") {
		t.Errorf("a control character, or the item of a Project out of the settings:\n%q", out)
	}

	out, err = runPR(t, f, "task", "list", "--offline", "--where", "all", "--tag", "日用品", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "注意: GitHub の Item には --tag の絞り込みが効かないので出していません") || strings.Contains(out, "gh:PVTI_") {
		t.Errorf("tag: %s", out)
	}
	if len(f.Queries()) != 0 {
		t.Errorf("task list asked GitHub %d times", len(f.Queries()))
	}
}

// task show of an item reads GitHub's cache (with --offline, nothing asked); one not kept is
// refused without asking GitHub; the URL is asagao's.
func TestTaskShowGitHubItem(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "task", "show", "gh:PVTI_1", "--offline")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Projects を読む", "amasok/asagao#142", "https://github.com/amasok/asagao/issues/142", "Todo"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("a control character:\n%q", out)
	}
	out, err = runPR(t, f, "task", "show", "gh:PVTI_2", "--offline", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct { // MCP's get_task's task
		PermalinkURL string                `json:"permalink_url"`
		GitHub       *readmodel.GitHubItem `json:"github"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.GitHub == nil || !got.GitHub.External || got.PermalinkURL != "https://github.com/other/lib/pull/7" {
		t.Errorf("json %s", out)
	}
	for _, id := range []string{"gh:PVTI_9", "gh:PVTI_nope"} {
		if out, err := runPR(t, f, "task", "show", id); err == nil || !strings.Contains(err.Error(), "asagao が取っていません") {
			t.Errorf("%s: %v\n%s", id, err, out)
		}
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub asked %d times", len(f.Queries()))
	}
}

// The writing commands refuse an item.
func TestWritesRefuseGitHubItem(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	for _, args := range [][]string{
		{"task", "done", "gh:PVTI_1", "--offline"},
		{"comment", "add", "gh:PVTI_1", "x", "--offline"},
		{"task", "assign", "gh:PVTI_1", "me", "--offline"},
	} {
		if out, err := runPR(t, f, args...); err == nil {
			t.Errorf("%v: no error\n%s", args, out)
		}
	}
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("the outbox has %d", len(ops))
	}
}

// task show and project show say the fields can be changed when the viewer may change the
// Project (Issue #106), read only when not.
func TestGitHubShowSaysWhatCanChange(t *testing.T) {
	for _, writable := range []bool{false, true} {
		projectsEnvWith(t, writable)
		f := fakegithub.New(t)
		want, not := "読み取りだけです", "フィールドを変えられます"
		if writable {
			want, not = not, want
		}
		for _, args := range [][]string{{"task", "show", "gh:PVTI_1", "--offline"}, {"project", "show", "amasok/1", "--offline"}} {
			out, err := runPR(t, f, args...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, want) || strings.Contains(out, not) {
				t.Errorf("writable %v, %v: no %q in\n%s", writable, args, want, out)
			}
		}
	}
}

// project list lists the settings' Project last; project show reads it from the cache.
func TestProjectGitHub(t *testing.T) {
	projectsEnv(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "project", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "◇ amasok/1") || strings.Contains(out, "amasok/2") || strings.ContainsAny(out, "\x1b") {
		t.Errorf("project list:\n%q", out)
	}
	out, err = runPR(t, f, "project", "show", "amasok/1", "--offline")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://github.com/users/amasok/projects/1", "Status"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if _, err := runPR(t, f, "project", "show", "amasok/2", "--offline"); err == nil {
		t.Error("a Project out of the settings was shown")
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub asked %d times", len(f.Queries()))
	}
}
