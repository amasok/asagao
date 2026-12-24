package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/wire"
)

// Many lines in a deep quote do not make get_task's answer hundreds of times as long as
// what is in Asana (Issue #427): such a text is left out whole, the note names it, and the
// others are as they were.
func TestGetTaskDeepQuotes(t *testing.T) {
	const depth = 200
	quote := func(lines int) string {
		return "<body>" + strings.Repeat("<blockquote>", depth) + strings.Repeat("a\n", lines) + "b" +
			strings.Repeat("</blockquote>", depth) + "</body>"
	}
	const plain = "<body>ふつうの<strong>説明</strong>\n<blockquote>引用\n二行目</blockquote></body>"
	st := seed(t)
	ctx := context.Background()
	stories := []asana.Story{{GID: "c0", Type: "comment", HTMLText: plain, CreatedAt: testNow}}
	for i := 1; i <= 20; i++ { // each about 120 KB as Markdown, over the bound only together
		stories = append(stories, asana.Story{GID: fmt.Sprintf("c%d", i), Type: "comment", HTMLText: quote(300),
			CreatedAt: testNow.Add(time.Duration(i) * time.Minute)})
	}
	stories = append(stories, asana.Story{GID: "c99", Type: "comment", HTMLText: plain, CreatedAt: testNow.Add(time.Hour)})
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", HTMLNotes: quote(20000), Notes: "a"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(ctx, "t1", stories, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var out GetTaskOutput
	res := call(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if b, _ := json.Marshal(res.StructuredContent); len(b) > 2<<20 {
		t.Errorf("%d bytes of answer", len(b))
	}
	if out.DescriptionMarkdown != "" || !strings.Contains(out.Note, "description_markdown") {
		t.Errorf("a description of %d bytes, note %q", len(out.DescriptionMarkdown), out.Note)
	}
	if len(out.Comments) != len(stories) {
		t.Fatalf("%d comments", len(out.Comments))
	}
	shown, left := 0, 0
	for i, c := range out.Comments {
		named := strings.Contains(out.Note, "comment "+c.GID+",") || strings.Contains(out.Note, "comment "+c.GID+".")
		switch want := richtext.ToEditableMarkdown(stories[i].HTMLText); {
		case c.Markdown == want && !named:
			shown++
		case c.Markdown == "" && named:
			left++
		default:
			t.Errorf("%s: %d bytes of %d, named in the note %v", c.GID, len(c.Markdown), len(want), named)
		}
	}
	if left == 0 || shown < 3 || out.Comments[0].Markdown == "" || out.Comments[len(stories)-1].Markdown == "" {
		t.Errorf("%d shown, %d left out; note %q", shown, left, out.Note)
	}
}
