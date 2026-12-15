package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub's items with several assignees (Issue #240, design 7 章): mine when I am one of
// them, with others too; none (and "assignee" unapplied) when I am not.
func TestGitHubItemsSeveralAssignees(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	ctx := context.Background()
	list := func(assignees ...string) app.TaskListResult {
		t.Helper()
		tl, err := s.query().BuildFilterWhere(ctx, readmodel.FilterSpec{Assignees: assignees, DefaultAssignee: "me"}, app.WhereGitHub, testNow)
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.query().ListTasksNoted(ctx, tl)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, as := range [][]string{{"me"}, {"me", "u2"}, {"u2", "me"}} {
		if res := list(as...); strings.Join(gids(res.Tasks), ",") != "gh:PVTI_1" || len(res.Unapplied) != 0 {
			t.Errorf("%v: %v %v", as, gids(res.Tasks), res.Unapplied)
		}
	}
	if res := list("u2"); len(res.Tasks) != 0 || !slices.Contains(res.Unapplied, "assignee") {
		t.Errorf("another only: %v %v", gids(res.Tasks), res.Unapplied)
	}
	// an empty assignee is none written: the default (me), which items do not take as asked
	if res := list(""); len(res.Unapplied) != 0 || len(res.Tasks) == 0 {
		t.Errorf("assignees [\"\"]: %v %v", gids(res.Tasks), res.Unapplied)
	}
}
