package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #239: get_task gives the description and the comments once (description_markdown,
// comments), not again as task.notes, task.html_notes and task.stories; the history only
// with include_activity, newest first and bounded.
func TestGetTaskSlim(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "s1", Name: "slim", Notes: "説明です", HTMLNotes: "<body>説明です</body>",
		Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	me := &asana.Ref{GID: "u2", Name: "Other-Person"}
	stories := []asana.Story{{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "コメント本文", HTMLText: "<body>コメント本文</body>", CreatedBy: me, CreatedAt: at}}
	for i := range MaxActivity + 5 {
		stories = append(stories, asana.Story{GID: fmt.Sprintf("a%02d", i), Type: "system", ResourceSubtype: "due_date_changed",
			Text: fmt.Sprintf("changed %02d", i), CreatedBy: me, CreatedAt: at.Add(time.Duration(i+1) * time.Minute)})
	}
	if err := st.ReplaceStories(ctx, "s1", stories, at); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	raw := func(args map[string]any) (string, map[string]any) {
		res := call(t, cs, "get_task", args, nil)
		if res.IsError {
			t.Fatalf("get_task %v: %+v", args, res.Content)
		}
		b, _ := json.Marshal(res.StructuredContent)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return string(b), m
	}

	s, m := raw(map[string]any{"gid": "s1", "offline": true})
	task := m["task"].(map[string]any)
	for _, k := range []string{"notes", "html_notes", "stories"} {
		if _, ok := task[k]; ok {
			t.Errorf("task.%s is written: %s", k, s)
		}
	}
	if _, ok := m["activity"]; ok {
		t.Errorf("activity without include_activity: %s", s)
	}
	if n := strings.Count(s, "説明です"); n != 1 || m["description_markdown"] != "説明です" {
		t.Errorf("the description %d times: %s", n, s)
	}
	if n := strings.Count(s, "コメント本文"); n != 1 {
		t.Errorf("the comment %d times: %s", n, s)
	}
	if strings.Contains(s, "changed 0") {
		t.Errorf("history without include_activity: %s", s)
	}

	var out GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "s1", "offline": true, "include_activity": true}, &out)
	if len(out.Activity) != MaxActivity || activityTotal(out) != MaxActivity+5 {
		t.Fatalf("activity %d of %d", len(out.Activity), activityTotal(out))
	}
	first, last := out.Activity[0], out.Activity[len(out.Activity)-1]
	if first.Text != fmt.Sprintf("changed %02d", MaxActivity+4) || last.Text != "changed 05" ||
		first.Type != "due_date_changed" || first.Author != "Other-Person" {
		t.Errorf("activity: first %+v, last %+v", first, last)
	}
	for _, a := range out.Activity {
		if strings.Contains(a.Text, "コメント") {
			t.Errorf("a comment in activity: %+v", a)
		}
	}
	if len(out.Comments) != 1 {
		t.Errorf("comments %+v", out.Comments)
	}
}

// activityTotal is o's activity_total (-1 when it is left out).
func activityTotal(o GetTaskOutput) int {
	if o.ActivityTotal == nil {
		return -1
	}
	return *o.ActivityTotal
}

// include_activity on a task without history says so: activity [] and activity_total 0
// (not left out as when it is not asked for).
func TestGetTaskActivityNone(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	res := call(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true, "include_activity": true}, nil)
	b, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(b), `"activity":[]`) || !strings.Contains(string(b), `"activity_total":0`) {
		t.Errorf("no history: %s", b)
	}
	res = call(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, nil)
	b, _ = json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), `"activity`) {
		t.Errorf("not asked: %s", b)
	}
}
