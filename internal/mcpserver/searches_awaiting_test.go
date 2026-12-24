package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// run_saved_search marks the rows awaiting the user's reply, as list_tasks does (Issue #282).
func TestRunSavedSearchMarksAwaitingReply(t *testing.T) {
	st := seedNumeric(t)
	if _, err := st.DeskAddComment(context.Background(), "1002", "どちらの住所にしますか？", desk.ByMCPClient("claude-code"), testNow); err != nil {
		t.Fatal(err)
	}
	f := searchFile(t, readmodel.SavedSearch{Name: "住民票", Query: "住民票"})
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Searches: f})
	var out RunSavedSearchOutput
	mustCall(t, cs, "run_saved_search", map[string]any{"name": "住民票"}, &out)
	if len(out.Tasks) != 1 || out.Tasks[0].GID != "1002" || !out.Tasks[0].AwaitingReply ||
		out.Tasks[0].AwaitingReplyBy != "mcp:claude-code" || out.Tasks[0].AwaitingReplyAt == "" {
		t.Fatalf("run_saved_search = %+v", out.Tasks)
	}
	// list_tasks with include_subtasks (the rows with their subtasks) marks them too.
	var tree TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "p1", "include_subtasks": true}, &tree)
	marked := 0
	for _, x := range tree.Tasks {
		if x.AwaitingReply != (x.GID == "1002") {
			t.Errorf("include_subtasks: %s awaiting_reply %v", x.GID, x.AwaitingReply)
		}
		if x.AwaitingReply {
			marked++
		}
	}
	if marked != 1 {
		t.Errorf("include_subtasks = %+v", tree.Tasks)
	}
}
