package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Attack tests for Issue #241 stage 1 (MCP).

func TestListTasksGroupByNestedRedactSpellings(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, by := range []string{" Assignee,section", "section, ASSIGNEE ", "作業ステータス,\tassignee"} {
		if msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": by, "redact": true}, nil)); !strings.Contains(msg, "group_by assignee") {
			t.Errorf("%q with redact: %q", by, msg)
		}
	}
}

// limit counts tasks: parents' counts add up to the limit.
func TestListTasksGroupByNestedLimit(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	var out nestedOut
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "assignee,section", "limit": 2}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	total := 0
	for _, g := range out.Groups {
		if g.Tasks != nil {
			t.Errorf("%s: a parent has tasks", g.Name)
		}
		sum := 0
		for _, c := range g.Groups {
			sum += len(c.Tasks)
		}
		if sum != g.Count {
			t.Errorf("%s: count %d, children %d", g.Name, g.Count, sum)
		}
		total += g.Count
	}
	if total != 2 {
		t.Errorf("total %d, want 2", total)
	}
}

// One level's reply has no "groups" key in its groups and keeps "tasks".
func TestListTasksGroupByOneLevelUnchanged(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "assignee"}, &out)
	b, _ := json.Marshal(out)
	s := string(b)
	if strings.Contains(s, `"groups":[{"name":"Me","count":2,"groups"`) || strings.Count(s, `"groups"`) != 1 || !strings.Contains(s, `"tasks":[`) {
		t.Errorf("%s", s)
	}
}

// Empty and odd group_by values: an error that names group_by, not a panic or a 1-level fallback.
func TestListTasksGroupByNestedOdd(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedGroupBy(t))})
	for _, by := range []string{",", " , ", "assignee,,section", "assignee,section,", "assignee;section"} {
		if msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": by}, nil)); !strings.Contains(msg, "group_by") {
			t.Errorf("%q: %q", by, msg)
		}
	}
}
