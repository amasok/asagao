package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// update_task on a GitHub item queues its fields as the MCP client that called, sends them
// to GitHub at once, and refuses anything else of the item.
func TestUpdateTaskGitHubFields(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	ctx := context.WithValue(context.Background(), actorKey{}, "mcp:claude-code")
	_, out, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"status": "Done", "Due date": "+1d"}})
	if err != nil {
		t.Fatal(err)
	}
	if gh.pushes != 1 || !out.Sent || out.TaskGID != "gh:PVTI_1" {
		t.Errorf("pushes %d, out %+v", gh.pushes, out)
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops %v %v", ops, err)
	}
	for _, op := range ops {
		p, _ := outbox.PayloadOf[outbox.GitHubSetField](op)
		if p.By != "mcp:claude-code" || p.Viewer != "U_me" {
			t.Errorf("entry %+v", p)
		}
	}

	name := "x"
	for _, in := range []UpdateTaskInput{
		{GID: "gh:PVTI_1", Name: &name, CustomFields: map[string]any{"Status": "Todo"}},
		{GID: "gh:PVTI_1", AddTags: []string{"x"}},
		{GID: "gh:PR_7", CustomFields: map[string]any{"Status": "Todo"}},
		{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": []any{"Todo"}}},
		{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Nope"}},
		{GID: "gh:PVTI_9", CustomFields: map[string]any{"Status": "Todo"}}, // a project not synced
	} {
		if _, _, err := s.updateTask(ctx, nil, in); err == nil {
			t.Errorf("%+v: no error", in)
		}
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 2 {
		t.Errorf("refused changes queued: %d", len(ops))
	}
}

// One server process queues at most 60 changes of GitHub's fields an hour.
func TestUpdateTaskGitHubFieldsPerHour(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	ctx := context.Background()
	values := []string{"Done", "Todo"}
	for i := range githubFieldWritesPerHour {
		if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": values[i%2]}}); err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
	}
	_, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}})
	if err == nil || !strings.Contains(err.Error(), "1 時間に GitHub に書ける回数") {
		t.Fatalf("the 61st: %v", err)
	}
}
