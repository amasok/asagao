package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on task list --awaiting-reply (Issue #282, design 5.2).
func TestAwaitingAttackCLI(t *testing.T) {
	path := deskCLIEnv(t)
	var gids []string
	for _, n := range []string{"一つ目", "二つ目"} {
		out, _ := mustRun(t, "--json", "task", "create", n, "--local-only")
		gids = append(gids, decode[writeResult](t, out).TaskGID)
	}
	t.Setenv(desk.ActorEnv, "agent")
	for _, g := range gids {
		mustRun(t, "comment", "add", g, "聞く")
	}
	t.Setenv(desk.ActorEnv, "cli")
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	err = st.SetMeGID(context.Background(), "me")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	rows := func(args ...string) []readmodel.TaskSummary {
		t.Helper()
		out, _ := mustRun(t, append([]string{"--json", "task", "list", "--awaiting-reply"}, args...)...)
		return decode[[]readmodel.TaskSummary](t, out)
	}
	// With a login (me set) and no --where/--assignee: the local ones are still listed.
	if got := rows(); len(got) != 2 {
		t.Errorf("default = %+v", got)
	}
	// Asked for asana only: the local-only ones are not.
	if got := rows("--where", "asana"); len(got) != 0 {
		t.Errorf("--where asana = %+v", got)
	}
	if got := rows("--limit", "1"); len(got) != 1 || got[0].GID != gids[1] {
		t.Errorf("--limit 1 = %+v, want the newest (%s)", got, gids[1])
	}
	// --redact keeps who asked.
	out, _ := mustRun(t, "--json", "task", "list", "--awaiting-reply", "--redact")
	for _, x := range decode[[]readmodel.TaskSummary](t, out) {
		if x.AwaitingReplyBy != desk.ByCLIAgent {
			t.Errorf("redacted by = %q", x.AwaitingReplyBy)
		}
	}
	// A completed task is not listed even when asked for completed ones.
	mustRun(t, "task", "complete", gids[0])
	for _, x := range rows("--completed") {
		t.Errorf("completed listed: %+v", x)
	}
	if got := rows(); len(got) != 1 || got[0].GID != gids[1] {
		t.Errorf("after complete = %+v", got)
	}
	// Refusals leave nothing printed on stdout.
	stdout, _, err := runCLISplit(t, "task", "list", "--awaiting-reply", "--modified-within", "2")
	if err == nil || strings.TrimSpace(stdout) != "" {
		t.Errorf("modified-within: %v %q", err, stdout)
	}
}
