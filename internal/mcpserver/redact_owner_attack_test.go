package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// A draft of a user's Project (#183): in list_tasks, search_tasks and get_task the login
// of the owner is nowhere in it (the draft's link is its project's page), and without
// redact it is.
func TestRedactAttackUserProjectDraft(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	cs := connect(t, s)
	only := func(ts []readmodel.TaskSummary, g string) []readmodel.TaskSummary {
		var out []readmodel.TaskSummary
		for _, tk := range ts {
			if tk.GID == g {
				out = append(out, tk)
			}
		}
		return out
	}
	var plain TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1"}, &plain)
	d := only(plain.Tasks, "gh:PVTI_3")
	if len(d) != 1 || !strings.Contains(d[0].PermalinkURL, "amasok") {
		t.Fatalf("seed: %+v", d)
	}
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "redact": true}, &list)
	var found SearchOutput
	mustCall(t, cs, "search_tasks", map[string]any{"query": "下書き", "where": "github", "redact": true}, &found)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_3", "offline": true, "redact": true}, &got)
	for what, v := range map[string]any{"list": only(list.Tasks, "gh:PVTI_3"), "search": only(found.Tasks, "gh:PVTI_3"), "get_task": got.Task} {
		b, _ := json.Marshal(v)
		if !strings.Contains(string(b), "PVTI_3") {
			t.Errorf("%s: the draft is missing: %s", what, b)
		}
		if strings.Contains(string(b), "amasok") {
			t.Errorf("%s: the owner's login is left: %s", what, b)
		}
	}
}
