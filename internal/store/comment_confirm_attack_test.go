package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A write with a confirm token compares in its own transaction (Issue #191): a stale
// expectation writes nothing, and the right one writes.

func TestAttackCommentExpectAsana(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	seedComments(t, s)
	me := UserRef{GID: "me", Name: "Me"}

	// edit: text or html_text different from the expectation
	for name, ex := range map[string]readmodel.CommentExpect{
		"text":      {Text: "古い", HTMLText: "<body>元の文</body>"},
		"html_text": {Text: "元の文", HTMLText: "<body>古い</body>"},
	} {
		ex := ex
		if err := s.EditCommentLocalExpect(ctx, "c-me", "新", "", &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Errorf("edit with stale %s: %v", name, err)
		}
		if err := s.DeleteCommentLocalExpect(ctx, "c-me", &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Errorf("delete with stale %s: %v", name, err)
		}
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("a stale write queued %d", len(ops))
	}
	ok := readmodel.CommentExpect{Text: "元の文", HTMLText: "<body>元の文</body>"}
	must(t, s.EditCommentLocalExpect(ctx, "c-me", "新", "", &ok, testNow))
	// the same expectation again: the comment is now "新"
	if err := s.DeleteCommentLocalExpect(ctx, "c-me", &ok, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("delete after the edit: %v", err)
	}

	// add: my comments on the task are counted, and the last one's gid is compared
	target, err := s.CommentTarget(ctx, "t1", "me")
	must(t, err)
	if target.Mine.Count != 1 || target.Mine.Last != "c-me" {
		t.Fatalf("mine %+v", target.Mine)
	}
	for name, ex := range map[string]readmodel.CommentsMine{
		"count": {Count: 0, Last: "c-me"},
		"last":  {Count: 1, Last: "other"},
		"both":  {Count: 5, Last: ""},
	} {
		ex := ex
		if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &ex, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
			t.Errorf("add with stale %s: %v", name, err)
		}
	}
	g, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &target.Mine, testNow)
	must(t, err)
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "x", "", me, &target.Mine, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("second add with the same expectation: %v", err)
	}
	// one deleted and one added: the same count, another last gid
	again, err := s.CommentTarget(ctx, "t1", "me")
	must(t, err)
	if again.Mine.Last != g || again.Mine.Count != 2 {
		t.Errorf("mine %+v, want last %s", again.Mine, g)
	}
	// nil expectation: as before
	if _, err := s.AddRichCommentLocalExpect(ctx, "t1", "y", "", me, nil, testNow); err != nil {
		t.Errorf("add without expectation: %v", err)
	}
}

func TestAttackCommentExpectDesk(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	const by = "mcp:claude-code"
	proj, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "調べもの"}, by, testNow)
	must(t, err)
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手元", ProjectGID: proj}, by, testNow)
	must(t, err)

	mine, err := s.DeskCommentTarget(ctx, task, by)
	must(t, err)
	if mine.Mine.Count != 0 {
		t.Fatalf("mine %+v", mine.Mine)
	}
	c1, err := s.DeskAddCommentExpect(ctx, task, "一", by, &mine.Mine, testNow)
	must(t, err)
	if _, err := s.DeskAddCommentExpect(ctx, task, "二", by, &mine.Mine, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("second add with the same expectation: %v", err)
	}
	// delete the first and add another: the count is 1 again, the last gid is not c1
	_, err = s.DeskDeleteCommentExpect(ctx, c1, by, nil, testNow, nil)
	must(t, err)
	c2, err := s.DeskAddCommentExpect(ctx, task, "二", by, nil, testNow)
	must(t, err)
	now, err := s.DeskCommentTarget(ctx, task, by)
	must(t, err)
	if now.Mine.Count != 1 || now.Mine.Last != c2 {
		t.Fatalf("mine %+v, want last %s", now.Mine, c2)
	}
	stale := readmodel.CommentsMine{Count: 1, Last: c1}
	if _, err := s.DeskAddCommentExpect(ctx, task, "三", by, &stale, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("add with a stale last gid: %v", err)
	}

	// edit and delete: the Markdown must be the expected one
	old := readmodel.CommentExpect{Text: "古い"}
	if err := s.DeskEditCommentExpect(ctx, c2, "新", by, &old, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk edit with a stale text: %v", err)
	}
	if _, err := s.DeskDeleteCommentExpect(ctx, c2, by, &old, testNow, nil); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk delete with a stale text: %v", err)
	}
	if rec, err := s.DeskCommentRecord(ctx, c2, by, true, testNow); err != nil || rec.TextMD != "二" {
		t.Fatalf("the comment is %+v, %v", rec, err)
	}
	cur := readmodel.CommentExpect{Text: "二"}
	must(t, s.DeskEditCommentExpect(ctx, c2, "新", by, &cur, testNow))
	if _, err := s.DeskDeleteCommentExpect(ctx, c2, by, &cur, testNow, nil); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("desk delete after the edit: %v", err)
	}
	cur.Text = "新"
	if _, err := s.DeskDeleteCommentExpect(ctx, c2, by, &cur, testNow, nil); err != nil {
		t.Errorf("desk delete with the right text: %v", err)
	}
}
