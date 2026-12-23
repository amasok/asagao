package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// commentGitHubEnv is projectsEnv with [github] repos amasok/asagao, the CLI run as actor.
func commentGitHubEnv(t *testing.T, actor string) *fakegithub.Server {
	t.Helper()
	projectsEnvWith(t, true)
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	t.Setenv(desk.ActorEnv, actor)
	return fakegithub.New(t)
}

// setRepos makes repo the one of [github] repos, with more settings after it.
func setRepos(t *testing.T, repo, more string) {
	t.Helper()
	cfg := "[auth]\ntoken_store = \"file\"\n[github]\nrepos = [\"" + repo + "\"]\nprojects = [\"amasok/1\"]\n" + more
	if err := os.WriteFile(config.FilePath(), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func githubCommentsQueued(t *testing.T) []outbox.GitHubAddComment {
	t.Helper()
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubAddComment
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubAddComment {
			p, _ := outbox.PayloadOf[outbox.GitHubAddComment](op)
			out = append(out, p)
		}
	}
	return out
}

// comment add on a GitHub item writes only after a --dry-run of the same comment, whoever
// runs it: the dry run shows where it goes, the text whole and who sees it, and an agent's
// comment is signed.
func TestCommentAddGitHub(t *testing.T) {
	for _, actor := range []string{"", "agent"} {
		t.Run("actor "+actor, func(t *testing.T) {
			f := commentGitHubEnv(t, actor)
			setRepos(t, "amasok/asagao", "")
			add := []string{"comment", "add", "gh:PVTI_1", "再現しました\n\n手順は 3 つです"}
			if out, err := runPR(t, f, add...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
				t.Fatalf("without a dry run: %v\n%s", err, out)
			}
			out, err := runPR(t, f, append(add, "--dry-run")...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, want := range []string{"amasok/asagao#142", "再現しました", "手順は 3 つです", "@"} {
				if !strings.Contains(out, want) {
					t.Errorf("the dry run lacks %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "cli:agent") != (actor == "agent") || strings.Contains(out, "asagao:send") {
				t.Errorf("dry run:\n%s", out)
			}
			if len(f.Queries()) != 0 || len(githubCommentsQueued(t)) != 0 {
				t.Fatal("the dry run wrote")
			}
			if out, err := runPR(t, f, "comment", "add", "gh:PVTI_1", "別の本文"); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
				t.Fatalf("another text: %v\n%s", err, out)
			}
			if out, err := runPR(t, f, append(add, "--dry-run", "--json")...); err != nil || !strings.Contains(out, `"github_comment"`) {
				t.Fatalf("%v\n%s", err, out)
			}
			f.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2026-12-02T11:00:00Z","cost":1}}`)
			f.Answer("AddComment", `{"addComment":{"commentEdge":{"node":{"id":"IC_1"}}}}`)
			if out, err := runPR(t, f, add...); err != nil || !strings.Contains(out, "amasok/asagao#142") {
				t.Fatalf("%v\n%s", err, out)
			}
			sent := 0
			for _, q := range f.Queries() {
				if q.Operation == "AddComment" {
					sent++
				}
			}
			if sent != 1 || len(githubCommentsQueued(t)) != 0 {
				t.Errorf("sent %d times, %d queued", sent, len(githubCommentsQueued(t)))
			}
			if out, err := runPR(t, f, add...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
				t.Errorf("twice: %v\n%s", err, out)
			}
		})
	}
}

// Out of [github] repos, with --confirm, or as an edit or a delete: refused.
func TestCommentGitHubRefused(t *testing.T) {
	f := commentGitHubEnv(t, "")
	for _, args := range [][]string{
		{"comment", "add", "gh:PVTI_1", "x", "--dry-run"}, // repos is o/r
		{"comment", "add", "gh:PVTI_2", "x", "--dry-run"},
		{"comment", "add", "gh:PVTI_1", "x", "--confirm", "abc"},
		{"comment", "edit", "gh:PVTI_1", "x"},
		{"comment", "delete", "gh:PVTI_1"},
	} {
		if out, err := runPR(t, f, args...); err == nil {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	if n := len(githubCommentsQueued(t)); n != 0 {
		t.Errorf("queued %d", n)
	}
}

// With [write] approval = "required", an agent's comment waits for the user and is not sent.
func TestCommentAddGitHubAwaitsApproval(t *testing.T) {
	f := commentGitHubEnv(t, "agent")
	setRepos(t, "amasok/asagao", reqCfg)
	add := []string{"comment", "add", "gh:PVTI_1", "再現しました"}
	if out, err := runPR(t, f, append(add, "--dry-run")...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := runPR(t, f, append(add, "--json")...)
	if err != nil || !strings.Contains(out, "awaiting_approval") {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub was asked %+v", f.Queries())
	}
}
