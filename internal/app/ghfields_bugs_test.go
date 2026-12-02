package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// A text field given an empty value (the CLI's `task field gh:… Note ""`) is a clear, as
// shown ("消しました"), not an empty text sent.
func TestAttackGitHubFieldsEmptyText(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	ctx := context.Background()
	if _, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Note", Value: "x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Note", Value: ""}}); err != nil {
		return // refused: fine too
	}
	ops, _ := st.PendingGitHubOps(ctx)
	for _, op := range ops {
		if p, _ := outbox.PayloadOf[outbox.GitHubSetField](op); p.Field == "F_note" && p.Value != nil {
			t.Errorf("an empty text queued as %#v, shown as cleared", p.Value)
		}
	}
}
