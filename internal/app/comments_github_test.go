package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// ghCommentsEnv is ghFieldsEnv with a pull request of a repository out of [github] repos
// (PVTI_2, other/lib#7) and a draft (PVTI_3); its use cases are made by who writes.
func ghCommentsEnv(t *testing.T, now *time.Time) (*store.Store, func(by string) *app.GitHubComments) {
	t.Helper()
	st, _ := ghFieldsEnv(t, false)
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", Number: 1, Title: "p", CanUpdate: true}
	items := []ghmodel.ProjectItem{
		{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 1, Title: "item one"},
		{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_7", Repo: "other/lib", Number: 7, Title: "a pull request"},
		{ID: "PVTI_3", Type: ghmodel.ItemDraft, ContentID: "DI_3", Title: "a draft"},
	}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p2", PassMark: "m2", NewPass: true, Complete: true}
	for i, it := range items {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
	}
	if _, err := st.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, ghNow); err != nil {
		t.Fatal(err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"Amasok/Asagao"}, nil))
	return st, func(by string) *app.GitHubComments {
		return uc.GitHubComments(func() time.Time { return *now }, by)
	}
}

func ghCommentsQueued(t *testing.T, st *store.Store) []outbox.GitHubAddComment {
	t.Helper()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubAddComment
	for _, op := range ops {
		p, err := outbox.PayloadOf[outbox.GitHubAddComment](op)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// Who may comment where: the user in the TUI on any issue or pull request of the projects,
// the others only in the repositories of [github] repos; nobody on a draft or on what is
// not cached.
func TestGitHubCommentWhere(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	yes := func(string) error { return nil }
	for _, by := range []string{desk.ByTUI, desk.ByCLI, desk.ByCLIAgent, "mcp:claude-code"} {
		c := comments(by)
		for item, refused := range map[string]bool{
			"gh:PVTI_1": false, "gh:PVTI_2": by != desk.ByTUI, "gh:PVTI_3": true, "gh:PVTI_none": true,
			"gh:PR_7": true, "gh:I_1": true, "gh:PVT_1": true, "123": true, "": true, "desk:x": true,
		} {
			before := len(ghCommentsQueued(t, st))
			_, planErr := c.Plan(ctx, item, "x")
			_, addErr := c.Add(ctx, item, "x", yes)
			if (planErr != nil) != refused || (addErr != nil) != refused {
				t.Errorf("%s on %q: plan %v, add %v", by, item, planErr, addErr)
			}
			if n := len(ghCommentsQueued(t, st)) - before; (n == 0) != refused {
				t.Errorf("%s on %q queued %d", by, item, n)
			}
		}
		if _, err := c.Plan(ctx, "gh:PVTI_2", "x"); by != desk.ByTUI && !errors.Is(err, app.ErrGitHubRepoNotWatched) {
			t.Errorf("%s out of repos: %v", by, err)
		}
	}
}

// The plan is the text whole, as it is sent: an agent's is signed, the user's is not; the
// marker and the digest are not of it.
func TestGitHubCommentPlanIsWhatIsSent(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	long := "一行目\n\n" + strings.Repeat("長い本文 ", 500) + "\n最後の行"
	for by, signed := range map[string]bool{desk.ByTUI: false, desk.ByCLI: false, desk.ByCLIAgent: true, "mcp:claude-code": true} {
		c := comments(by)
		p, err := c.Plan(ctx, "gh:PVTI_1", long)
		if err != nil {
			t.Fatal(err)
		}
		if p.To != "amasok/asagao#1" || p.Type != ghmodel.ItemIssue || !strings.Contains(p.Text, "最後の行") ||
			strings.Contains(p.Text, by) != signed || strings.Contains(p.Text, "asagao:send") {
			t.Errorf("%s: plan %+v", by, p)
		}
		if b, _ := json.Marshal(p); strings.Contains(string(b), p.Digest) {
			t.Errorf("the digest is shown: %s", b)
		}
		if _, err := c.Add(ctx, "gh:PVTI_1", long, func(d string) error {
			if d != p.Digest {
				t.Errorf("%s: digest %s, the plan's %s", by, d, p.Digest)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		q := ghCommentsQueued(t, st)
		last := q[len(q)-1]
		if outbox.GitHubEditableBody(last.Body, last.Marker) != p.Text || last.By != by {
			t.Errorf("%s: queued %+v", by, last)
		}
	}
}

// Every writer but the TUI needs a dry run; one lasts 10 minutes, is good for one comment,
// and only for the item, the text and the writer it was of.
func TestGitHubCommentDryRunFirst(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	for _, by := range []string{desk.ByCLI, desk.ByCLIAgent, "mcp:x"} {
		if _, err := comments(by).Add(ctx, "gh:PVTI_1", "x", nil); !errors.Is(err, app.ErrGitHubDryRunFirst) {
			t.Errorf("%s without one: %v", by, err)
		}
	}
	c := comments(desk.ByCLIAgent)
	remember := func() {
		t.Helper()
		p, err := c.Plan(ctx, "gh:PVTI_1", "x")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.RememberDryRun(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	write := func(c *app.GitHubComments, item, text string) error {
		confirm, err := c.TakeDryRun(ctx, item)
		if err != nil {
			return err
		}
		_, err = c.Add(ctx, item, text, confirm)
		return err
	}
	refused := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, app.ErrGitHubDryRunFirst) {
			t.Errorf("%s: %v", name, err)
		}
	}
	refused("none", write(c, "gh:PVTI_1", "x"))
	remember()
	refused("another text", write(c, "gh:PVTI_1", "y"))
	refused("used by the refused one", write(c, "gh:PVTI_1", "x"))
	remember()
	refused("another writer", write(comments(desk.ByCLI), "gh:PVTI_1", "x"))
	remember()
	now = now.Add(app.GitHubDryRunTTL + time.Second)
	refused("too late", write(c, "gh:PVTI_1", "x"))
	if n := len(ghCommentsQueued(t, st)); n != 0 {
		t.Fatalf("queued %d", n)
	}
	remember()
	if err := write(c, "gh:PVTI_1", "x"); err != nil {
		t.Fatal(err)
	}
	refused("twice", write(c, "gh:PVTI_1", "x"))
	if n := len(ghCommentsQueued(t, st)); n != 1 {
		t.Errorf("queued %d", n)
	}
}

// An agent's text that would hide its signature on GitHub is refused, dry run and all; the
// user's own has none to hide.
func TestGitHubCommentSignatureShown(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	yes := func(string) error { return nil }
	for _, text := range []string{"LGTM\n\n<!--", "<details><summary>x</summary>", "```\nx", "x\n\n</div\ttitle=\"", "x\n\n<source title=\""} {
		for _, by := range []string{desk.ByCLIAgent, "mcp:claude"} {
			if _, err := comments(by).Plan(ctx, "gh:PVTI_1", text); !errors.Is(err, app.ErrGitHubSignHidden) {
				t.Errorf("%s: plan of %q: %v", by, text, err)
			}
			if _, err := comments(by).Add(ctx, "gh:PVTI_1", text, yes); !errors.Is(err, app.ErrGitHubSignHidden) {
				t.Errorf("%s: %q: %v", by, text, err)
			}
		}
	}
	if n := len(ghCommentsQueued(t, st)); n != 0 {
		t.Fatalf("queued %d", n)
	}
	if _, err := comments(desk.ByTUI).Add(ctx, "gh:PVTI_1", "```\nx", nil); err != nil {
		t.Error(err)
	}
}

// A comment that would go elsewhere than the writer was shown is refused; a code block's
// indent is part of what a dry run showed.
func TestGitHubCommentAsShown(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	c := comments(desk.ByTUI)
	c.To = "amasok/asagao#2"
	if _, err := c.Add(ctx, "gh:PVTI_1", "x", nil); err == nil || !strings.Contains(err.Error(), "amasok/asagao#1") {
		t.Errorf("moved: %v", err)
	}
	if n := len(ghCommentsQueued(t, st)); n != 0 {
		t.Errorf("queued %d", n)
	}
	a, err := c.Plan(ctx, "gh:PVTI_1", "    @bob hi")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Plan(ctx, "gh:PVTI_1", "@bob hi")
	if err != nil || a.Text == b.Text || a.Digest == b.Digest {
		t.Errorf("%q and %q look the same (%v)", a.Text, b.Text, err)
	}
}

// A comment sent, read back from GitHub, is shown without its marker.
func TestGitHubCommentReadBackWithoutMarker(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, _ := ghCommentsEnv(t, &now)
	mark := outbox.GitHubMarker(strings.Repeat("a", 22))
	if err := st.SaveGitHubItemDetails(ctx, 0, "PVTI_1", ghmodel.ItemDetails{Body: "本文\n\n" + mark, CommentsTotal: 2, Comments: []ghmodel.Comment{
		{Author: "me", Body: "送ったもの\n\n" + mark + "\n"}, {Author: "bob", Body: mark + " の話"}}}, ghNow); err != nil {
		t.Fatal(err)
	}
	it, err := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil)).Query().GitHubItem(ctx, "gh:PVTI_1")
	if err != nil || it.GitHub.GitHubItemDetails == nil {
		t.Fatalf("%+v %v", it, err)
	}
	d := it.GitHub.GitHubItemDetails
	if d.Body != "本文" || len(d.Comments) != 2 || d.Comments[0].Body != "送ったもの" || d.Comments[1].Body != mark+" の話" {
		t.Errorf("body %q, comments %+v", d.Body, d.Comments)
	}
}

// What cannot be a comment is refused before anything is queued; the lists of the outbox
// show a queued one without its marker.
func TestGitHubCommentTextAndList(t *testing.T) {
	ctx := context.Background()
	now := ghNow
	st, comments := ghCommentsEnv(t, &now)
	c := comments(desk.ByTUI)
	for name, text := range map[string]string{"empty": "", "blank": " \n ", "control": "a\x1b[31mb", "bidi": "a\u202eb",
		"too long": strings.Repeat("x", 70000)} {
		if _, err := c.Add(ctx, "gh:PVTI_1", text, nil); err == nil {
			t.Errorf("%s was queued", name)
		}
	}
	if _, err := c.Add(ctx, "gh:PVTI_1", "見えるコメント", nil); err != nil {
		t.Fatal(err)
	}
	q := wire.UseCases(st).Query()
	ops, err := q.ListOps(ctx)
	if err != nil || len(ops) != 1 {
		t.Fatalf("%+v %v", ops, err)
	}
	if b, _ := json.Marshal(ops); strings.Contains(string(b), "asagao:send") || strings.Contains(string(b), "marker") || !strings.Contains(string(b), "見えるコメント") {
		t.Errorf("listed %s", b)
	}
	if real := ghCommentsQueued(t, st); real[0].Marker == "" || !strings.Contains(real[0].Body, "asagao:send") {
		t.Errorf("the entry lost its marker: %+v", real)
	}

	// what the list shows is resolved as shown, though the marker is not in it
	if err := st.MarkGitHubOpFailed(ctx, ops[0].ID, "no"); err != nil {
		t.Fatal(err)
	}
	if ops, err = q.ListOps(ctx); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.RetryShown(ctx, ops[0]); changed || err != nil {
		t.Fatalf("retry: changed %v, %v", changed, err)
	}
	if ops, err = q.ListOps(ctx); err != nil {
		t.Fatal(err)
	}
	other := ops[0]
	other.Payload = map[string]any{"body": "別の本文"}
	if _, changed, err := st.CancelOp(ctx, other.ID, &other); !changed || err != nil {
		t.Errorf("another text: changed %v, %v", changed, err)
	}
	if _, changed, err := st.CancelOp(ctx, ops[0].ID, &ops[0]); changed || err != nil || len(ghCommentsQueued(t, st)) != 0 {
		t.Errorf("discard: changed %v, %v", changed, err)
	}
}
