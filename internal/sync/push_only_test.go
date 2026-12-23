package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Sending some changes alone (Issue #331, design-331.md 6 章): every request the fake Asana
// got is compared, so that nothing not chosen reaches it.

type onlyEnv struct {
	t  *testing.T
	ws *writeServer
	s  *Syncer
	st *store.Store
	// fail answers the write "METHOD path" with a status (-1: the connection drops)
	fail map[string]int
}

// newOnlyEnv has t1 with the subtask t2, and t3 and t4, in p1 (sections s1 and s2).
func newOnlyEnv(t *testing.T) *onlyEnv {
	t.Helper()
	ws, s, st := setupUnparent(t)
	e := &onlyEnv{t: t, ws: ws, s: s, st: st, fail: map[string]int{}}
	e.must(st.ReplaceSections(context.Background(), "p1", []asana.Section{{GID: "s1", Name: "S"}}))
	member := []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}
	for _, g := range []string{"t3", "t4"} {
		ws.addTask(g, g, "")
		e.must(st.UpsertTasks(context.Background(), []asana.Task{{GID: g, Name: g, Workspace: &asana.Ref{GID: "w1"}, Memberships: member}}))
	}
	ok := 0
	base := taskOpsHook(ws, &ok)
	ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if status := e.fail[r.Method+" "+r.URL.Path]; status < 0 {
			panic(http.ErrAbortHandler)
		} else if status > 0 {
			rw.WriteHeader(status)
			fmt.Fprint(rw, `{"errors":[{"message":"refused"}]}`)
			return true
		}
		if r.Method == http.MethodGet && r.URL.Path == "/projects/p1/sections" {
			fmt.Fprint(rw, `{"data":[{"gid":"s1","name":"S"}]}`)
			return true
		}
		if r.Method == http.MethodPost && r.URL.Path == "/projects/p1/sections" {
			fmt.Fprint(rw, `{"data":{"gid":"s9","name":"新しい列"}}`)
			return true
		}
		return base(rw, r)
	}
	return e
}

func (e *onlyEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *onlyEnv) change(gid, field string, v any) {
	e.t.Helper()
	e.must(e.st.UpdateTaskLocal(context.Background(), gid, map[string]any{field: v}, now))
}

func (e *onlyEnv) comment(gid string) {
	e.t.Helper()
	_, err := e.st.AddCommentLocal(context.Background(), gid, "コメント", store.UserRef{GID: "me"}, now)
	e.must(err)
}

// last is the id of the change queued last.
func (e *onlyEnv) last() (id int64) {
	e.t.Helper()
	ops, err := e.st.UnsentOps(context.Background())
	e.must(err)
	for _, op := range ops {
		id = max(id, op.ID)
	}
	return id
}

// left are the changes not in Asana, "kind task".
func (e *onlyEnv) left() []string {
	e.t.Helper()
	ops, err := e.st.UnsentOps(context.Background())
	e.must(err)
	var out []string
	for _, op := range ops {
		out = append(out, string(op.Kind)+" "+op.TaskGID)
	}
	return out
}

// writes are the requests that write, "METHOD path".
func (e *onlyEnv) writes() []string {
	e.ws.mu.Lock()
	defer e.ws.mu.Unlock()
	var out []string
	for _, c := range e.ws.calls {
		out = append(out, strings.Join(strings.Fields(c)[:2], " "))
	}
	return out
}

func (e *onlyEnv) wrote(want ...string) {
	e.t.Helper()
	if got := e.writes(); !slices.Equal(got, want) {
		e.t.Errorf("Asana got %q, want %q", got, want)
	}
}

func (e *onlyEnv) send(ids ...int64) readmodel.SendOnly {
	e.t.Helper()
	out, err := e.s.PushOnly(context.Background(), ids)
	e.must(err)
	return out
}

func stateOf(out readmodel.SendOnly, id int64) readmodel.SendState {
	for _, s := range out.Ops {
		if s.Op.ID == id {
			return s.State
		}
	}
	return ""
}

func TestPushOnlySendsTheChosenAndWhatItNeeds(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		queue func(e *onlyEnv) // the change queued last is sent alone
		wrote []string
		left  int
	}{
		{"one of two tasks", func(e *onlyEnv) { e.change("t1", "name", "x"); e.change("t3", "due_on", "2026-12-25") },
			[]string{"PUT /tasks/t3"}, 1},
		{"a comment after a create", func(e *onlyEnv) {
			e.change("t3", "name", "x")
			g, err := e.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "新しい"}, now)
			e.must(err)
			e.comment(g)
		}, []string{"POST /tasks", "POST /tasks/new1/stories"}, 1},
		{"a subtask of a task made here", func(e *onlyEnv) {
			e.change("t3", "name", "x")
			g, err := e.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "親"}, now)
			e.must(err)
			_, err = e.st.CreateTaskLocal(ctx, store.NewTask{ParentGID: g, Name: "子"}, now)
			e.must(err)
		}, []string{"POST /tasks", "POST /tasks/new1/subtasks"}, 1},
		{"a due date after a copy", func(e *onlyEnv) {
			e.change("t1", "name", "x")
			_, err := e.st.DuplicateTaskLocal(ctx, "t3", "", now)
			e.must(err)
			e.change("t3", "due_on", "2026-12-25")
		}, []string{"PUT /tasks/t1", "POST /tasks/t3/duplicate", "PUT /tasks/t3"}, 0},
		{"the delete of the parent a subtask left", func(e *onlyEnv) {
			e.must(e.st.SetParentLocal(ctx, "t2", "", store.Position{}, now))
			_, err := e.st.DeleteTaskLocal(ctx, "t1", now)
			e.must(err)
		}, []string{"POST /tasks/t2/setParent", "DELETE /tasks/t1"}, 0},
		{"a move after another", func(e *onlyEnv) {
			e.must(e.st.MoveTaskAtLocal(ctx, "t3", "p1", "s1", store.Position{After: "t4"}, now))
			e.must(e.st.MoveTaskAtLocal(ctx, "t4", "p1", "s1", store.Position{After: "t1"}, now))
		}, []string{"POST /sections/s1/addTask", "POST /sections/s1/addTask"}, 0},
		{"a move into a section made here", func(e *onlyEnv) {
			g, err := e.st.CreateSectionLocal(ctx, "p1", "新しい列", "", "", now)
			e.must(err)
			e.must(e.st.MoveTaskLocal(ctx, "t3", "p1", g, now))
		}, []string{"POST /projects/p1/sections", "POST /sections/s9/addTask"}, 0},
		{"a comment on a create moved into a section made later", func(e *onlyEnv) {
			g, err := e.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "新しい"}, now)
			e.must(err)
			s, err := e.st.CreateSectionLocal(ctx, "p1", "新しい列", "", "", now)
			e.must(err)
			e.must(e.st.MoveTaskLocal(ctx, g, "p1", s, now)) // (kept in the create)
			e.comment(g)
		}, []string{"POST /projects/p1/sections", "POST /tasks", "POST /sections/s9/addTask", "POST /tasks/new1/stories"}, 0},
		{"a tag made here", func(e *onlyEnv) {
			_, err := e.st.AddTagLocal(ctx, "t3", "", "急ぎ", now)
			e.must(err)
		}, []string{"POST /tags", "POST /tasks/t3/addTag"}, 0},
		{"a comment after a due date in conflict", func(e *onlyEnv) {
			e.change("t3", "due_on", "2026-12-25")
			e.must(e.st.MarkOpConflict(ctx, e.last(), map[string]any{"due_on": "2026-12-26"}))
			e.comment("t3")
		}, []string{"POST /tasks/t3/stories"}, 1},
		{"a due date with a failed copy before it", func(e *onlyEnv) {
			_, err := e.st.DuplicateTaskLocal(ctx, "t3", "", now)
			e.must(err)
			e.must(e.st.MarkOpFailed(ctx, e.last(), errors.New("x")))
			e.change("t3", "due_on", "2026-12-25")
		}, []string{"PUT /tasks/t3"}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newOnlyEnv(t)
			c.queue(e)
			id := e.last()
			out := e.send(id)
			e.wrote(c.wrote...)
			if stateOf(out, id) != readmodel.SendSent {
				t.Errorf("ops %+v", out.Ops)
			}
			if got := e.left(); len(got) != c.left {
				t.Errorf("left %q", got)
			}
		})
	}
}

// A move under a parent made later is kept in the move out queued before it: each of the
// two alone still arrives.
func TestPushOnlyUnderAParentMadeLater(t *testing.T) {
	ctx := context.Background()
	for _, chosen := range []outbox.Kind{outbox.KindSetParent, outbox.KindCreateTask} {
		e := newOnlyEnv(t)
		e.must(e.st.SetParentLocal(ctx, "t2", "", store.Position{}, now))
		g, err := e.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "新しい親"}, now)
		e.must(err)
		e.must(e.st.SetParentLocal(ctx, "t2", g, store.Position{}, now))
		id := opOf(t, e.st, chosen).ID
		if id > opOf(t, e.st, outbox.KindCreateTask).ID {
			t.Fatal("the move was not kept in the first one")
		}
		if out := e.send(id); stateOf(out, id) != readmodel.SendSent {
			t.Errorf("%s: %+v", chosen, out.Ops)
		}
		want := []string{"POST /tasks", "POST /tasks/t2/setParent"}
		if chosen == outbox.KindCreateTask {
			want = want[:1]
		}
		e.wrote(want...)
	}
}

// A task moved out of a section, which is then deleted, and moved on into one made later:
// the three need each other, and the delete goes last whichever is chosen.
func TestPushOnlyDeletesASectionLast(t *testing.T) {
	ctx := context.Background()
	for _, chosen := range []outbox.Kind{outbox.KindMoveTask, outbox.KindDeleteSection, outbox.KindCreateSection} {
		e := newOnlyEnv(t)
		e.must(e.st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "S"}, {GID: "s2", Name: "S2"}}))
		e.must(e.st.UpsertTasks(ctx, []asana.Task{{GID: "t3", Name: "t3", Workspace: &asana.Ref{GID: "w1"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}}}))
		base := e.ws.hook
		e.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodDelete && r.URL.Path == "/sections/s2" {
				fmt.Fprint(rw, `{"data":{}}`)
				return true
			}
			return base(rw, r)
		}
		e.must(e.st.MoveTaskLocal(ctx, "t3", "p1", "s1", now))
		e.must(e.st.DeleteSectionLocal(ctx, "s2", now))
		g, err := e.st.CreateSectionLocal(ctx, "p1", "新しい列", "", "", now)
		e.must(err)
		e.must(e.st.MoveTaskLocal(ctx, "t3", "p1", g, now))
		id := opOf(t, e.st, chosen).ID
		if out := e.send(id); stateOf(out, id) != readmodel.SendSent {
			t.Errorf("%s: %+v", chosen, out.Ops)
		}
		e.wrote("POST /projects/p1/sections", "POST /sections/s9/addTask", "DELETE /sections/s2")
	}
}

// A subtask deleted before its parent is copied is not in the copy, though a task queued
// before both was then moved under the copy: the three need each other.
func TestPushOnlyDeletesBeforeTheCopy(t *testing.T) {
	ctx := context.Background()
	for _, chosen := range []outbox.Kind{outbox.KindSetParent, outbox.KindDeleteTask, outbox.KindDuplicateTask} {
		e := newOnlyEnv(t)
		e.must(e.st.SetParentLocal(ctx, "t3", "t4", store.Position{}, now))
		_, err := e.st.DeleteTaskLocal(ctx, "t2", now)
		e.must(err)
		g, err := e.st.DuplicateTaskLocal(ctx, "t1", "", now)
		e.must(err)
		e.must(e.st.SetParentLocal(ctx, "t3", g, store.Position{}, now))
		id := opOf(t, e.st, chosen).ID
		if out := e.send(id); stateOf(out, id) != readmodel.SendSent {
			t.Errorf("%s: %+v", chosen, out.Ops)
		}
		e.wrote("DELETE /tasks/t2", "POST /tasks/t1/duplicate", "POST /tasks/t3/setParent")
	}
}

// The delete of a parent never reaches Asana while the move of its subtask out has not:
// Asana would delete the subtask too.
func TestPushOnlyDeleteStopsWhenTheMoveOutDoesNotArrive(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{400, 402, 403, 404, 500, 503, -1} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e := newOnlyEnv(t)
			e.fail["POST /tasks/t2/setParent"] = status
			unparentThenDelete(t, e.st)
			id := e.last()
			out, err := e.s.PushOnly(ctx, []int64{id})
			if deleteSent(e.ws) {
				t.Fatalf("the delete was sent: %v", e.ws.calls)
			}
			want := readmodel.SendWaiting
			if status == 404 { // (the move is dropped, and the delete with it: #341)
				want = readmodel.SendDiscarded
			}
			if stateOf(out, id) != want {
				t.Errorf("ops %+v (%v)", out.Ops, err)
			}
		})
	}
	settled := map[string]func(e *onlyEnv, id int64){
		"failed":   func(e *onlyEnv, id int64) { e.must(e.st.MarkOpFailed(ctx, id, errors.New("x"))) },
		"conflict": func(e *onlyEnv, id int64) { e.must(e.st.MarkOpConflict(ctx, id, map[string]any{"parent": "t9"})) },
	}
	for name, settle := range settled {
		t.Run(name, func(t *testing.T) {
			e := newOnlyEnv(t)
			unparentThenDelete(t, e.st)
			settle(e, opOf(t, e.st, outbox.KindSetParent).ID)
			out := e.send(e.last())
			e.wrote()
			if len(out.Blocked) != 1 || out.Blocked[0].Kind != outbox.KindSetParent {
				t.Errorf("blocked %+v", out.Blocked)
			}
		})
	}
	t.Run("awaiting approval", func(t *testing.T) {
		e := newOnlyEnv(t)
		const id = "apv_abcdefghijklmnopqrst"
		agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "set_parent"}), approval.Queue(id, "mcp:x", "set_parent"))
		e.must(e.st.SetParentLocal(agent, "t2", "", store.Position{}, now))
		e.must(e.st.SealApproval(ctx, id, now))
		_, err := e.st.DeleteTaskLocal(ctx, "t1", now)
		e.must(err)
		out := e.send(e.last())
		e.wrote()
		if len(out.Blocked) != 1 {
			t.Errorf("blocked %+v", out.Blocked)
		}
	})
}

// A change to what is gone in Asana leaves the outbox without arriving.
func TestPushOnlyGoneIsNotSent(t *testing.T) {
	e := newOnlyEnv(t)
	e.change("t3", "due_on", "2026-12-25")
	delete(e.ws.tasks, "t3")
	id := e.last()
	out := e.send(id)
	if stateOf(out, id) != readmodel.SendDiscarded || len(out.Ops[0].Discards) == 0 || out.Sent != 0 {
		t.Errorf("%+v", out)
	}
	if again := e.send(id); stateOf(again, id) != readmodel.SendGone {
		t.Errorf("a change no longer queued: %+v", again.Ops)
	}
}

// What is queued while it sends goes too (its process was told so); what was queued before
// it does not.
func TestPushOnlySendsWhatIsQueuedMeanwhile(t *testing.T) {
	e := newOnlyEnv(t)
	e.change("t1", "name", "前から")
	e.change("t3", "due_on", "2026-12-25")
	id, base, queued := e.last(), e.ws.hook, false
	e.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && !queued {
			queued = true
			e.change("t4", "name", "途中で")
		}
		return base(rw, r)
	}
	out := e.send(id)
	e.wrote("PUT /tasks/t3", "PUT /tasks/t4")
	if out.Sent != 2 || out.Remaining != 1 || len(out.Ops) != 1 {
		t.Errorf("%+v", out)
	}
}

// Marks of notifications go in one request in a push of all: not when one is chosen, nor
// when Asana refuses it.
func TestPushOnlyMarksOneNotification(t *testing.T) {
	for _, status := range []int{200, 403} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ws, s, st, path := unreadableWorld(t)
			var bodies []string
			ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
				if !strings.HasPrefix(r.URL.Path, "/users/me/notifications/mark") {
					return false
				}
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(b))
				rw.WriteHeader(status)
				fmt.Fprint(rw, map[int]string{200: `{"data":{"failed_gids":[]}}`, 403: `{"errors":[{"message":"no"}]}`}[status])
				return true
			}
			one := queueRaw(t, path, "mark_notification", "n1", `{"workspace":"w1","name":"a","read":true}`, "pending", false)
			two := queueRaw(t, path, "mark_notification", "n2", `{"workspace":"w1","name":"b","read":true}`, "pending", false)
			out, err := s.PushOnly(context.Background(), []int64{one})
			if err != nil {
				t.Fatal(err)
			}
			if len(bodies) != 1 || strings.Contains(bodies[0], "n2") {
				t.Errorf("Asana got %q", bodies)
			}
			want := map[int]readmodel.SendState{200: readmodel.SendSent, 403: readmodel.SendDiscarded}[status]
			if stateOf(out, one) != want {
				t.Errorf("ops %+v", out.Ops)
			}
			if _, err := st.GetOp(context.Background(), two); err != nil {
				t.Errorf("the other mark: %v", err)
			}
		})
	}
}

// One push at a time: while another process sends, nothing is.
func TestPushOnlyIsExclusive(t *testing.T) {
	e := newOnlyEnv(t)
	e.change("t3", "due_on", "2026-12-25")
	other, err := openStore(t, context.Background(), e.st.Path())
	e.must(err)
	defer other.Close()
	unlock, err := other.TryLockPush()
	e.must(err)
	defer unlock()
	if out, err := e.s.PushOnly(context.Background(), []int64{e.last()}); !errors.Is(err, ErrPushBusy) || !out.Busy {
		t.Errorf("%+v %v", out, err)
	}
	e.wrote()
}

// The connection drops in the middle: what arrived is told, the rest is still queued.
func TestPushOnlyCutOff(t *testing.T) {
	e := newOnlyEnv(t)
	e.change("t3", "due_on", "2026-12-25")
	first := e.last()
	e.change("t4", "due_on", "2026-12-25")
	second := e.last()
	e.change("t1", "name", "x")
	e.fail["PUT /tasks/t4"] = -1
	out, _ := e.s.PushOnly(context.Background(), []int64{first, second})
	if stateOf(out, first) != readmodel.SendSent || stateOf(out, second) != readmodel.SendWaiting {
		t.Errorf("ops %+v", out.Ops)
	}
	if slices.Contains(e.writes(), "PUT /tasks/t1") {
		t.Errorf("sent one not chosen: %q", e.writes())
	}
}
