package wire

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// answerDeskPull makes f answer pull request PR_1 of body and branch name head, updated at,
// both to the repository's list and to a fetch of the linked ones.
func answerDeskPull(f *fakegithub.Server, body, head, at string) {
	const top = `"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4900,"resetAt":"2026-12-02T10:00:00Z","cost":1}`
	node := `{"id":"PR_1","number":7,"title":"ログイン","body":"` + body + `","headRefName":"` + head + `","isDraft":false,"state":"OPEN",
   "updatedAt":"` + at + `","authorAssociation":"NONE","author":{"login":"stranger"},"repository":{"nameWithOwner":"o/r"}}`
	f.Answer("RepoPulls", `{`+top+`,"repository":{"pullRequests":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[`+node+`]}}}`)
	f.Answer("PullNodes", `{`+top+`,"nodes":[`+node+`]}`)
}

// Issue #263 段 3 (8 章 9), the whole way of a sync: "desk:<id>" in the body and
// "desk-<id>" in the branch name link the desk tasks; gone from the text, the links go at
// the next sync.
func TestGitHubLinksDeskTasksThroughTheRemote(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	p, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []string
	for _, name := range []string{"本文", "ブランチ"} {
		g, err := st.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: name}, desk.ByTUI, now)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, g)
	}
	inBody, inBranch := tasks[0], tasks[1]
	if _, err := st.LoginGitHub(ctx); err != nil {
		t.Fatal(err)
	}
	f := fakegithub.New(t)
	answerDeskPull(f, "直す "+inBody, "feat/desk-"+strings.TrimPrefix(inBranch, "desk:")+"-login", "2099-01-01T00:00:00Z")
	cfg := settings.Config{}
	cfg.GitHub.Repos = []string{"o/r"}
	remote := app.NewRemote(app.RemoteConfig{
		GitHub: func(ctx context.Context) (app.Provider, error) {
			return gitHub(ctx, st, cfg, func(context.Context) (string, error) { return "github_pat_x", nil }, nil,
				github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
		},
		Links: PullLinks(st),
	})
	shown := func(g string) []string {
		t.Helper()
		m, err := st.TaskPulls(ctx, []string{g})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, pr := range m[g] {
			out = append(out, pr.ID)
			if !pr.External {
				t.Errorf("%s: an outsider's pull request is not marked", g)
			}
		}
		return out
	}
	remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	for _, g := range tasks {
		if got := shown(g); len(got) != 1 || got[0] != "gh:PR_1" {
			t.Fatalf("%s shows %v", g, got)
		}
	}

	answerDeskPull(f, "直した", "x", "2099-01-02T00:00:00Z")
	remote.Sync(ctx, readmodel.SyncOptions{Interactive: true})
	for _, g := range tasks {
		if got := shown(g); len(got) != 0 {
			t.Errorf("%s still shows %v", g, got)
		}
	}
}
