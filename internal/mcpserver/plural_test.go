package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// A limit of 1 that cuts the groups says "the first 1 task", not "1 tasks" (Issue #201).
func TestListTasksGroupByLimitOneSingular(t *testing.T) {
	cs := connectEn(t, &Server{App: wire.UseCases(seedGroupBy(t))})
	var out groupsOut
	res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "completion": "all", "group_by": "section", "limit": 1}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	var note struct {
		Note string `json:"note"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(b, &note)
	if !strings.Contains(note.Note, "Only the first 1 task (limit) is grouped") {
		t.Errorf("note = %q, want the singular", note.Note)
	}
}
