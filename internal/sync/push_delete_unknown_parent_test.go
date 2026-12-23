package sync

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Deep trees of which the cache lacks a task between (Issue #345): Asana, which deletes a
// task with what is under it, has t1 > a > b > c, and u > d. The cache lacks a and u.
type treeEnv struct {
	t    *testing.T
	fake *fakeasana.Server
	s    *Syncer
	st   *store.Store

	mu      stdsync.Mutex
	parents map[string]string // the tasks Asana has, and their parents
	// fail answers "METHOD /path" with a status (-1: the connection drops)
	fail map[string]int
	// onRead runs while a task is read (nil: nothing)
	onRead func(gid string)
}

func newTreeEnv(t *testing.T) *treeEnv {
	t.Helper()
	ctx := context.Background()
	e := &treeEnv{t: t, fake: fakeasana.New(t), fail: map[string]int{},
		parents: map[string]string{"t1": "", "a": "t1", "b": "a", "c": "b", "u": "", "d": "u"}}
	e.fake.Me("me", "Me")
	handle := func(pattern string, f func(w http.ResponseWriter, r *http.Request, gid string)) {
		e.fake.Handle(pattern, func(w http.ResponseWriter, r *http.Request) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if status := e.fail[r.Method+" "+r.URL.Path]; status < 0 {
				panic(http.ErrAbortHandler)
			} else if status > 0 {
				fakeasana.WriteError(w, status, "refused")
				return
			}
			gid := r.PathValue("gid")
			if _, ok := e.parents[gid]; !ok {
				fakeasana.WriteError(w, http.StatusNotFound, "Unknown object")
				return
			}
			f(w, r, gid)
		})
	}
	under := func(gid string) (subs []string) {
		for g, p := range e.parents {
			if p == gid {
				subs = append(subs, g)
			}
		}
		return subs
	}
	taskJSON := func(gid string) string {
		parent := "null"
		if p := e.parents[gid]; p != "" {
			parent = fmt.Sprintf(`{"gid":%q,"name":%q}`, p, p)
		}
		return fmt.Sprintf(`{"gid":%q,"name":%q,"parent":%s,"num_subtasks":%d,"workspace":{"gid":"w1"}}`, gid, gid, parent, len(under(gid)))
	}
	handle("GET /tasks/{gid}", func(w http.ResponseWriter, r *http.Request, gid string) {
		if e.onRead != nil {
			e.onRead(gid)
		}
		fakeasana.WriteData(w, taskJSON(gid))
	})
	handle("GET /tasks/{gid}/subtasks", func(w http.ResponseWriter, _ *http.Request, gid string) {
		var subs []string
		for _, g := range under(gid) {
			subs = append(subs, taskJSON(g))
		}
		fakeasana.WriteData(w, "["+strings.Join(subs, ",")+"]")
	})
	handle("POST /tasks/{gid}/setParent", func(w http.ResponseWriter, r *http.Request, gid string) {
		e.parents[gid], _ = fakeasana.Body(r)["parent"].(string)
		fakeasana.WriteData(w, `{}`)
	})
	handle("DELETE /tasks/{gid}", func(w http.ResponseWriter, _ *http.Request, gid string) {
		e.deleteTree(gid)
		fakeasana.WriteData(w, `{}`)
	})
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	e.must(err)
	t.Cleanup(func() { st.Close() })
	api := asana.NewClient(e.fake.Client())
	api.BaseURL, api.MaxRetries = e.fake.URL, 0
	e.st, e.s = st, &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}}
	e.must(st.SetMeGID(ctx, "me"))
	for _, g := range []string{"t1", "b", "c", "d"} {
		e.cache(g, e.parents[g])
	}
	return e
}

func (e *treeEnv) deleteTree(gid string) {
	delete(e.parents, gid)
	for g, p := range e.parents {
		if p == gid {
			e.deleteTree(g)
		}
	}
}

func (e *treeEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// cache is a pull of task gid, under parent.
func (e *treeEnv) cache(gid, parent string) {
	e.t.Helper()
	task := asana.Task{GID: gid, Name: gid, Workspace: &asana.Ref{GID: "w1"}}
	if parent != "" {
		task.Parent = &asana.Ref{GID: parent}
	}
	e.must(e.st.UpsertTasks(context.Background(), []asana.Task{task}))
}

func (e *treeEnv) setFail(request string, status int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fail[request] = status
}

// add gives Asana (and not the cache) a task.
func (e *treeEnv) add(gid, parent string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.parents[gid] = parent
}

func (e *treeEnv) has(gid string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.parents[gid]
	return ok
}

func (e *treeEnv) reads() (n int) {
	for _, r := range e.fake.Requests() {
		if r.Method == http.MethodGet && strings.HasPrefix(r.Path, "/tasks/") {
			n++
		}
	}
	return n
}

// wantDeleteWaits checks that the delete of t1 is still queued, with a note.
func (e *treeEnv) wantDeleteWaits() {
	e.t.Helper()
	del := opOf(e.t, e.st, outbox.KindDeleteTask)
	if !e.has("c") || !e.has("t1") || del == nil || del.State != outbox.StatePending || del.LastError == "" {
		e.t.Fatalf("Asana has c: %v; the delete = %+v", e.has("c"), del)
	}
}

func (e *treeEnv) wantDeleteSent() {
	e.t.Helper()
	if e.has("t1") || opOf(e.t, e.st, outbox.KindDeleteTask) != nil {
		e.t.Fatalf("the delete was not sent: %+v", opOf(e.t, e.st, outbox.KindDeleteTask))
	}
}

// eachTreePush runs f with each way of sending: everything, or the delete alone.
func eachTreePush(t *testing.T, name string, f func(e *treeEnv, push func() error)) {
	t.Run("all/"+name, func(t *testing.T) {
		e := newTreeEnv(t)
		f(e, func() error { _, err := e.s.Push(context.Background()); return err })
	})
	t.Run("alone/"+name, func(t *testing.T) {
		e := newTreeEnv(t)
		f(e, func() error {
			del := opOf(e.t, e.st, outbox.KindDeleteTask)
			if del == nil {
				return nil
			}
			_, err := e.s.PushOnly(context.Background(), []int64{del.ID})
			return err
		})
	})
}

// deleteThenFailedMove queues the delete of t1 before a move of gid to the top that failed:
// sending the delete alone does not stop at the move then (outbox.Needs sees no tie between
// the two), the delete itself must wait.
func (e *treeEnv) deleteThenFailedMove(gid string) {
	e.t.Helper()
	deleteT1(e.t, e.st)
	setParentOf(e.t, e.st, gid, "")
	e.must(e.st.MarkOpFailed(context.Background(), opOf(e.t, e.st, outbox.KindSetParent).ID, fmt.Errorf("refused")))
}

func TestPushDeleteWaitsWhenAParentBetweenIsNotCached(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.deleteThenFailedMove("c")
		e.must(push())
		e.wantDeleteWaits()
		// the user sends the move again: both go
		e.must(e.st.RetryOp(context.Background(), opOf(e.t, e.st, outbox.KindSetParent).ID))
		pushOnce(e.t, e.s)
		e.must(push())
		e.wantDeleteSent()
		if !e.has("c") || e.has("b") {
			e.t.Error("c went with t1, or b did not")
		}
	})
}

// A move out of another tree, whose top is not cached either, holds nothing.
func TestPushDeleteDoesNotWaitForAnotherTree(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.deleteThenFailedMove("d")
		e.must(push())
		e.wantDeleteSent()
	})
	// nor when Asana does not let u be read
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		eachTreePush(t, fmt.Sprint(status), func(e *treeEnv, push func() error) {
			e.setFail("GET /tasks/u", status)
			e.deleteThenFailedMove("d")
			e.must(push())
			e.wantDeleteSent()
		})
	}
}

// Asana cannot be asked: the delete waits, and the next push asks again.
func TestPushDeleteWaitsWhenAsanaCannotBeAsked(t *testing.T) {
	for _, status := range []int{-1, http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadRequest} {
		for _, at := range []string{"t1", "t1/subtasks", "a/subtasks"} {
			eachTreePush(t, fmt.Sprint(at, status), func(e *treeEnv, push func() error) {
				e.deleteThenFailedMove("d")
				_, err := e.st.AddCommentLocal(context.Background(), "b", "x", store.UserRef{GID: "me"}, now)
				e.must(err)
				e.fake.Data("POST /tasks/{gid}/stories", `{"gid":"s1","type":"comment","text":"x"}`)
				e.setFail("GET /tasks/"+at, status)
				stops := status == -1 || status == http.StatusUnauthorized || status == http.StatusTooManyRequests
				if err := push(); (err != nil) != stops {
					e.t.Fatalf("push = %v", err)
				}
				del := opOf(e.t, e.st, outbox.KindDeleteTask)
				if !e.has("t1") || del == nil || del.State != outbox.StatePending || del.Verify || !stops && del.LastError == "" {
					e.t.Fatalf("the delete = %+v", del)
				}
				e.setFail("GET /tasks/"+at, 0)
				e.must(push())
				e.wantDeleteSent()
			})
		}
	}
}

// What is asked for a delete does not depend on how many moves there are: a delete is not
// held by many of other trees, push after push.
func TestPushDeleteAsksABoundedNumberOfTimes(t *testing.T) {
	setup := func(t *testing.T) *treeEnv {
		e := newTreeEnv(t)
		for i := range maxTreeReads {
			g := fmt.Sprintf("m%d", i)
			e.add("p"+g, "")
			e.add(g, "p"+g)
			e.cache(g, "p"+g)
			setParentOf(t, e.st, g, "")
		}
		ops, err := e.st.ListOps(context.Background())
		e.must(err)
		for _, op := range ops {
			e.must(e.st.MarkOpFailed(context.Background(), op.ID, fmt.Errorf("refused")))
		}
		deleteT1(t, e.st)
		return e
	}
	t.Run("many moves", func(t *testing.T) {
		e := setup(t)
		pushOnce(t, e.s)
		e.wantDeleteSent()
		if n := e.reads(); n != 4 { // t1, and the subtasks of t1, a and b
			t.Errorf("%d requests", n)
		}
	})
	large := func(e *treeEnv) {
		for i := range maxTreeReads {
			e.add(fmt.Sprintf("k%d", i), "t1")
			e.add(fmt.Sprintf("l%d", i), fmt.Sprintf("k%d", i))
		}
	}
	t.Run("many moves and a large tree", func(t *testing.T) {
		e := setup(t)
		large(e)
		pushOnce(t, e.s)
		e.wantDeleteWaits()
		if n := e.reads(); n > 2*maxTreeReads {
			t.Errorf("%d requests", n)
		}
	})
	t.Run("many moves and an error", func(t *testing.T) {
		e := setup(t)
		e.setFail("GET /tasks/b/subtasks", http.StatusInternalServerError)
		pushOnce(t, e.s)
		e.wantDeleteWaits()
		if n := e.reads(); n != 4 {
			t.Errorf("%d requests", n)
		}
	})
	for status, up := range map[int]int{http.StatusInternalServerError: 2, http.StatusForbidden: 11} {
		t.Run(fmt.Sprint("a large tree, and up from the moves ", status), func(t *testing.T) {
			e := newTreeEnv(t)
			large(e)
			deleteT1(t, e.st)
			for i := range 10 { // all under u, which cannot be read
				g := fmt.Sprintf("m%d", i)
				e.add(g, "u")
				e.cache(g, "u")
				e.failedMove(g, "")
			}
			e.setFail("GET /tasks/u", status)
			pushOnce(t, e.s)
			e.wantDeleteWaits()
			if n := e.reads(); n != maxTreeReads+up {
				t.Errorf("%d requests", n)
			}
		})
	}
	t.Run("a large tree", func(t *testing.T) {
		e := newTreeEnv(t)
		large(e)
		e.deleteThenFailedMove("c")
		pushOnce(t, e.s)
		e.wantDeleteWaits()
		e.must(e.st.RetryOp(context.Background(), opOf(t, e.st, outbox.KindSetParent).ID))
		pushOnce(t, e.s)
		pushOnce(t, e.s)
		e.wantDeleteSent()
	})
	t.Run("a large tree, a move of another", func(t *testing.T) {
		e := newTreeEnv(t)
		large(e)
		e.deleteThenFailedMove("d")
		e.setFail("GET /tasks/u", http.StatusForbidden) // up from d, not known
		pushOnce(t, e.s)
		e.wantDeleteWaits()
		e.setFail("GET /tasks/u", 0)
		pushOnce(t, e.s)
		e.wantDeleteSent()
	})
	t.Run("no subtasks", func(t *testing.T) {
		e := setup(t)
		e.mu.Lock()
		e.deleteTree("a")
		e.mu.Unlock()
		pushOnce(t, e.s)
		e.wantDeleteSent()
		if n := e.reads(); n != 1 {
			t.Errorf("%d requests, want 1", n)
		}
	})
}

// The move out is discarded, which puts c back under b: the cache cannot say whether that
// is in the tree of t1, so the push asks. It is: the delete is taken back, and told.
func TestPushTakesBackTheDeleteOfADeepSubtask(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		ctx := context.Background()
		e.deleteThenFailedMove("c")
		e.must(e.st.DiscardOp(ctx, opOf(e.t, e.st, outbox.KindSetParent).ID))
		e.setFail("GET /tasks/a/subtasks", http.StatusInternalServerError)
		e.must(push())
		e.wantDeleteWaits()
		e.setFail("GET /tasks/a/subtasks", 0)
		e.must(push())
		if !e.has("c") || opOf(e.t, e.st, outbox.KindDeleteTask) != nil {
			e.t.Fatal("the delete was sent, or is still queued")
		}
		ds, err := e.st.PendingDiscards(ctx)
		if err != nil || !slices.ContainsFunc(ds, func(d readmodel.Discard) bool { return d.TaskGID == "t1" && d.Withdrawn() }) {
			e.t.Errorf("told: %+v %v", ds, err)
		}
		// deleted again, knowing
		deleteT1(e.t, e.st)
		e.must(push())
		e.wantDeleteSent()
	})
}

// c is moved out while Asana is asked about d: the delete waits for it too.
func TestPushDeleteWaitsForAMoveMadeWhileAsking(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.deleteThenFailedMove("d")
		moved := false
		e.onRead = func(string) {
			if !moved {
				moved = true
				if err := e.st.SetParentLocal(context.Background(), "c", "", store.Position{}, now); err != nil {
					e.t.Error(err)
				}
			}
		}
		e.must(push())
		if !moved || !e.has("c") {
			e.t.Fatalf("moved: %v, Asana has c: %v", moved, e.has("c"))
		}
		e.must(push())
		pushOnce(e.t, e.s)
		pushOnce(e.t, e.s)
		e.wantDeleteSent()
		if !e.has("c") {
			e.t.Error("c went with t1")
		}
	})
}

// The user puts c back by hand, or in a place under a, which the cache cannot tell is in
// the tree of t1: nobody said it would go with it, so the delete is taken back.
func TestPushTakesBackTheDeleteWhenPutBackByHand(t *testing.T) {
	for _, to := range []string{"b", "e"} {
		eachTreePush(t, to, func(e *treeEnv, push func() error) {
			e.add("e", "a")
			e.cache("e", "a")
			setParentOf(e.t, e.st, "c", "")
			deleteT1(e.t, e.st)
			setParentOf(e.t, e.st, "c", to)
			for range 2 {
				e.must(push())
			}
			if !e.has("c") || opOf(e.t, e.st, outbox.KindDeleteTask) != nil {
				e.t.Fatalf("Asana has c: %v, left %+v", e.has("c"), opOf(e.t, e.st, outbox.KindDeleteTask))
			}
			ds, err := e.st.PendingDiscards(context.Background())
			if err != nil || !slices.ContainsFunc(ds, func(d readmodel.Discard) bool { return d.TaskGID == "t1" && d.Withdrawn() }) {
				e.t.Errorf("told: %+v %v", ds, err)
			}
		})
	}
}

// The user discards the delete while Asana is asked: the push goes on.
func TestPushGoesOnWhenTheDeleteIsDiscardedWhileAsking(t *testing.T) {
	e := newTreeEnv(t)
	ctx := context.Background()
	e.deleteThenFailedMove("c")
	e.must(e.st.DiscardOp(ctx, opOf(t, e.st, outbox.KindSetParent).ID))
	del := opOf(t, e.st, outbox.KindDeleteTask).ID
	setParentOf(t, e.st, "d", "")
	e.onRead = func(gid string) {
		if gid == "t1" {
			if err := e.st.DiscardOp(ctx, del); err != nil {
				t.Error(err)
			}
		}
	}
	pushOnce(t, e.s)
	if left, _ := e.st.ListOps(ctx); len(left) != 0 || !e.has("t1") {
		t.Errorf("left: %+v, Asana has t1: %v", left, e.has("t1"))
	}
}

// The same for the subtask of another tree: the delete goes.
func TestPushDeleteAfterADiscardedMoveOfAnotherTree(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.deleteThenFailedMove("d")
		e.must(e.st.DiscardOp(context.Background(), opOf(e.t, e.st, outbox.KindSetParent).ID))
		e.must(push())
		e.wantDeleteSent()
	})
}

// The move to a parent gone in Asana is dropped by the push: the delete is taken back in
// the same one, whose result says so.
func TestPushTellsTheDeepDeleteItTookBack(t *testing.T) {
	e := newTreeEnv(t)
	e.cache("t9", "") // (not in Asana)
	e.setFail("POST /tasks/c/setParent", http.StatusNotFound)
	setParentOf(t, e.st, "c", "t9")
	deleteT1(t, e.st)
	res := pushOnce(t, e.s)
	if !e.has("c") || !slices.ContainsFunc(res.Discarded, func(d readmodel.Discard) bool { return d.TaskGID == "t1" && d.Withdrawn() }) {
		t.Errorf("Asana has c: %v, discarded = %+v", e.has("c"), res.Discarded)
	}
}
