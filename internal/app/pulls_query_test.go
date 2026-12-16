package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

type fakePullQuery struct {
	view    readmodel.GitHubView
	pulls   map[string][]readmodel.PullSummary
	details map[string]readmodel.PullDetail
	asked   [][]string
	// fields are the tasks' PR fields (whatever the name asked), kept the cache's pull
	// requests by pullreq.Key.ID (Issue #167); fieldAsked the names asked.
	fields     map[string]readmodel.PRFieldValue
	kept       map[string]bool
	fieldAsked []string
	// pairs are what PullLinkIndex gives; reposAsked the repositories it was asked for.
	pairs      []readmodel.PullLinkPair
	reposAsked [][]string
}

func (f *fakePullQuery) PullLinkIndex(_ context.Context, repos []string) ([]readmodel.PullLinkPair, error) {
	f.reposAsked = append(f.reposAsked, repos)
	return f.pairs, nil
}

func (f *fakePullQuery) PRFieldValues(_ context.Context, gids []string, field string) (map[string]readmodel.PRFieldValue, error) {
	f.fieldAsked = append(f.fieldAsked, field)
	out := map[string]readmodel.PRFieldValue{}
	for _, g := range gids {
		if v, ok := f.fields[g]; ok {
			out[g] = v
		}
	}
	return out, nil
}
func (f *fakePullQuery) KeptPulls(_ context.Context, keys []readmodel.PullSpec) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range keys {
		if id := (pullreq.Key{Repo: k.Repo, Number: k.Number}).ID(); f.kept[id] {
			out[id] = true
		}
	}
	return out, nil
}

func (f *fakePullQuery) GitHubView(context.Context) (readmodel.GitHubView, error) { return f.view, nil }
func (f *fakePullQuery) TaskPulls(_ context.Context, gids []string) (map[string][]readmodel.PullSummary, error) {
	f.asked = append(f.asked, gids)
	out := map[string][]readmodel.PullSummary{}
	for _, g := range gids {
		if ps, ok := f.pulls[g]; ok {
			out[g] = ps
		}
	}
	return out, nil
}
func (f *fakePullQuery) PullsRemovedByAI(context.Context, string) ([]readmodel.PullSummary, error) {
	return nil, nil
}
func (f *fakePullQuery) GitHubPullDetail(_ context.Context, id string) (readmodel.PullDetail, error) {
	d, ok := f.details[id]
	if !ok {
		return d, readmodel.ErrNotFound
	}
	return d, nil
}
func (f *fakePullQuery) GitHubPullOf(_ context.Context, s readmodel.PullSpec) (string, error) {
	if _, ok := f.details[s.ID]; ok {
		return s.ID, nil
	}
	return "", readmodel.ErrNotFound
}

var pqNow = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

func summary(id, state, decision string) readmodel.PullSummary {
	return readmodel.PullSummary{ID: id, Repo: "o/r", Number: 1, State: state, ReviewDecision: decision,
		FetchedAt: pqNow.Format(time.RFC3339Nano), UpdatedAt: pqNow.Format(time.RFC3339)}
}

// The marks of a list's rows are read in one query, and none while GitHub is not in use
// (links left from before a logout); a task's pull requests come the most worth attention
// first, with their details.
func TestPullsQuery(t *testing.T) {
	ctx := context.Background()
	f := &fakePullQuery{
		pulls: map[string][]readmodel.PullSummary{
			"1": {summary("gh:a", "merged", ""), summary("gh:b", "open", "changes_requested")},
			"2": {summary("gh:c", "closed", "")},
		},
		details: map[string]readmodel.PullDetail{"gh:b": {Threads: []ghmodel.Thread{{Path: "x"}}}},
	}
	q := Query{Pulls: f}
	if b, err := q.PullBadges(ctx, i18n.Ja, []string{"1", "2"}, pqNow); err != nil || len(b) != 0 || len(f.asked) != 0 {
		t.Fatalf("not in use: %v %v", b, err)
	}
	if v, err := q.PullsOfTask(ctx, "1"); err != nil || len(v.Pulls) != 0 {
		t.Fatalf("not in use: %+v %v", v, err)
	}
	// gh's token chosen in the settings: in use without a login recorded.
	viaGH := (&UseCases{ports: Ports{PullQuery: f}}).WithGitHubViaGH(true).Query()
	if v, err := viaGH.GitHubView(ctx); err != nil || !v.InUse {
		t.Fatalf("gh's token: %+v %v", v, err)
	}
	if b, err := viaGH.PullBadges(ctx, i18n.Ja, []string{"1"}, pqNow); err != nil || len(b) != 1 {
		t.Fatalf("gh's token: badges %v %v", b, err)
	}
	f.asked = nil
	f.view.InUse = true
	b, err := q.PullBadges(ctx, i18n.Ja, []string{"1", "2", "3"}, pqNow)
	if err != nil || len(f.asked) != 1 || len(b) != 1 || b["1"].Text() != "[PR 要修正 +1]" {
		t.Fatalf("badges %v, %v, asked %v", b, err, f.asked)
	}
	v, err := q.PullsOfTask(ctx, "1")
	if err != nil || len(v.Pulls) != 2 || v.Pulls[0].ID != "gh:b" || len(v.Pulls[0].Threads) != 1 || v.Pulls[1].ID != "gh:a" {
		t.Fatalf("pulls %+v, %v", v.Pulls, err)
	}
	if _, err := q.PullByID(ctx, readmodel.PullSpec{ID: "gh:zzz"}); !errors.Is(err, ErrPullNotKept) {
		t.Errorf("not kept: %v", err)
	}
	if _, err := (Query{}).PullByID(ctx, readmodel.PullSpec{ID: "gh:b"}); !errors.Is(err, ErrPullNotKept) {
		t.Errorf("no store: %v", err)
	}
}

// The reviews of a pull request: the texts when the details were fetched, else the states;
// resolved threads only when asked for.
func TestReviewsOf(t *testing.T) {
	d := readmodel.PullDetail{PullSummary: readmodel.PullSummary{ID: "gh:a", Reviews: []ghmodel.Review{{Author: "bob", State: "approved"}}},
		Threads: []ghmodel.Thread{{Path: "a", Resolved: true}, {Path: "b"}}}
	r := ReviewsOf(d, false)
	if len(r.Reviews) != 1 || r.Reviews[0].Body != "" || len(r.Threads) != 1 || r.Threads[0].Path != "b" || r.Tasks == nil {
		t.Errorf("%+v", r)
	}
	d.ReviewBodies = []ghmodel.ReviewBody{{Author: "bob", State: "approved", Body: "よい"}}
	if r := ReviewsOf(d, true); len(r.Threads) != 2 || r.Reviews[0].Body != "よい" {
		t.Errorf("%+v", r)
	}
}
