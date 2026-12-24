package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

// A misspelt tag or field, a filter that contradicts itself, and a negative number are
// errors naming the argument (#237), on list_tasks and search_tasks alike: not "count: 0".
func TestFilterMistakesAreErrors(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "まとめ", Assignee: &asana.Ref{GID: "me"}, Workspace: &asana.Ref{GID: "w1"},
		Tags: []asana.Ref{{GID: "g1", Name: "買い物"}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Now: func() time.Time { return testNow }})
	for _, tc := range []struct {
		args map[string]any
		want []string // in the error
	}{
		{map[string]any{"tag": "買い"}, []string{"tag", "買い物"}},
		{map[string]any{"tag": "notag"}, []string{"tag", "notag"}},
		{map[string]any{"field": "存在しない=x"}, []string{"field", "存在しない"}},
		{map[string]any{"overdue": true, "completion": "completed"}, []string{"completion", "overdue"}},
		{map[string]any{"due_after": "2026-12-01", "due_before": "2026-11-01"}, []string{"due_after"}},
		{map[string]any{"modified_within_days": -3}, []string{"modified_within_days"}},
		{map[string]any{"limit": -1}, []string{"limit"}},
	} {
		for _, tool := range []string{"list_tasks", "search_tasks"} {
			args := map[string]any{}
			if tool == "search_tasks" {
				args["query"] = "まとめ"
			}
			for k, v := range tc.args {
				args[k] = v
			}
			msg := toolError(call(t, cs, tool, args, nil))
			if msg == "" {
				t.Errorf("%s %v: no error", tool, tc.args)
				continue
			}
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Errorf("%s %v: %q lacks %q", tool, tc.args, msg, w)
				}
			}
		}
	}
	// the tag the cache has still filters
	var out TasksOutput
	if res := call(t, cs, "list_tasks", map[string]any{"tag": "買い物"}, &out); res.IsError || out.Count != 1 {
		t.Fatalf("tag 買い物: %s %d", toolError(res), out.Count)
	}
}
