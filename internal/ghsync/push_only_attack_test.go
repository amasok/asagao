package ghsync

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending some of GitHub's changes alone, under failures (Issue #331).

// A comment GitHub made while the answer was lost is posted once, though the user sends the
// one after it on the same issue (which needs it) again and again.
func TestAttackOnlyCommentLostAnswerMadeOnce(t *testing.T) {
	e := newPushEnv(t, 2)
	e.f.sends().clock = func() time.Time { return e.now.Add(-5 * time.Minute) }
	ctx := context.Background()
	other := e.queue(t, "PVT_1", itemN(1), "o_done", "U_me") // (another item's)
	e.comment(t, ctx, item0, "一", desk.ByTUI)
	e.comment(t, ctx, item0, "二", desk.ByTUI)
	ops := e.ops(t)
	id := ops[len(ops)-1].ID
	e.f.sends().lose["comment"] = 1
	for range 4 {
		_, _ = e.p.PushOnly(ctx, []int64{id})
		e.now = e.now.Add(2 * time.Minute)
	}
	if n := len(e.comments(issue0)); n != 2 {
		t.Errorf("comments made: %d %q", n, e.comments(issue0))
	}
	if left := e.ops(t); len(left) != 1 || left[0].ID != other || len(e.f.sets) != 0 {
		t.Errorf("left %+v, sets %v", left, e.f.sets)
	}
}

// Offline for the comment needed first: the chosen one after it does not overtake it.
func TestAttackOnlyCommentNeededFirstDoesNotArrive(t *testing.T) {
	for name, err := range map[string]error{"lost": lostErr, "refused": refusedErr{"FORBIDDEN", "no"}, "limit": secondaryErr{}} {
		e := newSendEnv(t, 5*time.Minute)
		ctx := context.Background()
		e.comment(t, ctx, item0, "一", desk.ByTUI)
		e.comment(t, ctx, item0, "二", desk.ByTUI)
		ops := e.ops(t)
		e.f.sends().fail["comment"] = []error{err}
		out, _ := e.p.PushOnly(ctx, []int64{ops[1].ID})
		got := e.comments(issue0)
		// (a refused one fails and is gone past, as a push of all does)
		if name != "refused" && (len(got) != 0 || stateOf(out, ops[1].ID) == readmodel.SendSent) {
			t.Errorf("%s: comments %q, ops %+v", name, got, out.Ops)
		}
		if name == "refused" && len(got) > 1 {
			t.Errorf("%s: comments %q", name, got)
		}
	}
}

// Two asagao send the same approval at once: one issue, added once.
func TestAttackOnlyApprovalConcurrent(t *testing.T) {
	for range 4 {
		e := newApvEnv(t)
		e.queueSend(t, apvX, "一度だけ", "amasok/asagao")
		e.approve(t, apvX)
		ctx := context.Background()
		ops, err := e.st.UnsentGitHubOps(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		for _, op := range ops {
			if op.Kind == outbox.KindGitHubCreateIssue {
				id = op.ID
			}
		}
		var wg sync.WaitGroup
		for _, run := range []func() error{
			func() error { _, err := e.p.PushOnly(ctx, []int64{id}); return err },
			func() error { _, err := e.p.PushOnly(ctx, []int64{id}); return err },
			func() error { _, err := e.p.Push(ctx); return err },
		} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := run(); err != nil && !errors.Is(err, readmodel.ErrPushBusy) {
					t.Errorf("push: %v", err)
				}
			}()
		}
		wg.Wait()
		s := e.f.sends()
		if len(s.issues["amasok/asagao"]) != 1 || len(s.added) > 1 {
			t.Fatalf("issues %d, added %d", len(s.issues["amasok/asagao"]), len(s.added))
		}
	}
}

// The issue of an approval is made and the answer is lost: the chosen one is found by its
// marker, not made again.
func TestAttackOnlyIssueLostAnswerMadeOnce(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "不具合", "amasok/asagao")
	e.approve(t, apvX)
	ctx := context.Background()
	ops, err := e.st.UnsentGitHubOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateIssue {
			id = op.ID
		}
	}
	e.f.sends().lose["issue"] = 1
	for range 6 {
		_, _ = e.p.PushOnly(ctx, []int64{id})
		e.now = e.now.Add(2 * time.Minute)
	}
	if n := len(e.f.sends().issues["amasok/asagao"]); n != 1 {
		t.Errorf("issues made: %d", n)
	}
}
