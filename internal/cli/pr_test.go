package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

const prCLITask = "1204567890123456"

func prJSON(id, repo string, number int, author string) string {
	b, _ := json.Marshal(map[string]any{"id": id, "number": number, "title": "t", "body": "", "headRefName": "x", "state": "OPEN",
		"updatedAt": "2026-12-01T00:00:00Z", "authorAssociation": "NONE", "author": map[string]any{"login": author},
		"repository": map[string]any{"nameWithOwner": repo}})
	return `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4900,"resetAt":"2026-12-02T10:00:00Z","cost":1},"repository":{"pullRequest":` + string(b) + `}}`
}

// prEnv is a data and config directory watching o/r, logged in to GitHub, with Asana task
// prCLITask in the cache.
func prEnv(t *testing.T) {
	t.Helper()
	authTestEnv(t, "[github]\nrepos = [\"o/r\"]\n")
	if err := githubTokenFile().Save(context.Background(), &tokenstore.Credentials{PersonalAccessToken: ghAttackToken, UserGID: "U_me", UserName: "me"}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: prCLITask, Name: "決済"}}); err != nil {
		t.Fatal(err)
	}
}

func runPR(t *testing.T, f *fakegithub.Server, args ...string) (string, error) {
	t.Helper()
	cmd := newRoot(&app{wiring: wiringTo(f.URL+"/graphql", f.Client())})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func prKept(t *testing.T) (pulls, links int) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, s := range []readmodel.PullSpec{{Repo: "o/r", Number: 7}, {Repo: "x/y", Number: 8}, {Repo: "x/y", Number: 9}} {
		if id, err := st.GitHubPullOf(context.Background(), s); err == nil {
			pulls++
			got, _ := st.GitHubLinkedTasks(context.Background(), id)
			links += len(got)
		}
	}
	return pulls, links
}

// pr link fetches a pull request of a watched repository and links it as cli:agent; twice
// is one link; pr unlink removes it.
func TestPRLinkCLI(t *testing.T) {
	prEnv(t)
	f := fakegithub.New(t)
	f.Answer("PullByNumber", prJSON("PR_7", "o/r", 7, "stranger"))
	out, err := runPR(t, f, "--json", "pr", "link", prCLITask, "https://github.com/o/r/pull/7/files")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var res usecase.PullLinkResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Pull.ID != "gh:PR_7" || res.Pull.URL != "https://github.com/o/r/pull/7" || !res.Pull.External || res.Actor != "cli:agent" || res.State != "active" {
		t.Fatalf("out = %s (%v)", out, err)
	}
	if out, err := runPR(t, f, "pr", "link", prCLITask, "o/r#7"); err != nil || !strings.Contains(out, "結び付けました") {
		t.Fatalf("again: %v %s", err, out)
	}
	if len(f.Queries()) != 1 {
		t.Errorf("GitHub was asked %d times (the second is in the cache)", len(f.Queries()))
	}
	if p, l := prKept(t); p != 1 || l != 1 {
		t.Errorf("kept %d pull requests, %d links", p, l)
	}
	if out, err := runPR(t, f, "pr", "unlink", prCLITask, "o/r#7"); err != nil || !strings.Contains(out, "外しました") {
		t.Fatalf("unlink: %v %s", err, out)
	}
	if _, l := prKept(t); l != 0 {
		t.Errorf("%d links after unlink", l)
	}
}

// pr link does not link (nor keep) a pull request neither watched nor the user's, nor one
// GitHub does not show, with the same words; offline it asks nothing and writes nothing.
func TestPRLinkCLIRefuses(t *testing.T) {
	prEnv(t)
	f := fakegithub.New(t)
	f.Answer("PullByNumber", prJSON("PR_8", "x/y", 8, "stranger"))
	out, err := runPR(t, f, "pr", "link", prCLITask, "x/y#8")
	if err == nil || !strings.Contains(err.Error(), "この PR は結べません") {
		t.Errorf("not watched, not mine: %v %s", err, out)
	}
	f.Answer("PullByNumber", `{"viewer":{"id":"U_me","login":"me"},"repository":null}`)
	_, err2 := runPR(t, f, "pr", "link", prCLITask, "x/y#9")
	if err2 == nil || err == nil || err2.Error() != err.Error() {
		t.Errorf("a pull request not shown is told apart: %v / %v", err2, err)
	}
	n := len(f.Queries())
	if _, err := runPR(t, f, "pr", "link", "--offline", prCLITask, "x/y#9"); err == nil || !strings.Contains(err.Error(), "GitHub につながらない") {
		t.Errorf("offline: %v", err)
	}
	if len(f.Queries()) != n {
		t.Error("offline asked GitHub")
	}
	// GitHub failing: nothing written either.
	down := fakegithub.New(t)
	down.Fail("PullByNumber", 502, "bad gateway")
	if _, err := runPR(t, down, "pr", "link", prCLITask, "o/r#7"); err == nil || !strings.Contains(err.Error(), "GitHub につながらない") {
		t.Errorf("GitHub down: %v", err)
	}
	if _, err := runPR(t, f, "pr", "link", prCLITask, "not-a-pr"); err == nil || !strings.Contains(err.Error(), "owner/name#番号") {
		t.Errorf("a malformed pull request: %v", err)
	}
	if p, l := prKept(t); p != 0 || l != 0 {
		t.Errorf("kept %d pull requests, %d links", p, l)
	}
	// Mine, in a repository not watched: linked.
	f.Answer("PullByNumber", prJSON("PR_9", "x/y", 9, "me"))
	if out, err := runPR(t, f, "pr", "link", prCLITask, "x/y#9"); err != nil {
		t.Errorf("mine: %v %s", err, out)
	}
}
