package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Allow (Issue #188) sees every field as resolved (its node id and name, however it was
// named), after all of them resolved, and one refusal queues none of the changes.
func TestGitHubFieldsAllow(t *testing.T) {
	ctx := context.Background()
	st, g := ghFieldsEnv(t, false)
	refuse := errors.New("not allowed")
	var seen []string
	g.Allow = func(id, name string) error {
		seen = append(seen, id+"/"+name)
		if name == "Due" {
			return refuse
		}
		return nil
	}
	_, err := g.Set(ctx, []app.GitHubFieldChange{
		{Item: "gh:PVTI_1", Field: "status", Value: "done"},
		{Item: "gh:PVTI_1", Field: "F_due", Value: "+2d"},
	})
	if !errors.Is(err, refuse) {
		t.Fatalf("err = %v", err)
	}
	if !slices.Equal(seen, []string{"F_status/Status", "F_due/Due"}) {
		t.Errorf("seen %v", seen)
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
		t.Errorf("queued %d", len(ops))
	}
	// a change that does not resolve is that error, before Allow is asked
	seen = nil
	if _, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Nope", Value: "x"}}); !errors.Is(err, app.ErrGitHubUnknownField) || len(seen) != 0 {
		t.Errorf("unknown field: %v, seen %v", err, seen)
	}
	// allowed: queued
	if _, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "done"}}); err != nil {
		t.Fatal(err)
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 1 {
		t.Errorf("queued %d", len(ops))
	}
}
