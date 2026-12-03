package cli

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// sendGitHubEnv is projectsEnvWith (amasok/1 writable, repos o/r) with a desk task, the CLI
// run as actor (ASAGAO_ACTOR, with no agent's variable).
func sendGitHubEnv(t *testing.T, actor string) (*fakegithub.Server, string) {
	t.Helper()
	projectsEnvWith(t, true)
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	t.Setenv(desk.ActorEnv, actor)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "--json", "task", "create", "手順を書く", "--local-only")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return f, decode[writeResult](t, out).TaskGID
}

// githubCreatesQueued are the creates of drafts and issues in the outbox.
func githubCreatesQueued(t *testing.T) []outbox.GitHubCreate {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubCreate
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft || op.Kind == outbox.KindGitHubCreateIssue {
			p, _ := outbox.PayloadOf[outbox.GitHubCreate](op)
			out = append(out, p)
		}
	}
	return out
}

// answerCreate makes fake GitHub answer the send of one draft (made as PVTI_new).
func answerCreate(f *fakegithub.Server) {
	f.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2026-12-02T11:00:00Z","cost":1}}`)
	f.Answer("CreateDraft", `{"addProjectV2DraftIssue":{"projectItem":{"id":"PVTI_new"}}}`)
}

// An agent's CLI sends to GitHub only after a --dry-run of the same send: without one, after
// one of other arguments, or with one used already, it is refused and nothing is queued.
func TestTaskSendGitHubAgentDryRunFirst(t *testing.T) {
	f, g := sendGitHubEnv(t, "agent")
	send := []string{"task", "send", g, "--github-project", "amasok/1"}
	if out, err := runPR(t, f, send...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
		t.Fatalf("without a dry run: %v\n%s", err, out)
	}
	out, err := runPR(t, f, append(send, "--status", "Todo", "--dry-run")...)
	if err != nil || !strings.Contains(out, "送るもの: 「手順を書く」→ ◇ amasok/1") || !strings.Contains(out, "Status: Todo") ||
		!strings.Contains(out, "cli:agent") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	// Another status than the dry run's: refused, and the dry run is used up.
	if out, err := runPR(t, f, append(send, "--status", "Done")...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
		t.Fatalf("other arguments: %v\n%s", err, out)
	}
	if out, err := runPR(t, f, append(send, "--status", "Todo")...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
		t.Fatalf("a dry run used up: %v\n%s", err, out)
	}
	if c := githubCreatesQueued(t); len(c) != 0 {
		t.Fatalf("queued %+v", c)
	}
	if out, err := runPR(t, f, append(send, "--dry-run")...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// A subtask was added since the dry run: refused.
	if out, err := runPR(t, f, "task", "create", "書き足した", "--parent", g); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runPR(t, f, send...); !errors.Is(err, usecase.ErrGitHubDryRunFirst) {
		t.Fatalf("changed after the dry run: %v\n%s", err, out)
	}
	if out, err := runPR(t, f, append(send, "--dry-run")...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	answerCreate(f)
	out, err = runPR(t, f, append([]string{"--json"}, send...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	res := decode[sendResult](t, out)
	if res.TaskGID != "gh:PVTI_new" || !res.Sent {
		t.Errorf("sent %+v", res)
	}
	var made int
	for _, q := range f.Queries() {
		if q.Operation == "CreateDraft" {
			made++
			if b, _ := q.Variables["b"].(string); !strings.Contains(b, "— asagao から `cli:agent` が作成") || !strings.Contains(b, "書き足した") {
				t.Errorf("body %q", b)
			}
		}
	}
	if made != 1 {
		t.Errorf("%d drafts made", made)
	}
}

// A person's CLI sends without a dry run; a dry run of a person's keeps nothing.
func TestTaskSendGitHubPerson(t *testing.T) {
	f, g := sendGitHubEnv(t, "cli")
	if out, err := runPR(t, f, "task", "send", g, "--github-project", "amasok/1", "--dry-run"); err != nil || strings.Contains(out, "が作成") {
		t.Fatalf("%v\n%s", err, out)
	}
	answerCreate(f)
	out, err := runPR(t, f, "task", "send", g, "--github-project", "amasok/1")
	if err != nil || !strings.Contains(out, "下書き として送りました: gh:PVTI_new") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, q := range f.Queries() {
		if b, _ := q.Variables["b"].(string); q.Operation == "CreateDraft" && strings.Contains(b, "が作成") {
			t.Errorf("a person's draft is signed: %q", b)
		}
	}
}

// The flags that do not go with --github-project are refused, before anything is asked.
func TestTaskSendGitHubFlags(t *testing.T) {
	f, g := sendGitHubEnv(t, "cli")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--with-comments"}, "コメントを送りません"},
		{[]string{"--no-subtasks"}, "チェックリスト"},
		{[]string{"--section", "x"}, "--section"},
		{[]string{"--project", "新居"}, "none of the others can be"},
		{[]string{"--my-tasks"}, "none of the others can be"},
		{[]string{"--issue-repo", "other/lib"}, "Issue を作れるのは"},
		{[]string{"--status", "Nope"}, "Nope"},
	} {
		out, err := runPR(t, f, append([]string{"task", "send", g, "--github-project", "amasok/1"}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error()+out, tc.want) {
			t.Errorf("%v: %v\n%s", tc.args, err, out)
		}
	}
	for _, args := range [][]string{{"--project", "新居", "--issue-repo", "o/r"}, {"--my-tasks", "--status", "Todo"}} {
		if out, err := runPR(t, f, append([]string{"task", "send", g}, args...)...); err == nil || !strings.Contains(err.Error(), "--github-project と一緒に") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if c := githubCreatesQueued(t); len(c) != 0 || len(f.Queries()) != 0 {
		t.Fatalf("queued %+v, asked %d", c, len(f.Queries()))
	}
}
