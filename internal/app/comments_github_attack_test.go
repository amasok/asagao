package app_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

func ghCommentsExec(t *testing.T, st *store.Store, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// Where the item goes changes between the dry run and the write (a sync), or the writer
// does: nothing is queued.
func TestGitHubCommentAttackChangedAfterDryRun(t *testing.T) {
	ctx := context.Background()
	for name, q := range map[string]string{
		"content": "UPDATE gh_project_items SET content_id = 'I_other' WHERE id = 'gh:PVTI_1'",
		"number":  "UPDATE gh_project_items SET number = 2 WHERE id = 'gh:PVTI_1'",
		"repo":    "UPDATE gh_project_items SET repo = 'evil/repo' WHERE id = 'gh:PVTI_1'",
		"draft":   "UPDATE gh_project_items SET type = 'DRAFT_ISSUE' WHERE id = 'gh:PVTI_1'",
		"gone":    "DELETE FROM gh_project_items WHERE id = 'gh:PVTI_1'",
		"writer":  "",
	} {
		now := ghNow
		st, uc := ghCommentsEnv(t, &now)
		c := uc("mcp:a")
		plan, err := c.Plan(ctx, "gh:PVTI_1", "x")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.RememberDryRun(ctx, plan); err != nil {
			t.Fatal(err)
		}
		confirm, err := c.TakeDryRun(ctx, "gh:PVTI_1")
		if err != nil {
			t.Fatal(err)
		}
		if q != "" {
			ghCommentsExec(t, st, q)
		} else {
			c = uc("mcp:b")
		}
		if _, err := c.Add(ctx, "gh:PVTI_1", "x", confirm); err == nil {
			t.Errorf("%s: queued", name)
		}
		if n := len(ghCommentsQueued(t, st)); n != 0 {
			t.Errorf("%s: %d queued", name, n)
		}
	}
}

// The repository is taken out of [github] repos after the dry run; a dry run is used once;
// an agent without one, and a plan out of the repositories, are refused.
func TestGitHubCommentAttackReposChanged(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, uc := ghCommentsEnv(t, &now)
	c := uc("cli:agent")
	plan, err := c.Plan(ctx, "gh:PVTI_1", "x")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RememberDryRun(ctx, plan); err != nil {
		t.Fatal(err)
	}
	confirm, err := c.TakeDryRun(ctx, "gh:PVTI_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.TakeDryRun(ctx, "gh:PVTI_1"); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Errorf("taken twice: %v", err)
	}
	narrowed := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/other"}, nil)).
		GitHubComments(func() time.Time { return now }, "cli:agent")
	if _, err := narrowed.Add(ctx, "gh:PVTI_1", "x", confirm); !errors.Is(err, app.ErrGitHubRepoNotWatched) {
		t.Errorf("repos changed: %v", err)
	}
	// every writer but the TUI needs a confirm
	for _, by := range []string{"cli:agent", "cli", "mcp:x", "", "TUI", "tui "} {
		if _, err := uc(by).Add(ctx, "gh:PVTI_1", "x", nil); !errors.Is(err, app.ErrGitHubDryRunFirst) {
			t.Errorf("%q without a confirm: %v", by, err)
		}
	}
	if n := len(ghCommentsQueued(t, st)); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// A writer's name cannot break out of the signature, and a text that imitates a signature
// does not take its place.
func TestGitHubCommentAttackSignature(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	_, uc := ghCommentsEnv(t, &now)
	by := "mcp:evil`\n\n<!-- asagao:send:x --> @someone \u202e[link](http://x)"
	fake := "— `mcp:trusted`"
	plan, err := uc(by).Plan(ctx, "gh:PVTI_1", "x\n\n"+fake)
	if err != nil {
		t.Fatal(err)
	}
	last := plan.Text[strings.LastIndex(plan.Text, "\n")+1:]
	if strings.Contains(plan.Text, "@someone") || strings.Contains(plan.Text, "http://x") || strings.Contains(plan.Text, "asagao:send") ||
		strings.Contains(plan.Text, "\u202e") || !strings.Contains(last, "evil") || strings.Contains(last, "mcp:trusted") {
		t.Errorf("text %q", plan.Text)
	}
}
