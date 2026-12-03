package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 4 (design 8 章「Asana に送る確認」): u on a comment of the ; screen asks,
// then sends it as the user's Asana comment (unsigned, not counted).

func (h *harness) threadComments() []readmodel.DeskCommentRow {
	h.t.Helper()
	a, err := h.m.deps.App.Query().Anchored(context.Background(), "t1", 0)
	if err != nil {
		h.t.Fatal(err)
	}
	return a.Comments
}

func TestAnchorSendComment(t *testing.T) {
	h, _ := anchoredHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.key(";")
	h.key("G") // the comment, last
	h.key("u")
	if p := h.m.picker; p == nil || p.anchor == nil || p.anchor.op != anchorOpSend {
		t.Fatalf("u on a comment: %+v (%s)", h.m.picker, h.m.status)
	}
	s := norm(h.screen())
	for _, want := range []string{"Asana のコメントとして送りますか？", "行き先: ソファを買う", "書いた人: AI claude",
		"メンバーに通知が飛びます", "│ 期限切れ", "やめる", "直してから送る"} {
		if !strings.Contains(s, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, h.screen())
		}
	}
	h.pickLabel("送る")
	if got := h.opsOf(outbox.KindAddComment); !slices.Equal(got, []string{"t1"}) {
		t.Fatalf("add_comment ops %v (%s)", got, h.m.status)
	}
	for _, op := range h.ops() {
		if strings.Contains(op.Payload["html_text"].(string), "asagao から") {
			t.Errorf("a confirmed send is signed: %v", op.Payload)
		}
	}
	if c := h.threadComments()[0]; c.SendState() != readmodel.CommentSending || c.SentBy != desk.ByTUI {
		t.Errorf("the comment: %+v", c)
	}
	if !strings.Contains(h.screen(), "⇡ Asana に送っています") {
		t.Errorf("the screen does not say it is being sent:\n%s", h.screen())
	}
	// Again: not twice.
	h.key("u")
	if h.m.picker != nil || !strings.Contains(h.m.status, "送っています") {
		t.Errorf("u on a comment being sent: %+v %q", h.m.picker, h.m.status)
	}
}

// 直してから送る: the edited text is added as the user's new comment (the agent's is not
// changed), then asked about.
func TestAnchorEditThenSend(t *testing.T) {
	h, _ := anchoredHarness(t)
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string {
		return strings.Replace(s, "期限切れ", "期限切れでした。今日中に直します", 1)
	})
	h.selectTaskNamed("ソファを買う")
	h.key(";")
	h.key("G")
	h.key("u")
	h.pickLabel("直してから送る")
	cs := h.threadComments()
	if len(cs) != 2 || cs[0].TextMD != "原因は\nセッションの\n期限切れ\n4 行目" || cs[1].CreatedBy != desk.ByTUI ||
		!strings.Contains(cs[1].TextMD, "今日中に直します") {
		t.Fatalf("thread %+v (%s)", cs, h.m.status)
	}
	if p := h.m.picker; p == nil || p.anchor == nil || p.anchor.gid != cs[1].GID {
		t.Fatalf("not asked about the new comment: %+v (%s)", h.m.picker, h.m.status)
	}
	if s := norm(h.screen()); !strings.Contains(s, "書いた人: あなた") {
		t.Errorf("confirmation:\n%s", h.screen())
	}
	h.pickLabel("やめる")
	if len(h.ops()) != 0 {
		t.Errorf("やめる queued %+v", h.ops())
	}
}
