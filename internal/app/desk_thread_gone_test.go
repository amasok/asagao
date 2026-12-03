package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #157: when settling a thread comment finds its Asana task gone (stories 404), the
// task goes from the cache too, so that the thread shows its task is not found (design 7
// 章: 404 なら returned にし、付け先は「見つからない」になる); the thread stays.
func TestSettleCommentTaskGoneMarksItNotFound(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	e.graceOver()
	e.fake.gone["t1"] = true
	e.push(true)
	c := e.threadComment(g)
	if c.SendState() != readmodel.CommentReturned {
		t.Fatalf("task gone: %v", c.SendState())
	}
	if _, err := e.st.GetTask(e.ctx, "t1"); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("the task Asana answered 404 for is still in the cache: %v", err)
	}
	// the thread stays, and sending it again is refused as for a task not found
	if c.GID != g {
		t.Fatalf("the thread comment is gone: %+v", c)
	}
	if _, err := e.sendComment(g, false); !errors.Is(err, app.ErrAnchorGone) {
		t.Fatalf("send to the gone task: %v, want ErrAnchorGone", err)
	}
}

// Not known (a 5xx) is not gone: the task stays in the cache.
func TestSettleCommentNotKnownKeepsTheTask(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(true)
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	e.fake.storiesStatus = 503
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentMaybe {
		t.Fatalf("not known: %v", c.SendState())
	}
	if _, err := e.st.GetTask(e.ctx, "t1"); err != nil {
		t.Fatalf("a 503 dropped the task from the cache: %v", err)
	}
}
