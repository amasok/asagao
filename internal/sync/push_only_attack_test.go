package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Sending some changes alone, under failures (Issue #331).

// queueCreateAndComment queues an unrelated name change of t3, a task made and a comment on
// it. It gives the comment's id.
func (e *onlyEnv) queueCreateAndComment() int64 {
	e.t.Helper()
	e.change("t3", "name", "選んでいない")
	g, err := e.st.CreateTaskLocal(context.Background(), store.NewTask{ProjectGID: "p1", Name: "新しい"}, now)
	e.must(err)
	e.comment(g)
	return e.last()
}

func (e *onlyEnv) count(write string) (n int) {
	for _, w := range e.writes() {
		if w == write {
			n++
		}
	}
	return n
}

// dropAnswer applies the first request of "METHOD path" and drops its connection.
func (e *onlyEnv) dropAnswer(key string) {
	base, dropped := e.ws.hook, false
	e.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if !dropped && r.Method+" "+r.URL.Path == key {
			dropped = true
			b, _ := io.ReadAll(r.Body)
			var body struct{ Data map[string]any }
			_ = json.Unmarshal(b, &body)
			e.ws.handle(httptest.NewRecorder(), r, b, body.Data)
			panic(http.ErrAbortHandler)
		}
		return base(rw, r)
	}
}

func TestAttackOnlyLostAnswerMakesOnce(t *testing.T) {
	ctx := context.Background()
	for _, key := range []string{"POST /tasks", "POST /tasks/new1/stories"} {
		for _, how := range []string{"500", "drop"} {
			t.Run(key+" "+how, func(t *testing.T) {
				e := newOnlyEnv(t)
				if how == "drop" {
					e.dropAnswer(key)
				} else {
					e.ws.setFailAfter(key, 1)
				}
				id := e.queueCreateAndComment()
				for range 3 { // the user pressing a again
					_, _ = e.s.PushOnly(ctx, []int64{id})
				}
				if e.count("POST /tasks") != 1 || e.count("POST /tasks/new1/stories") != 1 {
					t.Errorf("made more than once, or not: %q", e.writes())
				}
				if e.count("PUT /tasks/t3") != 0 {
					t.Errorf("sent one not chosen: %q", e.writes())
				}
				if left := e.left(); !slices.Equal(left, []string{"update_task t3"}) {
					t.Errorf("left %q", left)
				}
			})
		}
	}
}

// Two asagao press a at once, and a third syncs: nothing is made twice.
func TestAttackOnlyConcurrent(t *testing.T) {
	ctx := context.Background()
	for range 8 {
		e := newOnlyEnv(t)
		id := e.queueCreateAndComment()
		other, err := openStore(t, ctx, e.st.Path())
		e.must(err)
		s2 := &Syncer{API: e.s.API, Store: other, Cfg: e.s.Cfg}
		var wg stdsync.WaitGroup
		for _, run := range []func() error{
			func() error { _, err := e.s.PushOnly(ctx, []int64{id}); return err },
			func() error { _, err := s2.PushOnly(ctx, []int64{id}); return err },
			func() error { _, err := s2.Push(ctx); return err },
		} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := run(); err != nil && !errors.Is(err, ErrPushBusy) {
					t.Errorf("push: %v", err)
				}
			}()
		}
		wg.Wait()
		other.Close()
		if e.count("POST /tasks") > 1 || e.count("POST /tasks/new1/stories") > 1 || e.count("PUT /tasks/t3") > 1 {
			t.Fatalf("sent twice: %q", e.writes())
		}
	}
}

// The create the chosen comment needs does not arrive: the comment does not go, and nor
// does anything not chosen.
func TestAttackOnlyCreateDoesNotArrive(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{400, 403, 404, 429, 500, -1} {
		e := newOnlyEnv(t)
		e.fail["POST /tasks"] = status
		id := e.queueCreateAndComment()
		out, _ := e.s.PushOnly(ctx, []int64{id})
		for _, w := range e.writes() {
			if w != "POST /tasks" {
				t.Errorf("%d: Asana got %q", status, e.writes())
				break
			}
		}
		if stateOf(out, id) == readmodel.SendSent || stateOf(out, id) == "" {
			t.Errorf("%d: ops %+v", status, out.Ops)
		}
	}
}

func TestAttackOnlyOfflineAndCancelled(t *testing.T) {
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for name, c := range map[string]struct {
		ctx     context.Context
		offline bool
	}{"offline": {ctx, true}, "cancelled": {cancelled, false}} {
		e := newOnlyEnv(t)
		id := e.queueCreateAndComment()
		if c.offline {
			api := asana.NewClient(closed.Client())
			api.BaseURL, api.MaxRetries = closed.URL, 0
			e.s.API = api
		}
		out, err := e.s.PushOnly(c.ctx, []int64{id})
		if err == nil || stateOf(out, id) == readmodel.SendSent || len(e.left()) != 3 {
			t.Errorf("%s: %v %+v left %q", name, err, out, e.left())
		}
	}
}

// A copy that does not arrive keeps the later change of its source from overtaking it, though
// that change has nothing of its own to wait for.
func TestAttackOnlyCopyDoesNotArrive(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{400, 403, 500} {
		e := newOnlyEnv(t)
		_, err := e.st.DuplicateTaskLocal(ctx, "t3", "", now)
		e.must(err)
		e.change("t3", "due_on", "2026-12-25")
		e.fail["POST /tasks/t3/duplicate"] = status
		id := e.last()
		out, _ := e.s.PushOnly(ctx, []int64{id})
		if e.count("PUT /tasks/t3") != 0 || stateOf(out, id) == readmodel.SendSent {
			t.Errorf("%d: Asana got %q (%+v)", status, e.writes(), out.Ops)
		}
	}
}

// The delete queued before the move out (ids the other way round) still waits for it.
func TestAttackOnlyDeleteBeforeMoveOutByID(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{0, 403, 429, -1} {
		e := newOnlyEnv(t)
		unparentThenDelete(t, e.st)
		del := e.last()
		db, err := sql.Open("sqlite", e.st.Path())
		e.must(err)
		_, err = db.Exec(`UPDATE outbox SET id = ? WHERE kind = 'set_parent'`, del+10)
		e.must(err)
		e.must(db.Close())
		e.fail["POST /tasks/t2/setParent"] = status
		_, _ = e.s.PushOnly(ctx, []int64{del})
		want := []string{"POST /tasks/t2/setParent"}
		if status == 0 {
			want = append(want, "DELETE /tasks/t1")
		}
		if got := e.writes(); !slices.Equal(got, want) {
			t.Errorf("%d: Asana got %q, want %q", status, got, want)
		}
	}
}

// A change that needs only its own task goes on past a failed earlier one of it; one that
// cannot be taken out of its order stops.
func TestAttackOnlySectionDeleteAndTagUpdate(t *testing.T) {
	ctx := context.Background()
	queue := func(st *store.Store, kind string) (chosen int64) {
		must := func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}
		must(st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "前の変更"}, now))
		if kind == "section" {
			must(st.DeleteSectionLocal(ctx, "s2", now))
		} else {
			must(st.UpdateTagLocal(ctx, "g1", map[string]any{"name": "新名"}, now))
		}
		ops, err := st.UnsentOps(ctx)
		must(err)
		chosen = ops[len(ops)-1].ID
		must(st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, now))
		must(st.MoveTaskLocal(ctx, "t1", "p1", "s1", now))
		return chosen
	}
	writes := func(calls []string) (out []string) {
		for _, c := range calls {
			if !strings.HasPrefix(c, "GET ") {
				out = append(out, strings.Join(strings.Fields(c)[:2], " "))
			}
		}
		return out
	}
	for kind, last := range map[string]string{"section": "DELETE /sections/s2", "tag": "PUT /tags/g1"} {
		for _, failFirst := range []bool{false, true} {
			f, s, st := setupSections(t)
			id := queue(st, kind)
			if failFirst {
				f.hook = func(rw http.ResponseWriter, r *http.Request, _ map[string]any) bool {
					if r.Method == http.MethodPut && r.URL.Path == "/tasks/t1" {
						rw.WriteHeader(http.StatusForbidden)
						return true
					}
					return false
				}
			}
			out, err := s.PushOnly(ctx, []int64{id})
			got := writes(f.calls)
			switch {
			case failFirst:
				// update_task is not one that must arrive: the rest goes, as a push of all does
				if slices.Contains(got, "POST /sections/s1/addTask") {
					t.Errorf("%s: sent one not chosen: %q", kind, got)
				}
			case !slices.Contains(got, last) || slices.Contains(got, "POST /sections/s1/addTask") || len(got) != 2:
				t.Errorf("%s: Asana got %q (%+v %v)", kind, got, out, err)
			}
			if failFirst {
				// again: the failed one now blocks, and nothing more is written
				before := len(f.calls)
				ops, _ := st.UnsentOps(ctx)
				if slices.ContainsFunc(ops, func(op outbox.Op) bool { return op.ID == id }) {
					out, _ = s.PushOnly(ctx, []int64{id})
					if len(writes(f.calls[before:])) != 0 {
						t.Errorf("%s: after the failure Asana got %q (%+v)", kind, f.calls[before:], out)
					}
				}
			}
		}
	}
}

// A new option and a field added to the project go before the values that name them, and
// nothing else goes; refused, the value does not go.
func TestAttackOnlyFieldValues(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, refuse string
		queue        func(st *store.Store)
		want         []string
	}{
		{"new option", "", queueOption, []string{"POST /custom_fields/cf1/enum_options", "PUT /tasks/t1"}},
		{"new option refused", "POST /custom_fields/cf1/enum_options", queueOption, []string{"POST /custom_fields/cf1/enum_options"}},
		{"added field", "", queueField, []string{"POST /projects/p1/addCustomFieldSetting", "PUT /tasks/t1"}},
		{"added field refused", "POST /projects/p1/addCustomFieldSetting", queueField, []string{"POST /projects/p1/addCustomFieldSetting"}},
	} {
		f, s, st := setupOptions(t)
		c.queue(st)
		ops, err := st.UnsentOps(ctx)
		if err != nil {
			t.Fatal(err)
		}
		chosen := ops[len(ops)-1].ID
		// (queued after: one before it would go first, as the option and the field need all)
		if err := st.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "選んでいない"}, now); err != nil {
			t.Fatal(err)
		}
		if c.refuse != "" {
			f.status[c.refuse] = 403
		}
		_, _ = s.PushOnly(ctx, []int64{chosen})
		var got []string
		for _, call := range f.calls {
			if !strings.HasPrefix(call, "GET ") {
				got = append(got, strings.Join(strings.Fields(call)[:2], " "))
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Asana got %q, want %q", c.name, got, c.want)
		}
	}
}

func queueOption(st *store.Store) {
	ctx := context.Background()
	opt, _, err := st.AddEnumOptionLocal(ctx, "cf1", "Urgent", now)
	if err == nil {
		_, err = st.SetCustomFieldLocal(ctx, "t1", "cf1", opt, now)
	}
	if err != nil {
		panic(err)
	}
}

func queueField(st *store.Store) {
	ctx := context.Background()
	err := st.SetProjectFieldLocal(ctx, "p1", "cf3", true, now)
	if err == nil {
		_, err = st.SetCustomFieldLocal(ctx, "t1", "cf3", "メモ", now)
	}
	if err != nil {
		panic(err)
	}
}
