package webui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The page shows what an approval changes as the TUI does: a description once only when its
// two forms say the same, names with their gids, and everything else as it is.

func readablePainter() painter {
	return painter{lang: i18n.Ja, refs: app.ApprovalRefs{People: map[string]string{"u2": "花子"}, Places: map[string]string{"p1": "新居"}}}
}

func TestWebDescriptionOnce(t *testing.T) {
	p := readablePainter()
	entry := func(kind outbox.Kind, html string) screenEntry {
		return p.entry(readmodel.ApprovalEntry{Op: outbox.Op{Kind: kind, TaskGID: "t1",
			Payload: map[string]any{"notes": "寝室用", "html_notes": html, "project": "p1", "mystery": "ひみつ"}}})
	}
	same := entry(outbox.KindUpdateTask, "<body>寝室用</body>")
	if n := len(same.Fields); n != 3 { // (the description, project, mystery)
		t.Errorf("fields = %+v", same.Fields)
	}
	for _, kind := range []outbox.Kind{outbox.KindUpdateTask, outbox.KindCreateTask} {
		got := entry(kind, `<body>寝室用<a href="javascript:x">ここ</a> <a data-asana-gid="u2"/></body>`)
		s := fmt.Sprintf("%+v", got)
		for _, want := range []string{"書式付き", "javascript:x", "花子 (u2)", "mystery", "ひみつ"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s lacks %q: %s", kind, want, s)
			}
		}
		if len(got.Links) != 1 || !got.Links[0].Unsafe || !got.Notifies {
			t.Errorf("%s: links %+v, notifies %v", kind, got.Links, got.Notifies)
		}
	}
	s := fmt.Sprintf("%+v", entry(outbox.KindCreateTask, "<body>寝室用</body>").Items)
	if !strings.Contains(s, "新居 (p1)") || strings.Contains(s, "html_notes") || strings.Count(s, "寝室用") != 1 {
		t.Errorf("create: %s", s)
	}
}

func TestWebHTMLNotKeptIsShown(t *testing.T) {
	for kind, key := range map[outbox.Kind]string{outbox.KindUpdateTask: "html_notes", outbox.KindCreateTask: "html_notes",
		outbox.KindAddComment: "html_text", outbox.KindUpdateProjectBrief: "html_text", outbox.KindMoveTask: "html_notes"} {
		got := readablePainter().entry(readmodel.ApprovalEntry{Op: outbox.Op{Kind: kind, TaskGID: "t1",
			Payload: map[string]any{key: "<frameset>全部消す</frameset>", "delete": "yes"}}})
		if s := fmt.Sprintf("%+v %+v", got.Items, got.Fields); !got.More || !strings.Contains(s, "全部消す") || !strings.Contains(s, "yes") {
			t.Errorf("%s: more %v, %s", kind, got.More, s)
		}
	}
}

func TestWebCommentReadable(t *testing.T) {
	got := readablePainter().entry(readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindAddComment, TaskGID: "t1", Payload: map[string]any{
		"story_gid": "local:abc", "text": "x", "html_text": `<body><a data-asana-gid="u2"/> 見て</body>`}}})
	if got.Body == nil || *got.Body != "@花子 見て" || len(got.Items) != 0 || len(got.Mentions) != 1 || got.Mentions[0] != "花子 (u2)" {
		t.Errorf("comment: body %q, %+v", *got.Body, got)
	}
}
