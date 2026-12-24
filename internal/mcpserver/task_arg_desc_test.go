package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// taskArgDesc starts the description of every argument that names a task, whichever of
// gid, task and task_gid it is called (#215): the names stay, the words are the same.
const taskArgDesc = "the task's gid (same as gid in get_task)"

// notTaskArgs are the gid arguments that name something else than a task.
var notTaskArgs = map[string]bool{
	"delete_attachment.gid":     true, // an attachment
	"get_attachment.gid":        true,
	"update_comment.gid":        true, // a comment
	"delete_comment.gid":        true,
	"send_comment_to_asana.gid": true,
	"update_time_entry.gid":     true, // a time entry
	"delete_time_entry.gid":     true,
}

// Every tool's gid, task and task_gid argument that names a task (all of them, but the
// ones in notTaskArgs) is described the same, in tools/list.
func TestTaskArgumentsDescribedAlike(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, tl := range res.Tools {
		b, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"gid", "task", "task_gid"} {
			p, ok := s.Properties[k]
			if !ok || notTaskArgs[tl.Name+"."+k] {
				continue
			}
			checked++
			if !strings.HasPrefix(p.Description, taskArgDesc) {
				t.Errorf("%s.%s: %q, want it to start with %q", tl.Name, k, p.Description, taskArgDesc)
			}
		}
	}
	for k := range notTaskArgs { // a tool renamed or gone: the list is kept true
		name, arg, _ := strings.Cut(k, ".")
		found := false
		for _, tl := range res.Tools {
			if tl.Name == name {
				b, _ := json.Marshal(tl.InputSchema)
				found = strings.Contains(string(b), `"`+arg+`"`)
			}
		}
		if !found {
			t.Errorf("notTaskArgs: %s is not a tool's argument", k)
		}
	}
	if checked < 19 {
		t.Errorf("only %d task arguments checked", checked)
	}
}
