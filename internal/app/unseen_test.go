package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// A comment with characters that have no width is the same in the dry run, in what its
// confirmation is of, and in the entry sent.
func TestGitHubCommentWithoutWidthIsWhatIsSent(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	c := comments(desk.ByCLI)
	const text = "\ufeff貼り\u200b付けた\u2060文\u200d\n二行目\ufeff"
	p, err := c.Plan(ctx, "gh:PVTI_1", text)
	if err != nil {
		t.Fatal(err)
	}
	if p.Text != "貼り付けた文\n二行目" {
		t.Errorf("plan = %q", p.Text)
	}
	if _, err := c.Add(ctx, "gh:PVTI_1", text, func(d string) error {
		if d != p.Digest {
			t.Errorf("digest %s, the plan's %s", d, p.Digest)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	q := ghCommentsQueued(t, st)
	if last := q[len(q)-1]; last.Body != p.Text+"\n\n"+outbox.GitHubMarker(last.Marker) {
		t.Errorf("queued %q", last.Body)
	}
}

// A field's text is queued as it is said to be; one of nothing seen clears the field.
func TestGitHubFieldTextWithoutWidth(t *testing.T) {
	ctx := context.Background()
	st, g := ghFieldsEnv(t, false)
	q, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Note", Value: "\ufeff見積\u200bもり "}})
	if err != nil || len(q) != 1 || q[0].Value != "見積もり" {
		t.Fatalf("%+v, %v", q, err)
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil || len(ops) != 1 || ops[0].Payload["value"] != "見積もり" {
		t.Fatalf("%+v, %v", ops, err)
	}
	if q, err = g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Note", Value: "\u200b"}}); err != nil || q[0].Value != "" {
		t.Errorf("nothing seen: %+v, %v", q, err)
	}
	if _, err = g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Note", Value: "a\u200b\u202eb"}}); err == nil {
		t.Error("a direction is taken")
	}
}
