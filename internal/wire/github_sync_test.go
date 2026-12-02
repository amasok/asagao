package wire

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

const ghPage = `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4900,"resetAt":"2026-12-02T10:00:00Z","cost":1},
 "repository":{"pullRequests":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[
  {"id":"PR_1","number":7,"title":"ログイン","body":"asana#ENG-42 を直す","headRefName":"x","isDraft":false,"state":"OPEN",
   "updatedAt":"2099-01-01T00:00:00Z","authorAssociation":"NONE","author":{"login":"stranger"},
   "repository":{"nameWithOwner":"o/r"}}]}}}`

// The pieces as the wiring puts them together: Asana offline, GitHub fetched, the
// reference resolved from the cache; GitHub's 500 is in providers only; without a login
// nothing is asked of GitHub and nothing is shown.
func TestGitHubThroughTheRemote(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetCustomIDTaskGID(ctx, "ENG-42", "111"); err != nil {
		t.Fatal(err)
	}
	// Not logged in: the token is not even read.
	reads := 0
	notIn, err := gitHub(ctx, st, settings.Config{}, func(context.Context) (string, error) { reads++; return "t", nil }, nil)
	if notIn != nil || err != app.ErrProviderNotSetUp || reads != 0 {
		t.Fatalf("without a login: %v, %v, %d reads", notIn, err, reads)
	}
	if _, err := st.LoginGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	f := fakegithub.New(t)
	f.Answer("RepoPulls", ghPage)
	cfg := settings.Config{}
	cfg.GitHub.Repos = []string{"o/r"}
	loggedIn := true
	load := func(context.Context) (string, error) {
		if !loggedIn {
			return "", app.ErrProviderNotSetUp
		}
		return "github_pat_SECRET", nil
	}
	remote := app.NewRemote(app.RemoteConfig{
		GitHub: func(ctx context.Context) (app.Provider, error) {
			return gitHub(ctx, st, cfg, load, nil, github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
		},
		Links: PullLinks(st),
	})
	res, err := remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	if err == nil {
		t.Error("Asana offline gave no error")
	}
	if len(res.Providers) != 1 || res.Providers[0].Pulls != 1 || res.Providers[0].Links != 1 || res.Providers[0].Error != "" {
		t.Fatalf("providers = %+v", res.Providers)
	}
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_1"); !slices.Equal(got, []string{"111"}) {
		t.Errorf("linked = %v", got)
	}
	if s, _ := st.GitHubStatus(ctx, nil); s == nil || s.Pulls != 1 || s.RateRemaining != 4900 {
		t.Errorf("status = %+v", s)
	}

	f.Fail("PullNodes", 502, "bad gateway") // the linked open pull request is fetched again first
	res, _ = remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	if len(res.Providers) != 1 || !strings.Contains(res.Providers[0].Error, "502") {
		t.Errorf("providers = %+v", res.Providers)
	}

	// Logged out (the cache emptied): nothing is asked, nothing shown.
	loggedIn = false
	if err := st.ResetGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	n := len(f.Queries())
	res, _ = remote.Sync(ctx, readmodel.SyncOptions{Interactive: true}) // the old connection gives up (generation)
	res, _ = remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	if res.Providers != nil || len(f.Queries()) != n {
		t.Errorf("after the logout: providers %+v, %d more queries", res.Providers, len(f.Queries())-n)
	}
	if s, _ := st.GitHubStatus(ctx, nil); s != nil {
		t.Errorf("status after the logout = %+v", s)
	}
}
