package mcpserver

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// A desk task that was deleted is not among a pull request's tasks, and asking for its
// reviews finds none; the Asana task stays.
func TestAttackReviewsDeletedDeskTask(t *testing.T) {
	ctx := context.Background()
	st := reviewsSeed(t)
	g := newDeskTask(t, st, "消える")
	keep := newDeskTask(t, st, "残る")
	for _, x := range []string{g, keep} {
		if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: x, Actor: "tui"}, testNow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DeskDeleteTask(ctx, g, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil }); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: withGitHub(&ghProvider{}), Now: func() time.Time { return testNow }})
	var rv PullReviewsOutput
	if msg := toolError(call(t, cs, "get_pull_request_reviews", map[string]any{"pull_request": "gh:PR_1"}, &rv)); msg != "" {
		t.Fatal(msg)
	}
	if len(rv.PullRequests) != 1 {
		t.Fatalf("%+v", rv)
	}
	tasks := rv.PullRequests[0].Tasks
	if slices.Contains(tasks, g) || !slices.Contains(tasks, keep) || !slices.Contains(tasks, prTask) {
		t.Errorf("tasks %v (deleted %s, kept %s)", tasks, g, keep)
	}
	rv = PullReviewsOutput{}
	call(t, cs, "get_pull_request_reviews", map[string]any{"task": g}, &rv)
	if len(rv.PullRequests) != 0 {
		t.Errorf("reviews of a deleted desk task: %+v", rv.PullRequests)
	}
}
