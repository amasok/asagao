package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
)

// The attacks on app.Batch (Issue #294 段 1): all or none, the bounds, the $refs, the
// confirm token and what an unapproved batch answers.

func agentID(id string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "write_batch"})
	return approval.WithDecision(ctx, approval.Queue(id, "mcp:x", "write_batch"))
}

// failingBatchStore is the store whose taking back or finishing fails, or finds an entry gone.
type failingBatchStore struct {
	*store.Store
	failAbandon, failFinish bool
	phantom, dropped        bool
}

func (f failingBatchStore) AbandonApproval(ctx context.Context, id string) ([]readmodel.ApprovalOutside, error) {
	if f.failAbandon {
		return nil, errors.New("disk is gone")
	}
	return f.Store.AbandonApproval(ctx, id)
}

func (f failingBatchStore) FinishBatch(ctx context.Context, id string, inputs [][]int, groups ...string) error {
	if f.failFinish {
		return errors.New("disk is gone")
	}
	if f.phantom { // another process finds it stale meanwhile
		if err := f.Store.SealStaleApprovals(context.Background(), time.Now().Add(time.Hour)); err != nil {
			return err
		}
	}
	if f.dropped { // a later write of the batch dropped an entry an earlier one queued
		inputs = append(inputs, []int{99})
	}
	return f.Store.FinishBatch(ctx, id, inputs, groups...)
}

func (e *batchEnv) batchWith(wrap func(*app.Batch)) *app.Batch {
	b := e.uc.Batch(func() time.Time { return e.now }, nil)
	wrap(b)
	return b
}

// notApprovable asserts that nothing of approval id can be approved: not listed, Prepare
// refuses it.
func (e *batchEnv) notApprovable(id string) {
	e.t.Helper()
	ctx := context.Background()
	reads := e.uc.ApprovalReads(func() time.Time { return e.now })
	items, err := reads.List(ctx, false)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, it := range items {
		if it.ID == id {
			e.t.Errorf("listed: %+v", it)
		}
	}
	_ = e.st.SealApproval(ctx, id, e.now)
	if _, err := e.uc.Approvals(nil, func() time.Time { return e.now }).Prepare(ctx, id); err == nil {
		e.t.Error("Prepare passed")
	}
}

// A write refused when written, a taking back that fails, a finish that fails: none of
// them leaves an approvable approval.
func TestBatchAttackNothingApprovableLeft(t *testing.T) {
	ws := append(fiveWrites(), w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"})) // a loop: refused when written
	t.Run("abandon fails", func(t *testing.T) {
		e := newBatchEnv(t)
		b := e.batchWith(func(b *app.Batch) { b.Store = failingBatchStore{Store: e.st, failAbandon: true} })
		_, err := b.Run(agent(true), app.BatchInput{Writes: ws, Reason: "r"})
		var be *app.BatchError
		if !errors.As(err, &be) {
			t.Fatalf("err = %v", err)
		}
		e.notApprovable(batchID) // (seals it, as EndApproval does when the call ends)
		if err := e.st.SealStaleApprovals(context.Background(), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		// EndApproval seals the approval left being built (building = 1); the sweep still
		// takes it back
		if n := e.outboxCount(); n != 0 {
			t.Errorf("%d entries/tasks of a batch whose taking back failed are left for good once its call ended", n)
		}
		if !strings.Contains(err.Error(), "自動で取り下げ") && !strings.Contains(err.Error(), "taken back by itself") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("finish fails", func(t *testing.T) {
		e := newBatchEnv(t)
		b := e.batchWith(func(b *app.Batch) { b.Store = failingBatchStore{Store: e.st, failFinish: true} })
		if _, err := b.Run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: "r"}); err == nil {
			t.Fatal("no error")
		}
		e.notApprovable(batchID)
	})
	t.Run("an entry a later write dropped", func(t *testing.T) {
		e := newBatchEnv(t)
		b := e.batchWith(func(b *app.Batch) { b.Store = failingBatchStore{Store: e.st, dropped: true} })
		res, err := b.Run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: "r"})
		if err != nil || res.ApprovalID != batchID {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
	})
	t.Run("taken back meanwhile", func(t *testing.T) {
		e := newBatchEnv(t)
		b := e.batchWith(func(b *app.Batch) { b.Store = failingBatchStore{Store: e.st, phantom: true} })
		res, err := b.Run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: "r"})
		if !errors.Is(err, store.ErrBatchGone) {
			t.Fatalf("err = %v", err)
		}
		if res.ApprovalID != "" || res.ReasonKept {
			t.Errorf("res = %+v", res)
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("left %d", n)
		}
		e.notApprovable(batchID)
	})
	t.Run("the ID is not made again", func(t *testing.T) {
		e := newBatchEnv(t)
		_, _ = e.run(agent(true), app.BatchInput{Writes: ws, Reason: "r"})
		if _, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites()}); err == nil {
			t.Error("the same ID made an approval again")
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("left %d", n)
		}
	})
}

// The user's local subtask under a task the batch creates is never removed when the batch
// is refused; what is left cannot be approved and is told in Outside.
func TestBatchAttackRefusedLeavesTheUsersSubtask(t *testing.T) {
	e := newBatchEnv(t)
	// the batch's own call creates a task and, while it is written, the user adds a subtask
	// under it: done here by wrapping the store's seq read of the third write
	user := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	var sub string
	b := e.batchWith(func(b *app.Batch) {
		b.Store = &hookBatchStore{Store: e.st, after: 3, hook: func() {
			rec, _ := e.st.GetApprovalRecord(context.Background(), batchID)
			for _, op := range rec.Ops {
				if strings.HasPrefix(op.TaskGID, "local:") {
					sub, _ = e.st.CreateTaskLocal(user, store.NewTask{Name: "手元", ParentGID: op.TaskGID}, e.now)
					return
				}
			}
		}}
	})
	ws := append(fiveWrites(), w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"}))
	res, err := b.Run(agent(true), app.BatchInput{Writes: ws, Reason: "r"})
	if err == nil || sub == "" {
		t.Fatalf("err = %v, sub = %q", err, sub)
	}
	if len(res.Outside) == 0 {
		t.Errorf("outside = %+v", res.Outside)
	}
	if _, err := e.st.GetTask(context.Background(), sub); err != nil {
		t.Errorf("the user's subtask was removed: %v", err)
	}
	e.notApprovable(batchID)
}

type hookBatchStore struct {
	*store.Store
	n, after int
	hook     func()
}

func (h *hookBatchStore) ApprovalSeqs(ctx context.Context, id string) (map[int]string, error) {
	h.n++
	if h.n == 2*h.after {
		h.hook()
	}
	return h.Store.ApprovalSeqs(ctx, id)
}

// The reason's bounds, at and past them.
func TestBatchAttackReasonBounds(t *testing.T) {
	good := []string{strings.Repeat("あ", 500), strings.Repeat("a\n", 19) + "a", strings.Repeat("a ", 19) + "a"}
	bad := []string{strings.Repeat("あ", 501), strings.Repeat("a\n", 20) + "a", strings.Repeat("a ", 20) + "a",
		strings.Repeat("a ", 20) + "a", "a\x1bb", "a\u0085b", "a\xffb", strings.Repeat("a", 4*500+1), strings.Repeat("\xff", 4*500+1)}
	for i, r := range good {
		e := newBatchEnv(t)
		if _, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: r}); err != nil {
			t.Errorf("good %d: %v", i, err)
		}
	}
	for i, r := range bad {
		e := newBatchEnv(t)
		res, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: r})
		if err == nil || res.ReasonKept || e.outboxCount() != 0 {
			t.Errorf("bad %d taken (err %v)", i, err)
		}
		// a dry run refuses it as well
		if _, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: r, DryRun: true}); err == nil {
			t.Errorf("bad %d taken by a dry run", i)
		}
	}
}

// The $ref, args and size checks.
func TestBatchAttackRefsAndArgs(t *testing.T) {
	big := strings.Repeat("x", 1<<20+1)
	cases := map[string][]app.BatchWrite{
		"empty":                   {},
		"ref on update":           {w("update_task", "m1", map[string]any{"gid": "t1", "name": "x"})},
		"ref upper":               {w("create_task", "M1", map[string]any{"name": "x", "project": "p1"})},
		"ref digit first":         {w("create_task", "1a", map[string]any{"name": "x", "project": "p1"})},
		"ref too long":            {w("create_task", strings.Repeat("a", 17), map[string]any{"name": "x", "project": "p1"})},
		"ref with dash":           {w("create_task", "a-b", map[string]any{"name": "x", "project": "p1"})},
		"ref used by itself":      {w("create_task", "m1", map[string]any{"name": "x", "parent": "$m1"})},
		"ref to a later write":    {w("add_comment", "", map[string]any{"gid": "$m1", "text": "x"}), w("create_task", "m1", map[string]any{"name": "x", "project": "p1"})},
		"ref as the text":         {w("create_task", "m1", map[string]any{"name": "x", "project": "p1"}), w("update_task", "", map[string]any{"gid": "t1", "parent": "$m1"})},
		"ref in project":          {w("create_task", "m1", map[string]any{"name": "x", "project": "p1"}), w("create_task", "", map[string]any{"name": "y", "project": "$m1"})},
		"milestone start":         {w("create_task", "m1", map[string]any{"name": "x", "project": "p1", "resource_subtype": "milestone", "start_on": "2026-12-20"})},
		"other workspace project": {w("create_task", "", map[string]any{"name": "x", "project": "p2"}), w("update_task", "", map[string]any{"gid": "t1", "name": "y"})},
		"other workspace task":    {w("update_task", "", map[string]any{"gid": "t1", "name": "y"}), w("update_task", "", map[string]any{"gid": "x1", "name": "z"})},
		"unknown update key":      {w("update_task", "", map[string]any{"gid": "t1", "follower": "x"})},
		"unknown comment key":     {w("add_comment", "", map[string]any{"gid": "t1", "text": "x", "html": "y"})},
		"unknown move key":        {w("move_task", "", map[string]any{"gid": "t1", "project": "p1", "section": "s1", "x": 1})},
		"unknown parent key":      {w("set_parent", "", map[string]any{"gid": "t1", "parent": "t2", "x": 1})},
		"dry_run in args":         {w("update_task", "", map[string]any{"gid": "t1", "name": "x", "dry_run": false})},
		"confirm in args":         {w("add_comment", "", map[string]any{"gid": "t1", "text": "x", "confirm": "abc"})},
		"local_only in args":      {w("update_task", "", map[string]any{"gid": "t1", "name": "x", "local_only": true})},
		"unknown op":              {w("delete_task", "", map[string]any{"gid": "t1"})},
		"gid by name":             {w("update_task", "", map[string]any{"gid": "ログイン", "name": "x"})},
		"gid with a newline":      {w("update_task", "", map[string]any{"gid": "t1\nx", "name": "x"})},
		"desk task":               {w("update_task", "", map[string]any{"gid": "desk:abc", "name": "x"})},
		"github task":             {w("update_task", "", map[string]any{"gid": "gh:o/r#1", "name": "x"})},
		"not cached":              {w("update_task", "", map[string]any{"gid": "9999", "name": "x"})},
		"over 1 MiB":              {w("add_comment", "", map[string]any{"gid": "t1", "text": big})},
		"over 1 MiB in reason":    {w("add_comment", "", map[string]any{"gid": "t1", "text": "x"})},
	}
	for name, ws := range cases {
		t.Run(name, func(t *testing.T) {
			e := newBatchEnv(t)
			in := app.BatchInput{Writes: ws}
			if name == "over 1 MiB in reason" {
				in.Reason = strings.Repeat("a", 500)
				in.Writes = []app.BatchWrite{w("add_comment", "", map[string]any{"gid": "t1", "text": strings.Repeat("y", 1<<20)})}
			}
			res, err := e.run(agent(true), in)
			if err == nil {
				t.Fatalf("taken: %+v", res)
			}
			if n := e.outboxCount(); n != 0 {
				t.Errorf("outbox = %d", n)
			}
			if _, err := e.st.GetApprovalRecord(context.Background(), batchID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("approval = %v", err)
			}
			// the same writes, not waiting for approval, write nothing either
			if _, err := e.run(agent(false), in); err == nil {
				t.Error("taken when not waiting")
			}
			if n := e.outboxCount(); n != 0 {
				t.Errorf("outbox = %d, not waiting", n)
			}
		})
	}
}

// 50 writes are taken as one approval, 51 are not.
func TestBatchAttackFifty(t *testing.T) {
	e := newBatchEnv(t)
	var ws []app.BatchWrite
	for i := 0; i < approval.MaxBatch; i++ {
		ws = append(ws, w("add_comment", "", map[string]any{"gid": "t1", "text": strings.Repeat("c", i+1)}))
	}
	res, err := e.run(agent(true), app.BatchInput{Writes: ws})
	if err != nil || len(res.Writes) != 50 {
		t.Fatalf("50 writes: %v, %d", err, len(res.Writes))
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil || len(rec.Ops) != 50 || rec.Building != approval.BuildDone {
		t.Fatalf("record = %v, %d ops", err, len(rec.Ops))
	}
	ws = append(ws, ws[0])
	if _, err := e.run(agentID("apv_cccccccccccccccccccc"), app.BatchInput{Writes: ws}); err == nil {
		t.Error("51 were taken")
	}
}

// With require_confirm on, comments need the token of the dry run; it is used once.
func TestBatchAttackConfirmToken(t *testing.T) {
	newEnv := func(t *testing.T) *batchEnv {
		e := newBatchEnv(t)
		e.uc = app.NewUseCases(app.Ports{Tasks: e.st, Comments: e.st, Relations: e.st, Sections: e.st, TaskOps: e.st, Desk: e.st,
			Approvals: e.st, ApprovalDecisions: e.st, Batches: e.st,
			RequireConfirm: func() (bool, error) { return true, nil }}, richtext.Converter{})
		return e
	}
	comment := []app.BatchWrite{w("add_comment", "", map[string]any{"gid": "t1", "text": "確認します"})}
	commentOps := func(e *batchEnv) int {
		n := 0
		for _, id := range []string{batchID, "apv_dddddddddddddddddddd"} {
			rec, err := e.st.GetApprovalRecord(context.Background(), id)
			if err != nil {
				continue
			}
			for _, op := range rec.Ops {
				if strings.Contains(string(op.Kind), "comment") {
					n++
				}
			}
		}
		return n
	}
	t.Run("refused without a token, taken with the dry run's", func(t *testing.T) {
		e := newEnv(t)
		if _, err := e.run(agent(true), app.BatchInput{Writes: comment}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Fatalf("no token: %v", err)
		}
		wrong := "0000000000"
		if _, err := e.run(agent(true), app.BatchInput{Writes: comment, Confirm: &wrong}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Fatalf("wrong token: %v", err)
		}
		empty := ""
		if _, err := e.run(agent(true), app.BatchInput{Writes: comment, Confirm: &empty}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Fatalf("empty token: %v", err)
		}
		if commentOps(e) != 0 || e.outboxCount() != 0 {
			t.Fatal("something was written")
		}
		dry, err := e.run(agent(true), app.BatchInput{Writes: comment, DryRun: true, Reason: "r"})
		if err != nil || dry.Confirm == "" {
			t.Fatalf("dry run: %v, %+v", err, dry)
		}
		// another reason or text is another token
		other := dry.Confirm
		if _, err := e.run(agent(true), app.BatchInput{Writes: comment, Reason: "other", Confirm: &other}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Errorf("token of another reason: %v", err)
		}
		changed := []app.BatchWrite{w("add_comment", "", map[string]any{"gid": "t1", "text": "別の文"})}
		if _, err := e.run(agent(true), app.BatchInput{Writes: changed, Reason: "r", Confirm: &other}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Errorf("token of another text: %v", err)
		}
		padded := " " + dry.Confirm + "\n"
		if _, err := e.run(agent(true), app.BatchInput{Writes: comment, Reason: "r", Confirm: &padded}); err != nil {
			t.Fatalf("with the token: %v", err)
		}
		if got := commentOps(e); got != 1 {
			t.Fatalf("comments = %d", got)
		}
		// the same token again: no second comment
		tok := dry.Confirm
		_, err = e.run(agentID("apv_dddddddddddddddddddd"), app.BatchInput{Writes: comment, Reason: "r", Confirm: &tok})
		if err == nil {
			t.Log("the same token was taken again")
		}
		if got := commentOps(e); got != 1 {
			t.Errorf("comments after the same token again = %d", got)
		}
	})
	t.Run("no comment, no field: no token", func(t *testing.T) {
		e := newEnv(t)
		if _, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites()[:4]}); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a refused batch writes no comment", func(t *testing.T) {
		e := newEnv(t)
		ws := append(comment, w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"}))
		dry, err := e.run(agent(true), app.BatchInput{Writes: ws, DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.run(agent(true), app.BatchInput{Writes: ws, Confirm: &dry.Confirm}); err == nil {
			t.Fatal("no error")
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("left %d", n)
		}
	})
	t.Run("not waiting for approval", func(t *testing.T) {
		e := newEnv(t)
		if _, err := e.run(agent(false), app.BatchInput{Writes: comment}); !errors.Is(err, app.ErrBatchConfirm) {
			t.Fatalf("no token: %v", err)
		}
		dry, err := e.run(agent(false), app.BatchInput{Writes: comment, DryRun: true})
		if err != nil || dry.Confirm == "" {
			t.Fatalf("dry run: %v", err)
		}
		if _, err := e.run(agent(false), app.BatchInput{Writes: comment, Confirm: &dry.Confirm}); err != nil {
			t.Fatalf("with the token: %v", err)
		}
	})
}

// Not waiting for approval: what each write did, the gids made by the refs, and what the
// cache holds afterwards.
func TestBatchAttackOffPartial(t *testing.T) {
	e := newBatchEnv(t)
	ws := []app.BatchWrite{
		w("create_task", "m1", map[string]any{"name": "v1.0", "project": "p1"}),
		w("set_parent", "", map[string]any{"gid": "t2", "parent": "$m1"}),
		w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"}), // a loop
		w("update_task", "", map[string]any{"gid": "t1", "name": "never"}),
	}
	res, err := e.run(agent(false), app.BatchInput{Writes: ws, Reason: "r"})
	var be *app.BatchError
	if !errors.As(err, &be) || be.N != 3 {
		t.Fatalf("err = %v", err)
	}
	if len(res.Writes) != 4 {
		t.Fatalf("writes = %+v", res.Writes)
	}
	made := res.Writes[0].GID
	if !strings.HasPrefix(made, "local:") || res.Writes[0].Done == nil || !*res.Writes[0].Done || res.Writes[0].Ref != "m1" {
		t.Errorf("write 1 = %+v", res.Writes[0])
	}
	if res.Writes[1].GID != "t2" || !*res.Writes[1].Done {
		t.Errorf("write 2 = %+v", res.Writes[1])
	}
	for _, i := range []int{2, 3} {
		if res.Writes[i].Done == nil || *res.Writes[i].Done || len(res.Writes[i].Seqs) != 0 {
			t.Errorf("write %d = %+v", i+1, res.Writes[i])
		}
	}
	if res.Writes[2].Error == "" {
		t.Errorf("write 3 has no error: %+v", res.Writes[2])
	}
	if got, err := e.st.GetTask(context.Background(), "t2"); err != nil || got.ParentGID != made {
		t.Errorf("t2 = %+v, %v", got, err)
	}
	if got, err := e.st.GetTask(context.Background(), "t1"); err != nil || got.Name != "ログイン" {
		t.Errorf("t1 = %+v, %v", got, err)
	}
	if res.ApprovalID != "" || res.ReasonKept {
		t.Errorf("res = %+v", res)
	}
	if len(res.Results) != 2 {
		t.Errorf("results = %d", len(res.Results))
	}
}

// A dry run waiting for approval or not leaves nothing and no approval.
func TestBatchAttackDryRunLeavesNothing(t *testing.T) {
	for _, queue := range []bool{true, false} {
		e := newBatchEnv(t)
		res, err := e.run(agent(queue), app.BatchInput{Writes: fiveWrites(), DryRun: true, Reason: "r"})
		if err != nil || res.ApprovalID != "" || res.ReasonKept {
			t.Fatalf("queue=%v: %v %+v", queue, err, res)
		}
		if n := e.outboxCount(); n != 0 {
			t.Errorf("queue=%v: %d left", queue, n)
		}
		if _, err := e.st.GetApprovalRecord(context.Background(), batchID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("queue=%v: approval = %v", queue, err)
		}
	}
}
