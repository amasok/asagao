package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

func githubCommentsQueued(t *testing.T, st *store.Store) []outbox.GitHubAddComment {
	t.Helper()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubAddComment
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubAddComment {
			p, err := outbox.PayloadOf[outbox.GitHubAddComment](op)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
	}
	return out
}

func githubCommentServer(t *testing.T) (*Server, *store.Store, *ghProvider, context.Context) {
	t.Helper()
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	return s, st, gh, context.WithValue(context.Background(), actorKey{}, "mcp:claude-code")
}

func dryRunGitHubComment(t *testing.T, s *Server, ctx context.Context, g, text string) WriteOutput {
	t.Helper()
	_, out, err := s.addComment(ctx, nil, AddCommentInput{GID: g, Text: text, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// add_comment on a GitHub item writes only with the confirm of a dry run of the same
// comment, once, also when the server does not require confirms; it is signed.
func TestAddCommentGitHubConfirm(t *testing.T) {
	s, st, gh, ctx := githubCommentServer(t)
	dry := dryRunGitHubComment(t, s, ctx, "gh:PVTI_1", "再現しました")
	p := dry.GitHubCommentDryRun
	if len(dry.Confirm) != confirmLen || p == nil || p.To != "amasok/asagao#142" || !strings.HasPrefix(p.Text, "再現しました\n") ||
		!strings.Contains(p.Text, "mcp:claude-code") || !strings.Contains(p.Notify, "@") || p.Digest == "" {
		t.Fatalf("dry run %+v %+v", dry, p)
	}
	if b, _ := json.Marshal(dry); strings.Contains(string(b), p.Digest) || strings.Contains(string(b), "asagao:send") {
		t.Errorf("shown: %s", b)
	}
	wrong, empty := strings.Repeat("a", confirmLen), ""
	for name, in := range map[string]AddCommentInput{
		"none":         {GID: "gh:PVTI_1", Text: "再現しました"},
		"empty":        {GID: "gh:PVTI_1", Text: "再現しました", Confirm: &empty},
		"wrong":        {GID: "gh:PVTI_1", Text: "再現しました", Confirm: &wrong},
		"another text": {GID: "gh:PVTI_1", Text: "別の本文", Confirm: &dry.Confirm},
		"another item": {GID: "gh:PVTI_4", Text: "再現しました", Confirm: &dry.Confirm},
	} {
		if _, _, err := s.addComment(ctx, nil, in); !errors.Is(err, errGitHubCommentConfirm) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := s.addComment(ctx, nil, AddCommentInput{GID: "gh:PVTI_1", Text: "再現しました", DryRun: true, Confirm: &dry.Confirm}); !errors.Is(err, errDryRunConfirm) {
		t.Errorf("both: %v", err)
	}
	if n := len(githubCommentsQueued(t, st)); n != 0 || gh.pushes != 0 {
		t.Fatalf("queued %d, pushes %d", n, gh.pushes)
	}
	in := AddCommentInput{GID: "gh:PVTI_1", Text: "再現しました", Confirm: &dry.Confirm}
	if _, _, err := s.addComment(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	q := githubCommentsQueued(t, st)
	if len(q) != 1 || q[0].By != "mcp:claude-code" || gh.pushes != 1 {
		t.Fatalf("queued %+v, pushes %d", q, gh.pushes)
	}
	if _, _, err := s.addComment(ctx, nil, in); !errors.Is(err, errGitHubCommentConfirm) {
		t.Errorf("used again: %v", err)
	}
	// 10 minutes later the confirm is gone.
	dry = dryRunGitHubComment(t, s, ctx, "gh:PVTI_1", "もう 1 件")
	s.Now = func() time.Time { return testNow.Add(app.GitHubDryRunTTL + time.Second) }
	if _, _, err := s.addComment(ctx, nil, AddCommentInput{GID: "gh:PVTI_1", Text: "もう 1 件", Confirm: &dry.Confirm}); !errors.Is(err, errGitHubCommentConfirm) {
		t.Errorf("too late: %v", err)
	}
}

// A repository out of [github] repos, a draft, a project's id and an item of a project out
// of the settings are refused already in the dry run; editing, deleting and batches stay
// closed to GitHub.
func TestAddCommentGitHubRefused(t *testing.T) {
	s, st, _, ctx := githubCommentServer(t)
	for _, g := range []string{"gh:PVTI_2", "gh:PVTI_3", "gh:PVTI_9", "gh:PVT_1", "gh:I_1", "gh:PVTI_\x1b[31m"} {
		if _, _, err := s.addComment(ctx, nil, AddCommentInput{GID: g, Text: "x", DryRun: true}); err == nil {
			t.Errorf("%q: %v", g, err)
		}
	}
	cs := connect(t, s)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_comment", map[string]any{"gid": "gh:PVTI_1", "text": "x"}},
		{"delete_comment", map[string]any{"gid": "gh:PVTI_1"}},
		{"write_batch", map[string]any{"reason": "r", "writes": []any{map[string]any{"tool": "add_comment", "arguments": map[string]any{"gid": "gh:PVTI_1", "text": "x"}}}}},
	} {
		if msg := toolError(call(t, cs, c.tool, c.args, nil)); msg == "" {
			t.Errorf("%s was not refused", c.tool)
		}
	}
	if n := len(githubCommentsQueued(t, st)); n != 0 {
		t.Errorf("queued %d", n)
	}
}

// The hook of the local-only writes never allows a comment on GitHub (its dry run writes
// nothing).
func TestHookNeverAllowsGitHubComment(t *testing.T) {
	for _, in := range []map[string]any{
		{"gid": "gh:PVTI_1", "text": "x"},
		{"gid": "gh:PVTI_1", "text": "x", "confirm": "abc"},
		{"gid": "gh:PVTI_1", "text": "x", "dry_run": true, "confirm": "abc"},
		{"gid": "gh:PVTI_1", "text": "x", "local_only": true},
	} {
		if AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__add_comment", in) {
			t.Errorf("allowed %v", in)
		}
	}
}

// At most githubCommentsPerHour comments an hour, apart from the other writes to GitHub; a
// refused one keeps its confirm and counts nothing. A re-send counts too.
func TestAddCommentGitHubPerHour(t *testing.T) {
	s, st, _, ctx := githubCommentServer(t)
	write := func(text string) error {
		dry := dryRunGitHubComment(t, s, ctx, "gh:PVTI_1", text)
		_, _, err := s.addComment(ctx, nil, AddCommentInput{GID: "gh:PVTI_1", Text: text, Confirm: &dry.Confirm})
		return err
	}
	for i := range githubCommentsPerHour {
		if err := write(fmt.Sprintf("comment %d", i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := write("one more"); err == nil || !strings.Contains(err.Error(), "10") {
		t.Errorf("over the hour: %v", err)
	}
	if n := len(githubCommentsQueued(t, st)); n != githubCommentsPerHour {
		t.Errorf("queued %d", n)
	}
	ops, _ := st.PendingGitHubOps(ctx)
	if _, err := s.takeGitHubResend(ctx, ops[0].ID, app.Retry); err == nil {
		t.Error("a re-send was let through")
	}
	if !s.githubSends.take(testNow, 1) {
		t.Error("comments counted as sends")
	}
	s.Now = func() time.Time { return testNow.Add(time.Hour + time.Second) }
	if err := write("an hour later"); err != nil {
		t.Error(err)
	}
}
