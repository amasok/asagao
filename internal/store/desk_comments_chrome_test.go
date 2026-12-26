package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Comments of the Chrome extension (desk.ByChrome; Issue #436, chrome-inline design-write.md
// 2・5 章).

// chromeTask is a local task to comment on.
func chromeTask(t *testing.T, s *Store) string {
	t.Helper()
	g, err := s.DeskCreateTask(context.Background(), desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	return g
}

// The eleventh in a minute and the sixty-first in an hour are refused, over all tasks, and
// only for Chrome; once the time went by, the next is written.
func TestDeskChromeRate(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, b := chromeTask(t, s), chromeTask(t, s)
	add := func(task string, at time.Time) error {
		_, err := s.DeskAddComment(ctx, task, "はい", desk.ByChrome, at)
		return err
	}
	for i := range desk.ChromeCommentsPerMinute {
		must(t, add([]string{a, b}[i%2], testNow.Add(time.Duration(i)*time.Second)))
	}
	at := testNow.Add(59 * time.Second)
	if err := add(b, at); !errors.Is(err, desk.ErrChromeRate) {
		t.Fatalf("the eleventh in a minute: %v", err)
	}
	if _, err := s.DeskAddComment(ctx, a, "ほかの書き手", desk.ByCLI, at); err != nil {
		t.Errorf("the CLI: %v", err)
	}
	// ten a minute for six minutes: sixty in the hour
	for m := 1; m < 6; m++ {
		for i := range desk.ChromeCommentsPerMinute {
			must(t, add(a, testNow.Add(time.Duration(m)*2*time.Minute+time.Duration(i)*time.Second)))
		}
	}
	if err := add(a, testNow.Add(30*time.Minute)); !errors.Is(err, desk.ErrChromeRate) {
		t.Fatalf("the sixty-first in an hour: %v", err)
	}
	// an hour after the first ten, ten more may be written
	must(t, add(a, testNow.Add(time.Hour+time.Minute)))
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_comments WHERE created_by = ?", desk.ByChrome).Scan(&n))
	if n != desk.ChromeCommentsPerHour+1 {
		t.Errorf("%d comments of chrome", n)
	}
}

// Many at once write no more than the limit.
func TestDeskChromeRateAtOnce(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g := chromeTask(t, s)
	var wg sync.WaitGroup
	errs := make([]error, 3*desk.ChromeCommentsPerMinute)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = s.DeskAddComment(ctx, g, fmt.Sprint("返事 ", i), desk.ByChrome, testNow)
		})
	}
	wg.Wait()
	wrote := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wrote++
		case !errors.Is(err, desk.ErrChromeRate):
			t.Errorf("%v", err)
		}
	}
	if wrote != desk.ChromeCommentsPerMinute {
		t.Errorf("wrote %d", wrote)
	}
}

// A comment that was written is told so before the limits: sent again with the state it was
// added to, it is "changed" (which the host then finds written), not the limit.
func TestDeskChromeChangedComesBeforeTheRate(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g := chromeTask(t, s)
	var mine readmodel.CommentsMine
	for i := range desk.ChromeCommentsPerMinute {
		before := mine
		c, err := s.DeskAddCommentExpect(ctx, g, fmt.Sprint("返事 ", i), desk.ByChrome, &before, testNow)
		must(t, err)
		mine = readmodel.CommentsMine{Count: i + 1, Last: c}
	}
	got, err := s.DeskCommentsMine(ctx, g, desk.ByChrome)
	if err != nil || !got.Same(mine) {
		t.Fatalf("mine %+v (%v), want %+v", got, err, mine)
	}
	stale := readmodel.CommentsMine{}
	if _, err := s.DeskAddCommentExpect(ctx, g, "返事 0", desk.ByChrome, &stale, testNow); !errors.Is(err, readmodel.ErrCommentChanged) {
		t.Errorf("sent again: %v", err)
	}
	if _, err := s.DeskAddCommentExpect(ctx, g, "次", desk.ByChrome, &mine, testNow); !errors.Is(err, desk.ErrChromeRate) {
		t.Errorf("one more: %v", err)
	}
}

// DeskCommentAfter tells the newest comment of the writer only when it is newer than the
// one named, and that one is still there.
func TestDeskCommentAfter(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, other := chromeTask(t, s), chromeTask(t, s)
	after := func(last string) string {
		t.Helper()
		text, ok, err := s.DeskCommentAfter(ctx, g, desk.ByChrome, last)
		must(t, err)
		if !ok {
			return "-"
		}
		return text
	}
	if got := after(""); got != "-" {
		t.Errorf("none yet: %q", got)
	}
	_, err := s.DeskAddComment(ctx, g, "CLI の発言", desk.ByCLI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, other, "ほかのタスク", desk.ByChrome, testNow)
	must(t, err)
	if got := after(""); got != "-" {
		t.Errorf("another writer's, another task's: %q", got)
	}
	c1, err := s.DeskAddComment(ctx, g, "一", desk.ByChrome, testNow.Add(time.Second))
	must(t, err)
	if got := after(""); got != "一" {
		t.Errorf("after none: %q", got)
	}
	if got := after(c1); got != "-" {
		t.Errorf("after the last: %q", got)
	}
	c2, err := s.DeskAddComment(ctx, g, "二", desk.ByChrome, testNow.Add(2*time.Second))
	must(t, err)
	if got := after(c1); got != "二" {
		t.Errorf("after the first: %q", got)
	}
	if got := after("desk:00000000000000aa"); got != "-" {
		t.Errorf("after one that never was: %q", got)
	}
	_, err = s.DeskDeleteComment(ctx, c1, desk.ByTUI, testNow.Add(3*time.Second), nil)
	must(t, err)
	if got := after(c1); got != "-" {
		t.Errorf("after one deleted: %q", got)
	}
	if got := after(c2); got != "-" {
		t.Errorf("after the last: %q", got)
	}
}

// The newest comment is the one written last, also when the clock was set back between two:
// one that was written must be found, or it is sent a second time.
func TestDeskCommentNewestWhenTheClockWentBack(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g := chromeTask(t, s)
	c1, err := s.DeskAddComment(ctx, g, "一", desk.ByChrome, testNow)
	must(t, err)
	c2, err := s.DeskAddComment(ctx, g, "二", desk.ByChrome, testNow.Add(-2*time.Hour))
	must(t, err)
	if text, ok, err := s.DeskCommentAfter(ctx, g, desk.ByChrome, c1); err != nil || !ok || text != "二" {
		t.Errorf("after the first: %q, %v (%v)", text, ok, err)
	}
	want := readmodel.CommentsMine{Count: 2, Last: c2}
	if got, err := s.DeskCommentsMine(ctx, g, desk.ByChrome); err != nil || !got.Same(want) {
		t.Errorf("mine %+v (%v), want %+v", got, err, want)
	}
}

// The user's reply from Chrome ends the wait for a reply, and leaves "no reply needed" as
// it is: only an agent that writes again asks again.
func TestDeskChromeIsAPerson(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g := chromeTask(t, s)
	_, err := s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, testNow.Add(time.Minute))
	must(t, err)
	_, _, err = s.DeskWaiveReply(ctx, wantAwaiting(t, s, g, true, "asked"), true, desk.ByTUI, testNow.Add(2*time.Minute))
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "あとで見ます", desk.ByChrome, testNow.Add(3*time.Minute))
	must(t, err)
	var waived int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_comments WHERE task_gid = ? AND reply_waived_at <> ''", g).Scan(&waived))
	if waived != 1 {
		t.Errorf("the mark was taken away: %d", waived)
	}
	wantAwaiting(t, s, g, false, "after the user's comment from Chrome")

	h := chromeTask(t, s)
	_, err = s.DeskAddComment(ctx, h, "よいですか？", agentBy, testNow.Add(time.Minute))
	must(t, err)
	wantAwaiting(t, s, h, true, "asked")
	_, err = s.DeskAddComment(ctx, h, "はい", desk.ByChrome, testNow.Add(2*time.Minute))
	must(t, err)
	wantAwaiting(t, s, h, false, "answered from Chrome")
}
