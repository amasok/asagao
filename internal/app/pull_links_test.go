package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// PullLinkIndex (Issue #266, design 7 章 0・3).

func TestPullLinkIndexNotInUse(t *testing.T) {
	ctx := context.Background()
	f := &fakePullQuery{pairs: []readmodel.PullLinkPair{{Task: "1"}}}
	got, err := Query{Pulls: f}.PullLinkIndex(ctx, nil)
	if err != nil || got == nil || len(got) != 0 || len(f.reposAsked) != 0 {
		t.Fatalf("logged out: %v %v, asked %v", got, err, f.reposAsked)
	}
	got, err = Query{}.PullLinkIndex(ctx, nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no store: %v %v", got, err)
	}
	f.view.InUse = true
	got, err = Query{Pulls: f}.PullLinkIndex(ctx, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("in use: %v %v", got, err)
	}
	f.pairs = nil
	if got, err = (Query{Pulls: f}).PullLinkIndex(ctx, nil); err != nil || got == nil {
		t.Fatalf("none: %#v %v", got, err)
	}
}

func TestPullLinkIndexRepos(t *testing.T) {
	ctx := context.Background()
	f := &fakePullQuery{view: readmodel.GitHubView{InUse: true}}
	q := Query{Pulls: f}
	if _, err := q.PullLinkIndex(ctx, []string{"O/R", "o/r", "a/b.c"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"o/r", "a/b.c"}; !slices.Equal(f.reposAsked[0], want) {
		t.Fatalf("asked %v, want %v", f.reposAsked[0], want)
	}
	for _, bad := range []string{"asagao", "o/r/x", "o/r#1", "", " o/r", "-o/r?", "o/"} {
		if _, err := q.PullLinkIndex(ctx, []string{"o/r", bad}); !errors.Is(err, ErrPullLinkRepoForm) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	many := make([]string, MaxPullLinkRepos+1)
	for i := range many {
		many[i] = "o/r" + strconv.Itoa(i)
	}
	if _, err := q.PullLinkIndex(ctx, many); !errors.Is(err, ErrPullLinkRepoCount) {
		t.Errorf("101: %v", err)
	}
	if _, err := q.PullLinkIndex(ctx, many[:MaxPullLinkRepos]); err != nil {
		t.Errorf("100: %v", err)
	}
	if len(f.reposAsked) != 2 {
		t.Fatalf("the store was asked %d times, want 2 (none for the errors)", len(f.reposAsked))
	}
	// not in use: the errors still say what is wrong
	f.view.InUse = false
	if _, err := q.PullLinkIndex(ctx, []string{"asagao"}); !errors.Is(err, ErrPullLinkRepoForm) {
		t.Errorf("logged out: %v", err)
	}
}
