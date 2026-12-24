package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

const prTask = "1204567890123456"

// seedPull is seed with an Asana task prTask and pull request amasok/asagao#1 (gh:PR_1)
// in GitHub's cache.
func seedPull(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seed(t)
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: prTask, Name: "決済", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1, State: "open", UpdatedAt: testNow},
		Refs: []readmodel.PullRef{{TaskGID: "1999999999999999"}}}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}}, testNow); err != nil {
		t.Fatal(err)
	}
	return st
}

// link_pull_request links a pull request in the cache as the MCP client, without GitHub;
// unlink_pull_request removes it; a link the TUI made stays.
func TestLinkPullRequestTools(t *testing.T) {
	ctx := context.Background()
	st := seedPull(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var out PullLinkOutput
	res := call(t, cs, "link_pull_request", map[string]any{"task": prTask, "pull_request": "https://github.com/amasok/asagao/pull/1"}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatalf("link: %s", msg)
	}
	if out.Pull.ID != "gh:PR_1" || out.Pull.Repo != "amasok/asagao" || out.Pull.Number != 1 || out.Pull.URL != "https://github.com/amasok/asagao/pull/1" ||
		!out.Pull.External || out.Actor != "mcp:test" || out.State != "active" || out.Link != "manual" {
		t.Errorf("out = %+v", out)
	}
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_1"); len(got) != 1 || got[0] != prTask {
		t.Errorf("linked = %v", got)
	}
	res = call(t, cs, "unlink_pull_request", map[string]any{"task": prTask, "pull_request": "gh:PR_1"}, &out)
	if msg := toolError(res); msg != "" || out.State != "removed" {
		t.Fatalf("unlink: %s %+v", msg, out)
	}
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_1"); len(got) != 0 {
		t.Errorf("still linked: %v", got)
	}

	if err := st.LinkManual(ctx, "gh:PR_1", prTask, "tui", testNow); err != nil {
		t.Fatal(err)
	}
	res = call(t, cs, "unlink_pull_request", map[string]any{"task": prTask, "pull_request": "amasok/asagao#1"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "TUI で結んだ") {
		t.Errorf("unlinked the TUI's link: %q", msg)
	}
	// Not in the cache, and the server has no GitHub: nothing is written.
	res = call(t, cs, "link_pull_request", map[string]any{"task": prTask, "pull_request": "amasok/asagao#2"}, nil)
	if msg := toolError(res); msg == "" {
		t.Error("linked a pull request not in the cache without GitHub")
	}
	if id, err := st.GitHubPullOf(ctx, readmodel.PullSpec{Repo: "amasok/asagao", Number: 2}); err == nil {
		t.Errorf("kept %s", id)
	}
}

// The two tools are called at most linkCallsPerHour times an hour, together; failed calls
// count too.
func TestLinkPullRequestCallsPerHour(t *testing.T) {
	st := seedPull(t)
	s := &Server{app: wire.AgentUseCases(st)}
	cs := connect(t, s)
	now := testNow
	s.Now = func() time.Time { return now }
	for i := range linkCallsPerHour {
		name := "link_pull_request"
		if i%2 == 1 {
			name = "unlink_pull_request"
		}
		res := call(t, cs, name, map[string]any{"task": prTask, "pull_request": "not a pull request"}, nil)
		if msg := toolError(res); strings.Contains(msg, "回数") {
			t.Fatalf("call %d refused: %s", i+1, msg)
		}
	}
	res := call(t, cs, "link_pull_request", map[string]any{"task": prTask, "pull_request": "amasok/asagao#1"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "1 時間に結べる回数を超えました") {
		t.Errorf("call 61: %q", msg)
	}
	if got, _ := st.GitHubLinkedTasks(context.Background(), "gh:PR_1"); len(got) != 0 {
		t.Errorf("call 61 linked: %v", got)
	}
	now = now.Add(time.Hour)
	res = call(t, cs, "link_pull_request", map[string]any{"task": prTask, "pull_request": "amasok/asagao#1"}, nil)
	if msg := toolError(res); msg != "" {
		t.Errorf("an hour later: %q", msg)
	}
}

func TestCallWindow(t *testing.T) {
	var w callWindow
	t0 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for i := range 3 {
		if !w.take(t0.Add(time.Duration(i)*time.Minute), 3) {
			t.Fatalf("call %d", i)
		}
	}
	if w.take(t0.Add(59*time.Minute), 3) {
		t.Error("a fourth within the hour")
	}
	if !w.take(t0.Add(time.Hour), 3) || w.take(t0.Add(time.Hour), 3) {
		t.Error("the first went out of the window: one more, not two")
	}
}
