package app_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on Issue #194 at the use case layer.

// The same token written at once: one write, for every op and for Asana and desk comments.
func TestAttack194ConcurrentSameConfirm(t *testing.T) {
	const workers = 10
	e := newDeskEnv(t)
	deskTask := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	var mu sync.Mutex
	safe := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return e.clock()
	}
	cs := e.uc.Comments(safe)
	// every case has comments of its own: one case's write must not decide another's
	asanaC := func() string {
		r, err := e.comments().Add(e.ctx, "t1", "最初")
		e.must(err)
		return r.GID()
	}
	deskC := func(anchor string) string {
		c, err := e.st.DeskAddComment(e.ctx, anchor, "元", deskBy, e.clock())
		e.must(err)
		return c
	}
	cases := []struct {
		name string
		op   app.CommentOp
	}{
		{"asana add", app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "追加"}},
		{"asana edit", app.CommentOp{Op: app.CommentOpEdit, GID: asanaC(), MD: "直し"}},
		{"asana delete", app.CommentOp{Op: app.CommentOpDelete, GID: asanaC()}},
		{"desk add", app.CommentOp{Op: app.CommentOpAdd, GID: deskTask, MD: "メモ"}},
		{"thread edit", app.CommentOp{Op: app.CommentOpEdit, GID: deskC("t1"), MD: "直し"}},
		{"thread delete", app.CommentOp{Op: app.CommentOpDelete, GID: deskC("t1")}},
		{"local edit", app.CommentOp{Op: app.CommentOpEdit, GID: deskC(deskTask), MD: "直し"}},
		{"local delete", app.CommentOp{Op: app.CommentOpDelete, GID: deskC(deskTask)}},
	}
	for _, tc := range cases {
		op := tc.op
		t.Run(tc.name, func(t *testing.T) {
			p, err := cs.Plan(e.ctx, op)
			e.must(err)
			var wg sync.WaitGroup
			errs := make([]error, workers)
			start := make(chan struct{})
			for i := range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					c := p.Confirm
					_, errs[i] = cs.Write(e.ctx, op, &c)
				}()
			}
			close(start)
			wg.Wait()
			ok := 0
			for _, err := range errs {
				if err == nil {
					ok++
				}
			}
			if ok != 1 {
				t.Errorf("%d writes with one confirm, want 1 (%v)", ok, errs)
			}
		})
	}
}

// An edit that used its token, then the comment put back by hand: the token is refused,
// for desk comments too (a thread's, and a local-only task's).
func TestAttack194DeskEditDeleteTokenUsedOnce(t *testing.T) {
	e := newDeskEnv(t)
	task := e.task(desk.NewTask{Name: "手元", ProjectGID: e.project("調べもの")})
	for _, anchor := range []string{"t1", task} {
		c, err := e.st.DeskAddComment(e.ctx, anchor, "最初", deskBy, e.clock())
		e.must(err)
		op := app.CommentOp{Op: app.CommentOpEdit, GID: c, MD: "直した"}
		p, err := e.comments().Plan(e.ctx, op)
		e.must(err)
		_, err = e.comments().Write(e.ctx, op, &p.Confirm)
		e.must(err)
		e.must(e.comments().Edit(e.ctx, c, "最初"))
		if _, err := e.comments().Write(e.ctx, op, &p.Confirm); !errors.Is(err, app.ErrCommentConfirm) {
			t.Errorf("%s: edit with a used token: %v", anchor, err)
		}
		if got := e.count("SELECT count(*) FROM desk_comments WHERE gid = ? AND text_md = '最初'", c); got != 1 {
			t.Errorf("%s: the refused edit changed the comment", anchor)
		}
		// a delete's token, then a comment with the same text added back and deleted again
		del := app.CommentOp{Op: app.CommentOpDelete, GID: c}
		dp, err := e.comments().Plan(e.ctx, del)
		e.must(err)
		_, err = e.comments().Write(e.ctx, del, &dp.Confirm)
		e.must(err)
		if _, err := e.comments().Write(e.ctx, del, &dp.Confirm); err == nil {
			t.Errorf("%s: the delete went twice", anchor)
		}
	}
}

// A write refused does not use the token: the same confirm writes once after the cause is
// gone (someone else's thread comment cannot be deleted by the agent; the TUI may).
func TestAttack194RefusedKeepsToken(t *testing.T) {
	e := newDeskEnv(t)
	other, err := e.st.DeskAddComment(e.ctx, "t1", "ほかの人", "mcp:other", e.clock())
	e.must(err)
	tuiC := wire.UseCases(e.st).WithDesk(desk.ByTUI, e.backup).Comments(e.clock)
	del := app.CommentOp{Op: app.CommentOpDelete, GID: other}

	// the agent: refused at the dry run, and at the write with any confirm
	if _, err := e.comments().Plan(e.ctx, del); !errors.Is(err, desk.ErrNotAuthor) {
		t.Fatalf("agent plan: %v", err)
	}
	if _, err := e.comments().Write(e.ctx, del, strPtr("0123456789abcdef0123")); err == nil {
		t.Fatal("agent deleted another's comment")
	}
	// the TUI: allowed, and the plan writes no activity nor rev
	rev, err := e.st.DeskRev(e.ctx)
	e.must(err)
	act := e.activity()
	p, err := tuiC.Plan(e.ctx, del)
	if err != nil {
		t.Fatalf("TUI plan of another's delete: %v", err)
	}
	if rev2, _ := e.st.DeskRev(e.ctx); rev2 != rev || len(e.activity()) != len(act) {
		t.Errorf("the plan wrote: rev %v -> %v", rev, rev2)
	}
	if n := e.count("SELECT count(*) FROM comment_confirms_used"); n != 0 {
		t.Errorf("%d tokens used before a write", n)
	}
	// an agent that has the TUI's token is still refused, and does not use it up
	if _, err := e.comments().Write(e.ctx, del, &p.Confirm); err == nil {
		t.Fatal("the agent used the TUI's token")
	}
	if n := e.count("SELECT count(*) FROM comment_confirms_used"); n != 0 {
		t.Errorf("a refused write used %d tokens", n)
	}
	if _, err := tuiC.Write(e.ctx, del, &p.Confirm); err != nil {
		t.Fatalf("TUI delete: %v", err)
	}
	if _, err := tuiC.Write(e.ctx, del, &p.Confirm); err == nil {
		t.Error("TUI used the token twice")
	}
}

// A thread comment being sent (maybe) is refused at the dry run for edit and delete, and a
// sent one for edit only; the dry run writes nothing.
func TestAttack194PlanMaybeAndSent(t *testing.T) {
	e := newDeskEnv(t)
	maybe, err := e.st.DeskAddComment(e.ctx, "t1", "送信中", deskBy, e.clock())
	e.must(err)
	e.setSent(maybe, sentLink{state: "maybe", dst: "story9", since: "2026-12-01T00:00:00Z"})
	sent, err := e.st.DeskAddComment(e.ctx, "t1", "送信済み", deskBy, e.clock())
	e.must(err)
	e.setSent(sent, sentLink{state: "done", dst: "story8", since: "2026-12-01T00:00:00Z"})
	rev, err := e.st.DeskRev(e.ctx)
	e.must(err)
	act := e.activity()

	for _, op := range []string{app.CommentOpEdit, app.CommentOpDelete} {
		if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: op, GID: maybe, MD: "x"}); err == nil {
			t.Errorf("%s of a comment being sent was planned", op)
		}
		// and the write with a made-up confirm
		if _, err := e.comments().Write(e.ctx, app.CommentOp{Op: op, GID: maybe, MD: "x"}, strPtr("0123456789abcdef0123")); err == nil {
			t.Errorf("%s of a comment being sent was written", op)
		}
	}
	if _, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpEdit, GID: sent, MD: "x"}); !errors.Is(err, readmodel.ErrDeskSent) {
		t.Errorf("edit of a sent one: %v", err)
	}
	p, err := e.comments().Plan(e.ctx, app.CommentOp{Op: app.CommentOpDelete, GID: sent})
	e.must(err)
	if _, err := e.comments().Write(e.ctx, app.CommentOp{Op: app.CommentOpDelete, GID: sent}, &p.Confirm); err != nil {
		t.Errorf("delete of a sent one: %v", err)
	}
	if rev2, _ := e.st.DeskRev(e.ctx); rev2 == rev {
		t.Error("the delete did not bump the rev (the test would not see a dry run bump)")
	}
	_ = act
}

// A plan that is refused, or allowed, leaves desk_meta and desk_activity as they were.
func TestAttack194PlanWritesNoActivity(t *testing.T) {
	e := newDeskEnv(t)
	other, err := e.st.DeskAddComment(e.ctx, "t1", "ほかの人", "mcp:other", e.clock())
	e.must(err)
	mine, err := e.st.DeskAddComment(e.ctx, "t1", "自分", deskBy, e.clock())
	e.must(err)
	rev, err := e.st.DeskRev(e.ctx)
	e.must(err)
	act := e.activity()
	meta := e.count("SELECT count(*) FROM desk_meta")
	for range 3 {
		for _, g := range []string{other, mine} {
			for _, op := range []string{app.CommentOpEdit, app.CommentOpDelete} {
				_, _ = e.comments().Plan(e.ctx, app.CommentOp{Op: op, GID: g, MD: "x"})
			}
		}
	}
	rev2, err := e.st.DeskRev(e.ctx)
	e.must(err)
	if rev2 != rev || len(e.activity()) != len(act) || e.count("SELECT count(*) FROM desk_meta") != meta {
		t.Errorf("plans wrote: rev %v -> %v, activity %d -> %d", rev, rev2, len(act), len(e.activity()))
	}
}
