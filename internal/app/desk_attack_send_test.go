package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on sending local-only tasks and projects to Asana (Issue #99, tasks.md 3 章).

// listed counts the tasks the desk lists with that name (the marks of what was sent are not).
func (e *sendEnv) listed(name string) int {
	e.t.Helper()
	ts, err := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	e.must(err)
	n := 0
	for _, x := range ts {
		if x.Name == name {
			n++
		}
	}
	return n
}

// Whatever Asana answers to the create, the task exists once: in Asana (the desk keeps a
// mark) or on the desk, never both listed and made, never lost, never made twice.
func TestAttackSendCreateAnswers(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 410, 422, 429, 500, 502, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e := newSendEnv(t)
			e.fake.refuse["N"] = status
			a := e.task(desk.NewTask{Name: "N"})
			sub := e.task(desk.NewTask{ParentGID: a, Name: "N子"})
			e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
			for i := 0; i < 3; i++ {
				e.push(true)
				e.checkOnce(a, "N", "after push", i)
			}
			r, rs := e.record(a), e.record(sub)
			t.Logf("status %d: task sent_to=%q returned=%v maybe=%v, subtask sent_to=%q parent=%q, ops %d",
				status, r.SentTo, r.ReturnedAt != "", r.MaybeInAsanaSince != "", rs.SentTo, rs.ParentGID, e.unsent())
			if len(e.fake.named("N")) != 0 || len(e.fake.named("N子")) != 0 {
				t.Fatalf("Asana made something it refused")
			}
			// Asana is well again
			delete(e.fake.refuse, "N")
			for i := 0; i < 3; i++ {
				e.push(true)
			}
			r = e.record(a)
			if r.SentTo == "" { // it came back: sending it again works, once
				e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
				e.push(true)
			}
			r = e.record(a)
			if status >= 500 && gid.IsLocal(r.SentTo) && e.unsent() > 0 {
				// not told whether Asana made it: it waits to look (a minute) before it sends again
				if n := len(e.fake.named("N")); n > 1 {
					t.Fatalf("Asana has %d", n)
				}
				return
			}
			if n := len(e.fake.named("N")); n != 1 {
				t.Fatalf("Asana has %d tasks N after recovering (record %+v)", n, e.record(a))
			}
			if n := len(e.fake.named("N子")); n != 1 {
				t.Fatalf("Asana has %d subtasks after recovering", n)
			}
			e.checkOnce(a, "N", "recovered", 0)
		})
	}
}

// checkOnce: the task is on the desk (listed once, not sent) or a mark of what is in
// Asana (not listed); never sent_to a number without Asana having it.
func (e *sendEnv) checkOnce(a, name, when string, i int) {
	e.t.Helper()
	r := e.record(a)
	asana := len(e.fake.named(name))
	switch {
	case (r.SentTo == "" || gid.IsLocal(r.SentTo)) && e.listed(name) != 1:
		e.t.Errorf("%s %d: not sent, but listed %d times", when, i, e.listed(name))
	case r.SentTo != "" && !gid.IsLocal(r.SentTo) && e.listed(name) != 0:
		e.t.Errorf("%s %d: sent (%s) but still listed", when, i, r.SentTo)
	case r.SentTo != "" && !gid.IsLocal(r.SentTo) && asana != 1:
		e.t.Errorf("%s %d: a mark of %s but Asana has %d", when, i, r.SentTo, asana)
	case gid.IsLocal(r.SentTo) && e.unsent() == 0:
		e.t.Errorf("%s %d: being sent (%s) but nothing is queued: stuck", when, i, r.SentTo)
	}
}

// Two processes send the same task together: one create, both told the same.
func TestAttackSendFromTwoConnections(t *testing.T) {
	e := newSendEnv(t)
	st2, err := store.Open(e.ctx, e.path)
	e.must(err)
	t.Cleanup(func() { st2.Close() })
	d2 := wire.UseCases(st2).WithDesk("mcp:other", e.backup).Desk(time.Now)
	d1 := e.uc.Desk(time.Now)
	a := e.task(desk.NewTask{Name: "同時"})
	e.task(desk.NewTask{ParentGID: a, Name: "同時の子"})
	in := app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true}
	var wg gosync.WaitGroup
	outs := make([]app.DeskSendOutput, 6)
	errs := make([]error, 6)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := d1
			if i%2 == 1 {
				d = d2
			}
			outs[i], errs[i] = d.Send(e.ctx, in, nil)
		}()
	}
	wg.Wait()
	already := 0
	for i := range outs {
		if errs[i] != nil {
			t.Fatalf("send %d: %v", i, errs[i])
		}
		if outs[i].TaskGID != outs[0].TaskGID || len(outs[i].Moved) != 2 {
			t.Fatalf("send %d: %+v vs %+v", i, outs[i], outs[0])
		}
		if outs[i].Already {
			already++
		}
	}
	if already != 5 {
		t.Errorf("%d sends were told already sent, want 5", already)
	}
	if n := e.opsOf("create_task"); n != 2 {
		t.Fatalf("%d creates", n)
	}
	e.push(true)
	if len(e.fake.named("同時")) != 1 || len(e.fake.named("同時の子")) != 1 {
		t.Fatal("made twice")
	}
}

// Sent online while another connection edits or deletes it: the edit is refused or lands
// before the send (and is sent), never lost between.
func TestAttackSendWhileEditing(t *testing.T) {
	for round := 0; round < 10; round++ {
		e := newSendEnv(t)
		st2, err := store.Open(e.ctx, e.path)
		e.must(err)
		d2 := wire.UseCases(st2).WithDesk("mcp:other", e.backup).Desk(time.Now)
		a := e.task(desk.NewTask{Name: "編集"})
		var wg gosync.WaitGroup
		var upErr, delErr error
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, upErr = d2.UpdateTask(e.ctx, a, desk.TaskChanges{Name: func() *string { s := "編集済み"; return &s }()})
		}()
		go func() {
			defer wg.Done()
			e.desk().Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居"}, nil)
		}()
		go func() {
			defer wg.Done()
			_, delErr = d2.DeleteTask(e.ctx, a)
		}()
		wg.Wait()
		st2.Close()
		e.push(true)
		names := len(e.fake.named("編集")) + len(e.fake.named("編集済み"))
		r, err := e.st.DeskTaskRecord(e.ctx, a)
		switch {
		case errors.Is(err, readmodel.ErrNotFound): // deleted before it was sent
			if names != 0 {
				t.Fatalf("round %d: deleted (%v) yet sent", round, delErr)
			}
		case err != nil:
			t.Fatal(err)
		case r.SentTo == "":
			if names != 0 {
				t.Fatalf("round %d: not sent but Asana has it", round)
			}
		default:
			if names != 1 {
				t.Fatalf("round %d: sent (%s) but Asana has %d", round, r.SentTo, names)
			}
			if upErr == nil && len(e.fake.named("編集済み")) != 1 {
				t.Fatalf("round %d: the edit was acknowledged but not sent (record %+v)", round, r)
			}
			if delErr == nil {
				t.Fatalf("round %d: delete was acknowledged but the task was sent", round)
			}
		}
	}
}

// The create's answer is lost by a dropped connection after Asana made the task: found
// again, not made twice.
func TestAttackSendConnectionDropsAfterMade(t *testing.T) {
	e := newSendEnv(t)
	drop := true
	var mu gosync.Mutex
	e.srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			d := drop && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tasks")
			mu.Unlock()
			if !d {
				next.ServeHTTP(w, r)
				return
			}
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r) // made
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
		})
	})
	a := e.task(desk.NewTask{Name: "切れた"})
	sub := e.task(desk.NewTask{ParentGID: a, Name: "切れた子"})
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	e.push(true)
	mu.Lock()
	drop = false
	mu.Unlock()
	for i := 0; i < 4; i++ {
		e.push(true)
	}
	if n := len(e.fake.named("切れた")); n != 1 {
		t.Fatalf("Asana has %d", n)
	}
	if n := len(e.fake.named("切れた子")); n != 1 {
		t.Fatalf("Asana has %d subtasks", n)
	}
	r, rs := e.record(a), e.record(sub)
	if r.SentTo == "" || gid.IsLocal(r.SentTo) || rs.SentTo == "" || gid.IsLocal(rs.SentTo) {
		t.Fatalf("not settled: %+v / %+v (queued %d)", r, rs, e.unsent())
	}
	e.checkOnce(a, "切れた", "settled", 0)
}

// Discarding the create of the parent while its subtask's create waits: the subtask can
// not be sent without its parent, so both are back on the desk and nothing is queued.
func TestAttackSendDiscardTheParentFirst(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "親"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "子"})
	g := e.task(desk.NewTask{ParentGID: c, Name: "孫"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	ops, _ := e.st.ListOps(e.ctx)
	for _, op := range ops {
		if op.TaskGID == out.TaskGID {
			e.must(e.st.DiscardOp(e.ctx, op.ID))
		}
	}
	for _, x := range []string{a, c, g} {
		if r := e.record(x); r.SentTo != "" {
			t.Errorf("%s still sent_to %q", x, r.SentTo)
		}
	}
	if left := e.unsent(); left != 0 {
		ops, _ := e.st.ListOps(e.ctx)
		for _, op := range ops {
			t.Logf("left: %s %s %s", op.Kind, op.TaskGID, op.State)
		}
		t.Fatalf("%d ops left, the subtasks' creates would fail or send orphans", left)
	}
	if got := e.record(c); got.ParentGID != a {
		t.Errorf("subtask lost its parent: %+v", got)
	}
	e.push(true)
	if len(e.fake.named("子")) != 0 {
		t.Fatal("a subtask was sent")
	}
}

// Discarding only the subtask's create: the parent goes on, the subtask is back on the
// desk (under its parent's mark: top level).
func TestAttackSendDiscardTheChildOnly(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "親"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "子"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	ops, _ := e.st.ListOps(e.ctx)
	for _, op := range ops {
		if op.TaskGID == out.Moved[1].To {
			e.must(e.st.DiscardOp(e.ctx, op.ID))
		}
	}
	e.push(true)
	if r := e.record(a); r.SentTo == "" || gid.IsLocal(r.SentTo) {
		t.Fatalf("parent %+v", r)
	}
	if r := e.record(c); r.SentTo != "" {
		t.Fatalf("child %+v", r)
	}
	e.checkOnce(c, "子", "child", 0)
	e.noOutbox()
}

// Reset while two levels are being sent: everything comes back, nothing is listed twice
// and nothing is made twice when sent again after a push finds them.
func TestAttackSendThenResetWithChildren(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "R"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "R子"})
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	_, err := e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
	e.must(err)
	for _, x := range []string{a, c} {
		if r := e.record(x); r.SentTo != "" {
			t.Fatalf("%s after a reset: %+v", x, r)
		}
	}
	if e.listed("R") != 1 || e.listed("R子") != 1 {
		t.Fatalf("listed %d, %d", e.listed("R"), e.listed("R子"))
	}
	e.noOutbox()
}

// The task's Markdown does not break on the way: sent, discarded, and sent again as it was.
func TestAttackSendMarkdownRoundTrip(t *testing.T) {
	for name, md := range map[string]string{
		"angle brackets and entities": "a < b && c > d &amp; <script>x</script>",
		"code and lists":              "```go\nfmt.Println(\"<hi>\")\n```\n\n1. one\n2. two\n\n- [ ] a\n- [x] b",
		"link and bold":               "**太字** と [リンク](https://example.com/?a=1&b=2) と `code`",
		"desk gid in the text":        "メモは desk:0123456789abcdef にある",
		"blank lines":                 "上\n\n\n\n下\n",
		"table":                       "| a | b |\n|---|---|\n| 1 | 2 |",
	} {
		t.Run(name, func(t *testing.T) {
			e := newSendEnv(t)
			a := e.task(desk.NewTask{Name: "MD", NotesMD: md})
			out := e.send(app.DeskSendInput{GID: a, Project: "新居"})
			e.push(false)
			ops, _ := e.st.ListOps(e.ctx)
			for _, op := range ops {
				if op.TaskGID == out.TaskGID && op.Kind == "create_task" {
					e.must(e.st.DiscardOp(e.ctx, op.ID))
				}
			}
			if r := e.record(a); r.NotesMD != md {
				t.Fatalf("notes came back as %q, was %q", r.NotesMD, md)
			}
			// edit one thing in the cache while it waits: only that is written back
			out = e.send(app.DeskSendInput{GID: a, Project: "新居"})
			e.must(e.tasks().UpdateHere(e.ctx, out.TaskGID, app.TaskUpdate{Due: ptr("2026-12-30")}))
			ops, _ = e.st.ListOps(e.ctx)
			for _, op := range ops {
				if op.TaskGID == out.TaskGID && op.Kind == "create_task" {
					e.must(e.st.DiscardOp(e.ctx, op.ID))
				}
			}
			r := e.record(a)
			if r.NotesMD != md || r.DueOn != "2026-12-30" || r.Name != "MD" {
				t.Fatalf("after the second discard %+v", r)
			}
		})
	}
}

// A task Asana lists under the same name that someone else made, or that I made before the
// send, is not taken for the one that was sent.
func TestAttackSendMaybeIgnoresOthersTasks(t *testing.T) {
	e := newSendEnv(t)
	e.fake.lose["同名"] = true
	a := e.task(desk.NewTask{Name: "同名"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	e.push(true) // made, answer lost: the one of Asana is mine
	delete(e.fake.lose, "同名")
	mine := e.fake.named("同名")
	if len(mine) != 1 {
		t.Fatal("setup")
	}
	// reset: maybe in Asana. Asana's own copy is renamed away; a stranger's task of the same name appears
	_, err := e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
	e.must(err)
	mine[0]["name"] = "別の名前"
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "777", "name": "同名", "_project": "p1",
		"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": ref("someone"), "workspace": ref("w1")})
	e.now = e.now.Add(5 * time.Minute)
	_, err = e.desk().Settle(e.ctx, e.syncer)
	e.must(err)
	e.push(true)
	if r := e.record(a); r.SentTo == "777" {
		t.Fatalf("took a stranger's task for mine: %+v", r)
	}
}

// Sent (the answer lost), then reset: the task comes back maybe in Asana. The task of that
// name Asana has is mine when it was made since the send, give or take the two minutes of
// clock skew; a task made well before the send, or by someone else, is not.
func TestAttackSendMaybeWithClockSkew(t *testing.T) {
	for _, tc := range []struct {
		skew  time.Duration
		by    string
		found bool
	}{
		{-90 * time.Second, "me", true},
		{90 * time.Second, "me", true},
		{10 * time.Minute, "me", true},
		{-10 * time.Minute, "me", false},
		{0, "someone", false},
	} {
		t.Run(fmt.Sprint(tc.skew, tc.by), func(t *testing.T) {
			e := newSendEnv(t)
			a := e.task(desk.NewTask{Name: "ずれ"})
			e.send(app.DeskSendInput{GID: a, Project: "新居"})
			ops, _ := e.st.ListOps(e.ctx)
			e.must(e.st.CountAttempt(e.ctx, ops[0].ID, time.Now()))
			_, err := e.st.BeginSend(e.ctx, ops[0].ID, time.Now())
			e.must(err)
			e.must(e.st.MarkOpVerify(e.ctx, ops[0].ID, ""))
			task := map[string]any{"gid": "8888", "name": "ずれ", "_project": "p1",
				"created_at": time.Now().Add(tc.skew).UTC().Format(time.RFC3339), "workspace": ref("w1")}
			if tc.by != "" {
				task["created_by"] = ref(tc.by)
			}
			e.fake.tasks = append(e.fake.tasks, task)
			_, err = e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
			e.must(err)
			e.must(e.st.SetMeGID(e.ctx, "me")) // a sync since the reset
			e.push(true)
			_, _ = e.desk().Settle(e.ctx, e.syncer)
			r := e.record(a)
			t.Logf("sent_to=%q maybe=%q returned=%q", r.SentTo, r.MaybeInAsanaSince, r.ReturnedAt)
			if got := r.SentTo == "8888"; got != tc.found {
				t.Fatalf("found = %v, want %v (record %+v)", got, tc.found, r)
			}
		})
	}
}

// A reset forgets whose account the data is (sync_state), and the next push comes before
// any sync: a task of the same name that someone else made in the project since the send is
// not the user's, whoever the user is.
func TestAttackSendMaybeAfterResetKnowsWhoIAm(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "確認", NotesMD: "利用者が書いた長い説明"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	ops, _ := e.st.ListOps(e.ctx)
	e.must(e.st.CountAttempt(e.ctx, ops[0].ID, time.Now()))
	_, err := e.st.BeginSend(e.ctx, ops[0].ID, time.Now())
	e.must(err)
	e.must(e.st.MarkOpVerify(e.ctx, ops[0].ID, ""))
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "8888", "name": "確認", "_project": "p1", "workspace": ref("w1"),
		"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": ref("a-colleague")})
	_, err = e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
	e.must(err)
	e.push(true)
	_, _ = e.desk().Settle(e.ctx, e.syncer)
	if r := e.record(a); r.SentTo == "8888" {
		t.Fatalf("the colleague's task was taken for the user's, and the desk's notes are gone: %+v", r)
	}
}

// A project sent by two processes at once is made once.
func TestAttackSendProjectFromTwoConnections(t *testing.T) {
	e := newSendEnv(t)
	st2, err := store.Open(e.ctx, e.path)
	e.must(err)
	t.Cleanup(func() { st2.Close() })
	d2 := wire.UseCases(st2).WithDesk("mcp:other", e.backup).Desk(time.Now)
	d1 := e.uc.Desk(time.Now)
	p := e.project("二重")
	e.task(desk.NewTask{ProjectGID: p, Name: "二重の1"})
	e.task(desk.NewTask{ProjectGID: p, Name: "二重の2"})
	held := make(chan struct{})
	e.fake.release = held
	release := gosync.OnceFunc(func() { close(held) })
	t.Cleanup(release)
	const n = 4
	res := make(chan error, n)
	for i := range n {
		go func() {
			d := d1
			if i%2 == 1 {
				d = d2
			}
			_, err := d.SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
			res <- err
		}()
	}
	// one of them waits for Asana; while it does, the others are told that it is in progress
	for range n - 1 {
		select {
		case err := <-res:
			if !errors.Is(err, app.ErrDeskProjectSending) {
				t.Errorf("one of the others: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("more than one waits for Asana")
		}
	}
	release()
	e.must(<-res)
	e.push(true)
	if e.fake.projectPosts != 1 {
		t.Fatalf("%d projects made", e.fake.projectPosts)
	}
	if len(e.fake.named("二重の1")) != 1 || len(e.fake.named("二重の2")) != 1 {
		t.Fatalf("tasks made %d, %d", len(e.fake.named("二重の1")), len(e.fake.named("二重の2")))
	}
}

// The create of a project lost (made, answered 502, not yet listed): the retry rule does not
// make a second one while Asana lists it.
func TestAttackSendProjectMadeButLate(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("遅い")
	e.task(desk.NewTask{ProjectGID: p, Name: "中身"})
	e.fake.loseProject = true
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	if out.ProjectGID == "" {
		t.Fatalf("%+v", out)
	}
	for i := 0; i < 3; i++ {
		e.now = e.now.Add(11 * time.Minute)
		_, _ = e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	}
	if e.fake.projectPosts != 1 {
		t.Fatalf("%d projects made", e.fake.projectPosts)
	}
	e.push(true)
	if n := len(e.fake.named("中身")); n != 1 {
		t.Fatalf("task made %d times", n)
	}
}

// A task that is the subtask of a local task that has been sent away cannot be sent to a
// parent that is local, and a local task can not be sent under a parent that is itself
// being sent.
func TestAttackSendUnderOwnSubtask(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "上"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "下"})
	for _, in := range []app.DeskSendInput{
		{GID: a, Parent: c},
		{GID: a, Parent: a},
		{GID: a, Parent: "desk:0000000000000000"},
		{GID: a, Project: "desk:0000000000000000"},
		{GID: a, Project: "新居", Section: "desk:0000000000000000"},
		{GID: "", Project: "新居"},
		{GID: "t1", Project: "新居"},
	} {
		if _, err := e.desk().Send(e.ctx, in, nil); err == nil {
			t.Errorf("%+v: sent", in)
		}
	}
	e.noOutbox()
	// the local subtask sent by itself goes to the project, top level
	out := e.send(app.DeskSendInput{GID: c, Project: "新居"})
	if !gid.IsLocal(out.TaskGID) {
		t.Fatalf("%+v", out)
	}
	ops, _ := e.st.ListOps(e.ctx)
	if len(ops) != 1 || ops[0].Payload["parent"] != nil && ops[0].Payload["parent"] != "" {
		t.Fatalf("ops %+v", ops)
	}
	if r := e.record(c); r.ParentGID != "" && r.ParentGID != a {
		t.Fatalf("%+v", r)
	}
	var _ context.Context
}
