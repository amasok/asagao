package ghsync

import (
	"context"
	"errors"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Mine needs an author: a pull request without one (a deleted account) is not the viewer's
// even when the viewer has no login; Watched compares repositories whatever their case.
func TestPullMineWatchedEdges(t *testing.T) {
	ctx := context.Background()
	f := newFake()
	f.viewer = ghmodel.Viewer{ID: "U_me", Login: ""}
	ghost := pr("PR_g", "o/r", t0, "")
	ghost.Number, ghost.Author = 3, ""
	f.nodes["PR_g"] = ghost
	p := provider(f, openStore(t), Config{Repos: []string{"O/R"}})
	got, err := p.Pull(ctx, readmodel.PullSpec{ID: "gh:PR_g"})
	if err != nil || got.Mine || !got.Watched {
		t.Errorf("%+v, %v", got, err)
	}
	f.viewer = ghmodel.Viewer{ID: "U_me", Login: "Me"}
	ghost.Author = "mE"
	f.nodes["PR_g"] = ghost
	if got, _ := p.Pull(ctx, readmodel.PullSpec{ID: "gh:PR_g"}); !got.Mine {
		t.Error("logins are compared without case")
	}
}

// A refused token is the provider's token-refused error (the connection is made again);
// other failures stay as they are; nothing is written either way; a viewer-less answer is
// no answer.
func TestPullFailuresWriteNothing(t *testing.T) {
	ctx := context.Background()
	for name, err := range map[string]error{
		"401": ghmodel.ErrUnauthorized, "500": errors.New("github: 500"), "rate": &ghmodel.RateLimitedError{Until: t0},
	} {
		st := openStore(t)
		f := newFake()
		f.fail[1] = err
		p := provider(f, st, Config{})
		_, got := p.Pull(ctx, readmodel.PullSpec{Repo: "o/r", Number: 1})
		if got == nil {
			t.Fatalf("%s: no error", name)
		}
		if name == "401" && !errors.Is(got, readmodel.ErrTokenRefused) {
			t.Errorf("401 is %v", got)
		}
		if n := len(pullsKept(t, st)); n != 0 {
			t.Errorf("%s: kept %d", name, n)
		}
	}
	f := newFake()
	f.viewer = ghmodel.Viewer{}
	f.nodes["PR_a"] = pr("PR_a", "o/r", t0, "")
	if _, err := provider(f, openStore(t), Config{}).Pull(ctx, readmodel.PullSpec{Repo: "o/r", Number: 1}); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("no viewer: %v", err)
	}
}

// Another account than the one the cache was made for is never fetched for, by number or id.
func TestPullOtherAccountByIDAndNumber(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.nodes["PR_a"] = pr("PR_a", "o/r", t0, "")
	p := provider(f, st, Config{})
	if _, err := p.Pull(ctx, readmodel.PullSpec{Repo: "o/r", Number: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{State: map[string]string{keyViewerID: "U_first"}}, t0); err != nil {
		t.Fatal(err)
	}
	for _, s := range []readmodel.PullSpec{{Repo: "o/r", Number: 1}, {ID: "gh:PR_a"}} {
		if _, err := p.Pull(ctx, s); !errors.Is(err, readmodel.ErrGitHubGeneration) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}
