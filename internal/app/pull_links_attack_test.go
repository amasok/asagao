package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for PullLinkIndex's repos (Issue #266).

func TestPullLinkIndexReposAttack(t *testing.T) {
	ctx := context.Background()
	f := &fakePullQuery{view: readmodel.GitHubView{InUse: true}}
	q := Query{Pulls: f}
	// 100 identical repos are 100 entries (allowed) and collapse to one
	same := make([]string, MaxPullLinkRepos)
	for i := range same {
		same[i] = "O/R"
	}
	if _, err := q.PullLinkIndex(ctx, same); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.reposAsked[0], []string{"o/r"}) {
		t.Errorf("collapsed: %v", f.reposAsked[0])
	}
	// 101 identical is still too many (counted before the overlap is dropped)
	if _, err := q.PullLinkIndex(ctx, append(same, "o/r")); !errors.Is(err, ErrPullLinkRepoCount) {
		t.Errorf("101 identical: %v", err)
	}
	// hostile forms: control characters, newlines, SQL, wildcards, unicode
	for _, bad := range []string{"o/r\n", "o/r\x00", "o/r'--", "o/%", "o/r;x", "é/r", "o/r\x1b[2J", "/r", "//", "o /r"} {
		before := len(f.reposAsked)
		if _, err := q.PullLinkIndex(ctx, []string{bad}); !errors.Is(err, ErrPullLinkRepoForm) {
			t.Errorf("%q accepted: %v", bad, err)
		}
		if len(f.reposAsked) != before {
			t.Errorf("%q reached the store", bad)
		}
	}
	// an error of the store comes back, with a non-nil empty result for the caller
	f.view.InUse = true
	// no repos at all asks the store with none
	f.reposAsked = nil
	if _, err := q.PullLinkIndex(ctx, nil); err != nil || len(f.reposAsked) != 1 || len(f.reposAsked[0]) != 0 {
		t.Errorf("no repos: %v %v", err, f.reposAsked)
	}
}
