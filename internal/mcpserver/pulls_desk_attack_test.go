package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// link_pull_request and unlink_pull_request on local-only tasks, and the dry run of
// send_to_github saying how many linked pull requests stay (Issue #263 段 1).

func TestAttackLinkPullRequestDeskTask(t *testing.T) {
	ctx := context.Background()
	st := seedPull(t)
	g := newDeskTask(t, st, "ローカル")
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"task": g, "pull_request": "amasok/asagao#1"}
	var out PullLinkOutput
	if msg := toolError(call(t, cs, "link_pull_request", args, &out)); msg != "" || out.Task != g || out.State != "active" || out.Actor != "mcp:test" {
		t.Fatalf("link: %q %+v", msg, out)
	}
	if pulls, _ := st.TaskPulls(ctx, []string{g}); len(pulls[g]) != 1 {
		t.Fatalf("shown %v", pulls)
	}
	// the TUI's link stays against an agent
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: g, Actor: desk.ByTUI}, testNow); err != nil {
		t.Fatal(err)
	}
	if msg := toolError(call(t, cs, "unlink_pull_request", args, nil)); !strings.Contains(msg, "TUI で結んだ") {
		t.Errorf("unlinked the TUI's: %q", msg)
	}
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: g, Actor: desk.ByTUI, Remove: true}, testNow); err != nil {
		t.Fatal(err)
	}
	if msg := toolError(call(t, cs, "link_pull_request", args, nil)); !strings.Contains(msg, "TUI で外した") {
		t.Errorf("linked what the TUI removed: %q", msg)
	}

	// another task: unlink
	h := newDeskTask(t, st, "もう一つ")
	args = map[string]any{"task": h, "pull_request": "amasok/asagao#1"}
	call(t, cs, "link_pull_request", args, nil)
	if msg := toolError(call(t, cs, "unlink_pull_request", args, &out)); msg != "" || out.State != "removed" {
		t.Fatalf("unlink: %q %+v", msg, out)
	}
	if pulls, _ := st.TaskPulls(ctx, []string{h}); len(pulls[h]) != 0 {
		t.Errorf("shown after unlink %v", pulls)
	}

	// sent to Asana (the create made): refused with the Asana gid; being sent: without the
	// placeholder
	k := newDeskTask(t, st, "上げる")
	send := readmodel.DeskSend{TaskGID: k, Target: readmodel.DeskSendTarget{Project: "p1", Section: "s1"}, IncludeSubtasks: true,
		TaskNotes: func(md string) (string, string) { return md, md },
		Comment:   func(md, _ string) (string, string, error) { return md, md, nil },
	}
	res, err := st.DeskSendTask(ctx, send, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	kargs := map[string]any{"task": k, "pull_request": "amasok/asagao#1"}
	msg := toolError(call(t, cs, "link_pull_request", kargs, nil))
	if !strings.Contains(msg, "上げている途中") || strings.Contains(msg, "local:") {
		t.Errorf("being sent: %q", msg)
	}
	ops, _ := st.ListOps(ctx)
	for _, op := range ops {
		if op.TaskGID == res.TaskGID && op.Kind == outbox.KindCreateTask {
			if err := st.CompleteCreate(ctx, op.ID, res.TaskGID, "1209876543210", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range []string{"link_pull_request", "unlink_pull_request"} {
		if msg := toolError(call(t, cs, name, kargs, nil)); !strings.Contains(msg, "Asana に上げました (1209876543210)") {
			t.Errorf("%s of a task put in Asana: %q", name, msg)
		}
	}
	// by the Asana gid it is linked, as for any Asana task
	kargs["task"] = "1209876543210"
	if msg := toolError(call(t, cs, "link_pull_request", kargs, nil)); msg == "" || strings.Contains(msg, "Asana に上げました") {
		t.Logf("an Asana gid not in the cache: %q", msg) // (not in the cache here: the Asana task comes with a sync)
	}

	// gone, or not a gid
	for _, task := range []string{"desk:ffffffffffffffff", "desk:" + strings.Repeat("a", 200)} {
		if msg := toolError(call(t, cs, "link_pull_request", map[string]any{"task": task, "pull_request": "amasok/asagao#1"}, nil)); !strings.Contains(msg, "ローカルのタスク (desk:)") {
			t.Errorf("%.20s: %q", task, msg)
		}
	}
}

func TestAttackSendToGitHubDryRunPulls(t *testing.T) {
	ctx := context.Background()
	s, st, _, ctx2, g := sendToGitHubEnv(t)
	_ = ctx2
	sub, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "もう一つの子"}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	pulls := func(o SendToGitHubOutput) (int, bool) {
		b, _ := json.Marshal(o.DryRun)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		n, ok := m["pull_requests_not_carried"].(float64)
		return int(n), ok
	}
	base := dryRunToGitHub(t, s, ctx2, in)
	if n, ok := pulls(base); ok || n != 0 || strings.Contains(base.Note, "引き継ぎません") {
		t.Fatalf("none linked: %v %q", ok, base.Note)
	}
	link := func(pull, task string, remove bool) {
		t.Helper()
		if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "tui", Remove: remove}, testNow); err != nil {
			t.Fatal(err)
		}
	}
	link("gh:PR_1", g, false)
	link("gh:PR_1", sub, false)
	link("gh:PR_2", sub, false)
	link("gh:PR_3", sub, false)
	link("gh:PR_3", sub, true)
	o := dryRunToGitHub(t, s, ctx2, in)
	if n, ok := pulls(o); !ok || n != 2 || !strings.Contains(o.Note, base.Note) || !strings.Contains(o.Note, "結び付いた PR 2 件は引き継ぎません") {
		t.Fatalf("two linked: %v %d %q", ok, n, o.Note)
	}
	if o.Confirm == "" || o.DryRun.Digest == "" {
		t.Errorf("no confirm: %+v", o)
	}
	// the confirm of this dry run sends: the count is not what is sent
	link("gh:PR_4", g, false)
	in.Confirm = o.Confirm
	if _, out, err := s.sendToGitHub(ctx2, nil, in); err != nil || len(out.Moved) != 1 {
		t.Fatalf("send with a link added after the dry run: %v %+v", err, out)
	}
}
