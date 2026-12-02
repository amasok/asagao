package cli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// keepPull puts pull request PR_7 (o/r#7, by an outsider, with control characters in its
// strings) in GitHub's cache, linked to prCLITask from its text, as a sync would.
func keepPull(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_7", Repo: "o/r", Number: 7, Title: "決済\x1b[31mの修正", Author: "stranger",
		AuthorAssociation: "CONTRIBUTOR", State: "open", ReviewDecision: "changes_requested", CI: "failure", Unresolved: 2,
		Reviews:  []ghmodel.Review{{Author: "bob", State: "changes_requested"}},
		Requests: []ghmodel.Request{{Login: "carol"}}, UpdatedAt: now.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: prCLITask}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339),
		"synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}, State: state}, now); err != nil {
		t.Fatal(err)
	}
	open, err := st.GitHubOpenRefs(ctx)
	if err != nil || len(open) != 1 {
		t.Fatalf("open refs %+v %v", open, err)
	}
	if err := st.SetGitHubRefs(ctx, "gh:PR_7", open[0].Version, []string{prCLITask}, false, "", now); err != nil {
		t.Fatal(err)
	}
}

const prDetailsAnswer = `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4900,"resetAt":"2026-12-02T10:00:00Z","cost":1},
 "node":{"id":"PR_7","number":7,"title":"決済の修正","body":"","headRefName":"eng-7","state":"OPEN","isDraft":false,
  "reviewDecision":"CHANGES_REQUESTED","updatedAt":"2026-12-01T00:00:00Z","authorAssociation":"CONTRIBUTOR",
  "author":{"login":"stranger"},"repository":{"nameWithOwner":"o/r"},"url":"https://evil.example/pull/7",
  "latestReviews":{"nodes":[]},"reviewRequests":{"nodes":[]},"reviewThreads":{"totalCount":1,"nodes":[{"isResolved":false}]},
  "commits":{"nodes":[]},
  "reviewBodies":{"nodes":[{"author":{"login":"bob"},"state":"CHANGES_REQUESTED","submittedAt":"2026-12-01T09:20:00Z","body":"直して\u001b]0;x\u0007ください"}]},
  "threadDetails":{"nodes":[{"isResolved":false,"isOutdated":false,"path":"pay/api.go","line":42,
    "comments":{"nodes":[{"author":{"login":"bob"},"body":"タイムアウトを\u001b[2J付けて","createdAt":"2026-12-01T09:19:00Z"}]}},
   {"isResolved":true,"isOutdated":false,"path":"done.go","line":1,"comments":{"nodes":[{"author":{"login":"bob"},"body":"済み","createdAt":"2026-12-01T08:00:00Z"}]}}]}}}`

// task show lists the linked pull requests (and --json gives them in pull_requests), with
// the outsider said, and without the control characters GitHub sent.
func TestTaskShowPulls(t *testing.T) {
	prEnv(t)
	keepPull(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "task", "show", prCLITask, "--offline")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"プルリクエスト:", "o/r#7", "[オープン] 変更の依頼", "CI 失敗", "未解決 2", "[外の人 @stranger]",
		"https://github.com/o/r/pull/7", "(GitHub たった今の情報)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Errorf("a control character came out:\n%q", out)
	}
	out, err = runPR(t, f, "task", "show", prCLITask, "--offline", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		GID          string                  `json:"gid"`
		PullRequests []readmodel.PullSummary `json:"pull_requests"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.PullRequests) != 1 || !got.PullRequests[0].External || got.PullRequests[0].Link != "text" ||
		got.PullRequests[0].URL != "https://github.com/o/r/pull/7" || got.GID != prCLITask {
		t.Errorf("json %+v", got)
	}
	if len(f.Queries()) != 0 {
		t.Errorf("--offline asked GitHub %d times", len(f.Queries()))
	}
}

// Without GitHub in use, task show --json is as before: no pull_requests, and GitHub is
// not asked.
func TestTaskShowWithoutGitHub(t *testing.T) {
	authTestEnv(t, "")
	prEnvTaskOnly(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "task", "show", prCLITask, "--offline", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "pull_requests") || len(f.Queries()) != 0 {
		t.Errorf("GitHub showed while not in use:\n%s", out)
	}
	out, _ = runPR(t, f, "task", "show", prCLITask, "--offline")
	if strings.Contains(out, "プルリクエスト") {
		t.Errorf("a section while not in use:\n%s", out)
	}
}

func prEnvTaskOnly(t *testing.T) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: prCLITask, Name: "決済"}}); err != nil {
		t.Fatal(err)
	}
}

// pr show fetches the details again and shows the reviews and the unresolved comments
// (all with --all), without the control characters; its --json is
// get_pull_request_reviews's shape; a pull request asagao did not fetch is refused
// without asking GitHub.
func TestPRShow(t *testing.T) {
	prEnv(t)
	keepPull(t)
	f := fakegithub.New(t)
	f.Answer("PullDetails", prDetailsAnswer)
	out, err := runPR(t, f, "pr", "show", "o/r#7")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o/r#7 決済の修正  [オープン]", "[外の人 @stranger]", "ブランチ eng-7", "タスク: " + prCLITask + " 決済",
		"レビュー:", "@bob", "変更の依頼", "未解決のコメント (1):", "pay/api.go:42", "タイムアウトを[2J付けて",
		"https://github.com/o/r/pull/7"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.ContainsAny(out, "\x1b\x07") || strings.Contains(out, "done.go") || strings.Contains(out, "evil.example") {
		t.Errorf("control characters, a resolved thread or GitHub's url came out:\n%q", out)
	}
	if n := len(f.Queries()); n != 1 {
		t.Errorf("%d queries", n)
	}
	// Within a minute: from the cache, GitHub not asked again.
	out, err = runPR(t, f, "pr", "show", prCLITask, "--all", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		PullRequests []usecase.PullReviews `json:"pull_requests"`
		Note         string                `json:"note"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.PullRequests) != 1 || len(got.PullRequests[0].Threads) != 2 || got.PullRequests[0].Reviews[0].Body != "直して]0;xください" ||
		got.PullRequests[0].URL != "https://github.com/o/r/pull/7" || !got.PullRequests[0].External {
		t.Errorf("json %+v", got)
	}
	if n := len(f.Queries()); n != 1 {
		t.Errorf("asked again within a minute: %d queries", n)
	}

	_, err = runPR(t, f, "pr", "show", "x/y#9")
	if !errors.Is(err, usecase.ErrPullNotKept) || len(f.Queries()) != 1 {
		t.Errorf("not kept: %v, %d queries", err, len(f.Queries()))
	}
}
