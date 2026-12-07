package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// A comment copied to a local-only task (copy_to_local) starts with the name of who wrote
// it in Asana: get_task with redact replaces that name, in comments[] and in the task's
// stories (#183). Without redact it is kept.
func TestRedactCopiedCommentWriter(t *testing.T) {
	st := seed(t)
	at := time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC)
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "サイズを測りました",
			CreatedBy: &asana.Ref{GID: "u9", Name: "Yamada Hanako"}, CreatedAt: at},
	}, at); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, deskServer(t, st), "test")
	var out CopyToLocalOutput
	mustCall(t, cs, "copy_to_local", map[string]any{"gid": "t1"}, &out)
	if out.Comments != 1 {
		t.Fatalf("copy_to_local = %+v", out)
	}

	var plain GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": out.TaskGID}, &plain)
	if len(plain.Comments) != 1 || !strings.HasPrefix(plain.Comments[0].Markdown, "Yamada Hanako (") {
		t.Fatalf("without redact: %+v", plain.Comments)
	}

	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": out.TaskGID, "redact": true}, &got)
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "Yamada") || strings.Contains(string(b), "Hanako") {
		t.Errorf("the writer's name is left: %s", b)
	}
	if len(got.Comments) != 1 || !strings.HasPrefix(got.Comments[0].Markdown, readmodel.RoleWriter+" (") ||
		!strings.Contains(got.Comments[0].Markdown, "サイズを測りました") {
		t.Errorf("comments = %+v", got.Comments)
	}
	if len(got.Task.Stories) != 1 || !strings.HasPrefix(got.Task.Stories[0].Text, readmodel.RoleWriter+" (") {
		t.Errorf("stories = %+v", got.Task.Stories)
	}
}
