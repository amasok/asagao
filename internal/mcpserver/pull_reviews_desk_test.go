package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// A local-only task's pull requests through MCP (Issue #263 段 2, design 4.4, 8 章 12):
// get_task gives them (as an Asana task's, without pr_field_mismatch), and
// get_pull_request_reviews takes the desk task and lists it among the pull request's tasks.
func TestDeskTaskPullRequests(t *testing.T) {
	ctx := context.Background()
	st := seedPull(t)
	g := newDeskTask(t, st, "手元")
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: g, Actor: "tui"}, testNow); err != nil {
		t.Fatal(err)
	}
	// GitHub not in use: none
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var raw map[string]any
	call(t, cs, "get_task", map[string]any{"gid": g}, &raw)
	if _, ok := raw["pull_requests"]; ok {
		t.Errorf("pull_requests while GitHub is not in use: %v", raw["pull_requests"])
	}

	st = reviewsSeed(t) // GitHub in use, PR_1 linked to prTask
	g = newDeskTask(t, st, "手元")
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: g, Actor: "mcp:claude", Agent: true}, testNow); err != nil {
		t.Fatal(err)
	}
	gh := &ghProvider{}
	cs = connect(t, &Server{app: wire.AgentUseCases(st), Remote: withGitHub(gh), Now: func() time.Time { return testNow }})
	var out GetTaskOutput
	res := call(t, cs, "get_task", map[string]any{"gid": g}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if out.Task == nil || out.Task.GID != g || len(out.PullRequests) != 1 {
		t.Fatalf("get_task %+v", out)
	}
	if p := out.PullRequests[0]; p.ID != "gh:PR_1" || p.Link != "manual" || p.Actor != "mcp:claude" || strings.ContainsAny(p.Title+p.Author, "\x1b\x07") {
		t.Errorf("pull request %+v", p)
	}
	raw = nil
	call(t, cs, "get_task", map[string]any{"gid": g}, &raw)
	if task, _ := raw["task"].(map[string]any); task == nil || task["pr_field_mismatch"] != nil {
		t.Errorf("pr_field_mismatch on a local-only task: %v", raw["task"])
	}

	var rv PullReviewsOutput
	res = call(t, cs, "get_pull_request_reviews", map[string]any{"task": g}, &rv)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if len(rv.PullRequests) != 1 || rv.PullRequests[0].ID != "gh:PR_1" {
		t.Fatalf("reviews of the desk task %+v", rv)
	}
	if tasks := rv.PullRequests[0].Tasks; !slices.Contains(tasks, g) || !slices.Contains(tasks, prTask) {
		t.Errorf("the pull request's tasks %v lack the desk task or the Asana one", tasks)
	}
	// a desk gid of another shape is refused, in words saying desk: is taken
	for _, bad := range []string{"desk:XYZ", "desk:" + strings.Repeat("a", 17), "local:0123456789abcdef"} {
		if msg := toolError(call(t, cs, "get_pull_request_reviews", map[string]any{"task": bad}, nil)); !strings.Contains(msg, "desk:") {
			t.Errorf("%s: %q", bad, msg)
		}
	}
	// unlinked: gone from both
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: g, Actor: "tui", Remove: true}, testNow); err != nil {
		t.Fatal(err)
	}
	out = GetTaskOutput{}
	call(t, cs, "get_task", map[string]any{"gid": g}, &out)
	if len(out.PullRequests) != 0 {
		t.Errorf("pull_requests after unlinking %+v", out.PullRequests)
	}
	call(t, cs, "get_pull_request_reviews", map[string]any{"pull_request": "gh:PR_1"}, &rv)
	if slices.Contains(rv.PullRequests[0].Tasks, g) {
		t.Errorf("the unlinked desk task among the tasks %v", rv.PullRequests[0].Tasks)
	}
}
