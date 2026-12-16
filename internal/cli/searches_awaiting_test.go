package cli

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// searches run marks the rows awaiting the user's reply, as task list does (Issue #282).
func TestSearchesRunMarksAwaitingReply(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv(desk.ActorEnv, "agent")
	mustRun(t, "local", "comment", "t1", "どのソファにしますか？")
	t.Setenv(desk.ActorEnv, "cli")
	mustRun(t, "searches", "save", "ソファ", "--query", "ソファ", "--assignee", "any")
	out, _ := mustRun(t, "--json", "searches", "run", "ソファ")
	ts := decode[[]readmodel.TaskSummary](t, out)
	found := false
	for _, x := range ts {
		if x.GID == "t1" {
			found = true
			if !x.AwaitingReply || x.AwaitingReplyBy != desk.ByCLIAgent || x.AwaitingReplyAt == "" {
				t.Errorf("searches run: t1 = %+v", x)
			}
		} else if x.AwaitingReply {
			t.Errorf("searches run: %s marked", x.Name)
		}
	}
	if !found {
		t.Fatalf("searches run = %s", out)
	}
}
