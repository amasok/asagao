package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func askDetail(comments int, size int) *readmodel.TaskDetail {
	d := &readmodel.TaskDetail{
		TaskSummary: readmodel.TaskSummary{GID: "t1", Name: "見積もりを出す", PermalinkURL: "https://app.asana.com/0/0/t1",
			Memberships: []readmodel.MembershipView{{ProjectName: "営業", SectionName: "今週"}}},
		Notes:    "説明です",
		Parent:   &readmodel.TaskRef{GID: "p0", Name: "大きな案件"},
		Subtasks: []readmodel.TaskSummary{{GID: "s1", Name: "仕様を決める", Completed: true}},
	}
	for i := range comments {
		d.Stories = append(d.Stories, readmodel.StoryView{Type: "comment", Text: fmt.Sprintf("c%03d %s", i, strings.Repeat("あ", size)),
			CreatedAt: fmt.Sprintf("2026-12-01T10:%02d:00Z", i%60), CreatedBy: &readmodel.UserRef{Name: "山田"}})
	}
	d.Stories = append(d.Stories, readmodel.StoryView{Type: "system", Text: "system story", CreatedAt: "2026-12-01T09:00:00Z"})
	return d
}

func TestAskTextShape(t *testing.T) {
	parent := &readmodel.TaskDetail{Notes: strings.Repeat("親", 3000)}
	s := askText(i18n.Ja, askDetail(2, 3), parent, "何を決める？", AskInput{}, "0123456789abcdef")
	for _, want := range []string{"## 質問\n何を決める？\n", "<<<ASAGAO-TASK-0123456789abcdef\n", "ASAGAO-TASK-0123456789abcdef>>>\n",
		"名前: 見積もりを出す / gid: t1", "営業 (セクション: 今週)", "### 説明\n説明です", "### 親: 大きな案件 (gid p0)",
		"- [x] 仕様を決める", "### コメント (古い順、2 件)", "山田", "ファイルを書いたり"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "system story") || strings.Count(s, "親") > 2000+5 {
		t.Errorf("a system story or the whole parent's description:\n%.500s", s)
	}
	mcp := askText(i18n.Ja, askDetail(0, 0), nil, "q", AskInput{For: AskForMCP, Stale: true}, "n")
	// MCP's text is in English (Issue #171); the task's own text stays as it is.
	if !strings.Contains(mcp, "Do not call tools") || strings.Contains(mcp, "Do not write files") || !strings.Contains(mcp, "the task is the cache's") ||
		strings.Contains(mcp, "名前:") || !strings.Contains(mcp, "## Question\nq\n") {
		t.Errorf("MCP's preface:\n%s", mcp)
	}
}

func TestAskTextLimit(t *testing.T) {
	s := askText(i18n.Ja, askDetail(300, 1000), nil, "質問", AskInput{}, "n1")
	if len(s) > MaxAskText {
		t.Fatalf("%d bytes", len(s))
	}
	if !strings.Contains(s, "古いコメント") || strings.Contains(s, "c000 ") || !strings.Contains(s, "c299 ") {
		t.Errorf("the oldest comments should go first")
	}
	if !strings.Contains(s, "## 質問\n質問") || !strings.HasSuffix(s, "ASAGAO-TASK-n1>>>\n") {
		t.Errorf("the question or the marker is gone")
	}
	d := askDetail(1, 10)
	d.Notes = strings.Repeat("説", MaxAskText)
	s = askText(i18n.Ja, d, nil, "質問", AskInput{}, "n2")
	if len(s) > MaxAskText || !strings.Contains(s, "説明を途中で切りました") || !strings.HasSuffix(s, "ASAGAO-TASK-n2>>>\n") {
		t.Errorf("a long description: %d bytes", len(s))
	}
}

func TestAskQuestion(t *testing.T) {
	q, err := AskQuestion("  \x1b[31m赤\r\nい\x07\tです \n")
	if err != nil || q != "[31m赤\nい\tです" {
		t.Errorf("%q %v", q, err)
	}
	if _, err := AskQuestion(" \x00 "); err == nil {
		t.Error("an empty question")
	}
	if _, err := AskQuestion(strings.Repeat("あ", MaxAskQuestion+1)); err == nil {
		t.Error("a long question")
	}
	if a, b := askNonce(), askNonce(); a == b || len(a) != 16 {
		t.Errorf("nonces %q %q", a, b)
	}
}
