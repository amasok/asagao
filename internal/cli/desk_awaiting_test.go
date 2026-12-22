package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #282 (design 5): task list --awaiting-reply, and awaiting_reply in the rows and in
// task show --json.
func TestTaskListAwaitingReply(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "返事待ち", "--local-only")
	asked := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "静か", "--local-only")
	quiet := decode[writeResult](t, out).TaskGID
	t.Setenv(desk.ActorEnv, "agent")
	mustRun(t, "comment", "add", asked, "どちらにしますか？")
	t.Setenv(desk.ActorEnv, "cli")

	// Without a login (no me): no default assignee, Asana's and the local-only tasks.
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	err = st.SetMeGID(context.Background(), "")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	list, _ := mustRun(t, "--json", "task", "list", "--awaiting-reply")
	ts := decode[[]readmodel.TaskSummary](t, list)
	if len(ts) != 1 || ts[0].GID != asked || !ts[0].AwaitingReply || ts[0].AwaitingReplyBy != desk.ByCLIAgent || ts[0].AwaitingReplyAt == "" {
		t.Fatalf("--awaiting-reply = %+v", ts)
	}
	if text, _ := mustRun(t, "task", "list", "--awaiting-reply", "--where", "local"); !strings.Contains(text, "返事待ち") {
		t.Errorf("--where local = %q", text)
	}
	local, _ := mustRun(t, "--json", "task", "list", "--where", "local")
	for _, x := range decode[[]readmodel.TaskSummary](t, local) {
		if (x.GID == asked) != x.AwaitingReply {
			t.Errorf("%s: awaiting_reply %v", x.Name, x.AwaitingReply)
		}
	}
	if !strings.Contains(local, `"awaiting_reply": true`) || strings.Count(local, `"awaiting_reply"`) != 1 {
		t.Errorf("the rows = %s", local)
	}
	show, _ := mustRun(t, "--json", "task", "show", asked)
	if d := decode[readmodel.TaskDetail](t, show); !d.AwaitingReply || d.AwaitingReplyBy != desk.ByCLIAgent {
		t.Errorf("task show = %+v", d.TaskSummary)
	}
	show, _ = mustRun(t, "--json", "task", "show", quiet)
	if strings.Contains(show, "awaiting_reply") {
		t.Errorf("task show of a quiet task = %s", show)
	}

	// "No reply needed", said in the TUI: no longer awaiting, until the agent writes again.
	st, err = openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	aw, err := st.DeskAwaitingReplies(context.Background())
	if err != nil || len(aw) != 1 {
		t.Fatal(aw, err)
	}
	_, changed, err := st.DeskWaiveReply(context.Background(), aw[0], true, desk.ByTUI, time.Now())
	st.Close()
	if err != nil || changed {
		t.Fatal(changed, err)
	}
	if list, _ := mustRun(t, "--json", "task", "list", "--awaiting-reply"); len(decode[[]readmodel.TaskSummary](t, list)) != 0 {
		t.Errorf("after no reply needed = %s", list)
	}
	if show, _ := mustRun(t, "--json", "task", "show", asked); strings.Contains(show, `"awaiting_reply"`) {
		t.Errorf("task show after no reply needed = %s", show)
	}
	t.Setenv(desk.ActorEnv, "agent")
	mustRun(t, "comment", "add", asked, "やはり、どちらにしますか？")
	t.Setenv(desk.ActorEnv, "cli")
	if list, _ := mustRun(t, "--json", "task", "list", "--awaiting-reply"); len(decode[[]readmodel.TaskSummary](t, list)) != 1 {
		t.Errorf("after the agent wrote again = %s", list)
	}

	// The user replies: no longer awaiting.
	mustRun(t, "comment", "add", asked, "A で")
	if list, _ := mustRun(t, "--json", "task", "list", "--awaiting-reply"); len(decode[[]readmodel.TaskSummary](t, list)) != 0 {
		t.Errorf("after the reply = %s", list)
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--group-by", "section", "--project", "x"}, "--group-by"},
		{[]string{"--include-subtasks"}, "--include-subtasks"},
		{[]string{"--view", "x", "--project", "x"}, "--view"},
		{[]string{"--modified-within", "3"}, "--modified-within"},
		{[]string{"--where", "github"}, "ローカルの会話"},
	} {
		_, stderr, err := runCLISplit(t, append([]string{"task", "list", "--awaiting-reply"}, c.args...)...)
		if err == nil || !strings.Contains(err.Error()+stderr, c.want) {
			t.Errorf("%v: %v %q, want %q", c.args, err, stderr, c.want)
		}
	}
}
