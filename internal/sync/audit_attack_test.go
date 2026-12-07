package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Attack tests of the push's result lines (Issue #190 stage 3): one line per decided
// entry, none for what is only held, none for what the push rewrites itself.

// attachAudit makes st record its writes (the entry point: cli) and returns the reader.
func attachAudit(t *testing.T, st *store.Store) func() []map[string]any {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	return func() []map[string]any { return auditLines(t, path) }
}

func countOf(ls []map[string]any, event string) int {
	n := 0
	for _, l := range ls {
		if l["event"] == event {
			n++
		}
	}
	return n
}

// resultsOf returns the result lines with the given result.
func resultsOf(ls []map[string]any, result string) []map[string]any {
	var out []map[string]any
	for _, l := range results(ls) {
		if l["result"] == result {
			out = append(out, l)
		}
	}
	return out
}

func noteOf(l map[string]any) string {
	s, _ := l["note"].(string)
	return s
}

// An entry sent in a batch with others still gets its own sent line, once each.
func TestAuditAttackBatchOneLinePerEntry(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	gids := addBatchTasks(t, ws, st, 4)
	for _, g := range gids {
		must(t, st.UpdateTaskLocal(ctx, g, map[string]any{"name": g + "!"}, now))
	}
	queued := countOf(lines(), "queued")
	if res, err := s.Push(ctx); err != nil || res.Sent != 4 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	ls := lines()
	if got := countOf(ls, "queued"); got != queued {
		t.Fatalf("push wrote queued lines: %d -> %d", queued, got)
	}
	rs := results(ls)
	if len(rs) != 4 {
		t.Fatalf("results = %v", rs)
	}
	seenOp, seenTask := map[any]bool{}, map[string]bool{}
	for _, r := range rs {
		tg, _ := r["target"].(map[string]any)
		seenOp[r["op"]] = true
		seenTask[tg["gid"].(string)] = true
		if r["result"] != "sent" || r["by"] != "cli" || r["tool"] != "push" {
			t.Fatalf("line = %v", r)
		}
	}
	if len(seenOp) != 4 || len(seenTask) != 4 {
		t.Fatalf("ops %v tasks %v", seenOp, seenTask)
	}
}

// A batch where one request fails (4xx) gives one failed line for it and sent for the rest.
func TestAuditAttackBatchOneFailed(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	gids := addBatchTasks(t, ws, st, 3)
	for _, g := range gids {
		must(t, st.UpdateTaskLocal(ctx, g, map[string]any{"name": g + "!"}, now))
	}
	delete(ws.tasks, "b2") // gone in Asana: its request answers 404
	_, _ = s.Push(ctx)
	rs := results(lines())
	sent, disc := resultsOf(lines(), "sent"), resultsOf(lines(), "discarded")
	if len(rs) != 3 || len(sent) != 2 || len(disc) != 1 || lineReason(disc[0]) != "gone" {
		t.Fatalf("results = %v", rs)
	}
}

// Delete sent: the changes still queued for the task and its subtask go as discarded
// (superseded), one line each, and the delete itself is sent.
func TestAuditAttackDeleteSupersedesQueuedTree(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "c1", Name: "child", Workspace: &asana.Ref{GID: "w1"},
		Parent: &asana.Ref{GID: "t1"}}}))
	ws.tasks["c1"] = &serverTask{Name: "child"}
	if _, err := st.DeleteTaskLocal(ctx, "t1", now); err != nil {
		t.Fatal(err)
	}
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "late"}, now))
	must(t, st.UpdateTaskLocal(ctx, "c1", map[string]any{"name": "late child"}, now))
	ops, _ := st.ListOps(ctx)
	if len(ops) != 3 {
		t.Skipf("the store does not queue changes after a delete: %+v", ops)
	}
	_, _ = s.Push(ctx)
	ls := lines()
	rs := results(ls)
	sent, disc := resultsOf(ls, "sent"), resultsOf(ls, "discarded")
	if len(rs) != 3 || len(sent) != 1 || len(disc) != 2 {
		t.Fatalf("results = %v", rs)
	}
	for _, d := range disc {
		if lineReason(d) != "superseded" {
			t.Fatalf("line = %v", d)
		}
	}
	assertOutboxEmpty(t, st)
}

// A task deleted in Asana: its queued changes (and its subtasks') are discarded as gone,
// one line each; the check of the account in between writes none.
func TestAuditAttackDeletedTaskTreeGone(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "c1", Name: "child", Workspace: &asana.Ref{GID: "w1"},
		Parent: &asana.Ref{GID: "t1"}}}))
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "A2"}, now))
	must(t, st.UpdateTaskLocal(ctx, "c1", map[string]any{"name": "C2"}, now))
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-01"}, now))
	delete(ws.tasks, "t1")
	_, _ = s.Push(ctx)
	rs := results(lines())
	for _, r := range rs {
		if r["result"] != "discarded" || lineReason(r) != "gone" {
			t.Fatalf("line = %v", r)
		}
	}
	ops := map[any]bool{}
	for _, r := range rs {
		ops[r["op"]] = true
	}
	// t1's two changes are one entry (folded), c1's the other
	if len(rs) != 2 || len(ops) != len(rs) {
		t.Fatalf("one line per entry: %v", rs)
	}
	assertOutboxEmpty(t, st)
}

// A task deleted in Asana with another task moved under it locally: the move is discarded
// (gone) and the task goes back to its parent, keeping its own change, which is then sent:
// that change is one sent line, never a discarded one.
func TestAuditAttackDeletedTaskKeepsTheMovedBack(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "x1", Name: "other", Workspace: &asana.Ref{GID: "w1"}}}))
	ws.tasks["x1"] = &serverTask{Name: "other"}
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "A2"}, now))
	must(t, st.SetParentLocal(ctx, "x1", "t1", store.Position{}, now))
	must(t, st.UpdateTaskLocal(ctx, "x1", map[string]any{"name": "X2"}, now))
	ops, _ := st.ListOps(ctx)
	if len(ops) != 3 {
		t.Fatalf("ops = %+v", ops)
	}
	rename := ops[2].ID
	delete(ws.tasks, "t1")
	_, _ = s.Push(ctx)
	byOp := map[float64][]map[string]any{}
	for _, r := range results(lines()) {
		op, _ := r["op"].(float64)
		byOp[op] = append(byOp[op], r)
	}
	for _, id := range []int64{ops[0].ID, ops[1].ID} {
		ls := byOp[float64(id)]
		if len(ls) != 1 || ls[0]["result"] != "discarded" || lineReason(ls[0]) != "gone" {
			t.Fatalf("lines of %d = %v", id, ls)
		}
	}
	if ls := byOp[float64(rename)]; len(ls) != 1 || ls[0]["result"] != "sent" {
		t.Fatalf("lines of the kept change %d = %v", rename, ls)
	}
	if ws.tasks["x1"].Name != "X2" {
		t.Fatalf("x1 = %+v", ws.tasks["x1"])
	}
}

// What only holds an entry (offline, 429, 401) writes no result line.
func TestAuditAttackHoldsWriteNothing(t *testing.T) {
	for name, status := range map[string]int{"429": http.StatusTooManyRequests, "401": http.StatusUnauthorized} {
		t.Run(name, func(t *testing.T) {
			ws, _, s, st := setupPush(t)
			lines := attachAudit(t, st)
			ctx := asMCP(context.Background())
			must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, now))
			ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/users/me" && status == http.StatusTooManyRequests {
					return false
				}
				rw.Header().Set("Retry-After", "1")
				rw.WriteHeader(status)
				_, _ = rw.Write([]byte(`{"errors":[{"message":"no"}]}`))
				return true
			})
			_, _ = s.Push(ctx)
			if rs := results(lines()); len(rs) != 0 {
				t.Fatalf("a hold wrote %v", rs)
			}
			ws.setHook(nil)
			s.now = func() time.Time { return time.Now().Add(time.Hour) }
			if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
				t.Fatalf("push = %+v, %v", res, err)
			}
			if rs := results(lines()); len(rs) != 1 || rs[0]["result"] != "sent" {
				t.Fatalf("results = %v", rs)
			}
		})
	}
}

// A create to check that finds two lookalikes in Asana fails (ambiguous), once.
func TestAuditAttackVerifyAmbiguousFailed(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	_, _ = st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "同名"}, now)
	beginSendAll(t, st)
	ws.addTask("srv1", "同名", "p1")
	ws.addTask("srv2", "同名", "p1")
	if res, err := s.Push(ctx); err != nil || res.Failed != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "failed" || lineReason(rs[0]) != "ambiguous" {
		t.Fatalf("results = %v", rs)
	}
}

// A check Asana refuses (403) fails the entry as rejected, once.
func TestAuditAttackVerifyRejectedFailed(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	_, _ = st.AddCommentLocal(ctx, "t1", "x", store.UserRef{GID: "me"}, now)
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/tasks/t1/stories" {
			if r.Method == http.MethodPost {
				rw.WriteHeader(http.StatusBadGateway)
			} else {
				rw.WriteHeader(http.StatusForbidden)
				_, _ = rw.Write([]byte(`{"errors":[{"message":"forbidden"}]}`))
			}
			return true
		}
		return false
	})
	if res, err := s.Push(ctx); err != nil || res.Failed != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "failed" || lineReason(rs[0]) != "rejected" {
		t.Fatalf("results = %v", rs)
	}
}

// A create whose answer is lost and which cannot be looked up is held (MarkOpVerify): no
// line, until it is found; then one sent line (verified), not two.
func TestAuditAttackVerifyHeldThenSentOnce(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	_, _ = st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "確認できない"}, now)
	ws.setFailAfter("POST /tasks", 1)
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/tasks" {
			dropConnection(rw)
			return true
		}
		return false
	})
	if _, err := s.Push(ctx); err == nil {
		t.Fatal("push should fail while it cannot look up")
	}
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := s.Push(ctx); err == nil {
		t.Fatal("push should fail while it cannot look up")
	}
	if rs := results(lines()); len(rs) != 0 {
		t.Fatalf("held wrote %v", rs)
	}
	ws.setHook(nil)
	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "sent" || rs[0]["verified"] != true {
		t.Fatalf("results = %v", rs)
	}
}

// The task of an entry to check was deleted in Asana: discarded (gone) once.
func TestAuditAttackVerifyTaskDeletedGone(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	_, _ = st.AddCommentLocal(ctx, "t1", "x", store.UserRef{GID: "me"}, now)
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/tasks/t1/stories" && r.Method == http.MethodPost {
			delete(ws.tasks, "t1")
			rw.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	})
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "discarded" || lineReason(rs[0]) != "gone" {
		t.Fatalf("results = %v", rs)
	}
}

// The start date a plan does not allow, taken out of an entry that has nothing else, is
// a discarded line (withdrawn); with something else, that goes (sent) with the note.
func TestAuditAttackStartOnWithdrawn(t *testing.T) {
	t.Run("only the start date", func(t *testing.T) {
		f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10"})
		lines := attachAudit(t, st)
		ctx := asMCP(context.Background())
		s.now = func() time.Time { return now }
		f.plan402 = true
		must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-01"}, now))
		if res, err := s.Push(ctx); err != nil || len(res.Discarded) != 1 {
			t.Fatalf("push = %+v, %v", res, err)
		}
		rs := results(lines())
		if len(rs) != 1 || rs[0]["result"] != "discarded" || lineReason(rs[0]) != "withdrawn" {
			t.Fatalf("results = %v", rs)
		}
	})
	t.Run("with a name", func(t *testing.T) {
		f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "start_on": "2026-11-30"})
		lines := attachAudit(t, st)
		ctx := asMCP(context.Background())
		s.now = func() time.Time { return now }
		f.plan402 = true
		must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "詳細設計", "start_on": "2026-12-01"}, now))
		if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
			t.Fatalf("push = %+v, %v", res, err)
		}
		rs := results(lines())
		if len(rs) != 1 || rs[0]["result"] != "sent" || !strings.Contains(noteOf(rs[0]), "start date") {
			t.Fatalf("results = %v", rs)
		}
	})
}

// A start date Asana answered without keeping: the sent line, then the same entry said
// again with the note (counted once by op and queued_at).
func TestAuditAttackStartOnIgnoredNote(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "start_on": nil})
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	s.now = func() time.Time { return now }
	f.ignoreStart = true
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"start_on": "2026-12-01"}, now))
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	rs := results(lines())
	var noted []map[string]any
	for _, r := range rs {
		if r["result"] != "sent" {
			t.Fatalf("line = %v", r)
		}
		if strings.Contains(noteOf(r), "2026-12-01") {
			noted = append(noted, r)
		}
	}
	if len(noted) != 1 || len(rs) > 2 {
		t.Fatalf("results = %v", rs)
	}
	if len(rs) == 2 && (rs[0]["op"] != rs[1]["op"] || rs[0]["queued_at"] != rs[1]["queued_at"]) {
		t.Fatalf("the two lines name different entries: %v", rs)
	}
}

// A task made a milestone while its start date was set in Asana: the entry (only the
// type) is withdrawn; the other one in the batch is sent.
func TestAuditAttackMilestoneWithdrawnInBatch(t *testing.T) {
	ws, _, s, st := setupPush(t)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	gids := addBatchTasks(t, ws, st, 2)
	for _, g := range gids {
		ws.tasks[g].Subtype, ws.tasks[g].DueOn = "default_task", "2026-12-10"
		must(t, st.UpsertTasks(ctx, []asana.Task{{GID: g, Name: g, ResourceSubtype: "default_task", DueOn: "2026-12-10",
			Workspace: &asana.Ref{GID: "w1"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
		must(t, st.UpdateTaskLocal(ctx, g, map[string]any{"resource_subtype": "milestone"}, now))
	}
	ws.tasks["b1"].StartOn = "2026-12-01"
	if res, err := s.Push(ctx); err != nil || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	ls := lines()
	sent, disc := resultsOf(ls, "sent"), resultsOf(ls, "discarded")
	if len(results(ls)) != 2 || len(sent) != 1 || len(disc) != 1 || lineReason(disc[0]) != "withdrawn" {
		t.Fatalf("results = %v", results(ls))
	}
	if tg, _ := disc[0]["target"].(map[string]any); tg["gid"] != "b1" {
		t.Fatalf("withdrawn = %v", disc[0])
	}
}

// A custom type Asana does not take: alone it is withdrawn; with a name the name is sent,
// with the note; Asana applying it without saying so (402 is mapped, ignore) is sent.
func TestAuditAttackCustomTypeWithdrawn(t *testing.T) {
	for _, withName := range []bool{false, true} {
		name := "alone"
		if withName {
			name = "with a name"
		}
		t.Run(name, func(t *testing.T) {
			f, s, st, _ := setupTypes(t)
			lines := attachAudit(t, st)
			ctx := asMCP(context.Background())
			must(t, s.Puller().syncCustomTypes(ctx, "p1", "w1", false))
			f.refuse = true
			must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "custom", "custom_type": "ct1"}, time.Now()))
			if withName {
				must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "新しい名前"}, time.Now()))
			}
			if res, err := s.Push(ctx); err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
				t.Fatalf("push = %+v, %v", res, err)
			}
			rs := results(lines())
			if len(rs) != 1 {
				t.Fatalf("results = %v", rs)
			}
			if withName {
				if rs[0]["result"] != "sent" || !strings.Contains(noteOf(rs[0]), "custom type") {
					t.Fatalf("line = %v", rs[0])
				}
			} else if rs[0]["result"] != "discarded" || lineReason(rs[0]) != "withdrawn" {
				t.Fatalf("line = %v", rs[0])
			}
		})
	}
}

// A mark-read entry Asana does not allow (403): it and the others queued go as discarded
// (inbox_read_only), one line each.
func TestAuditAttackInboxReadOnly(t *testing.T) {
	f := &inboxServer{markStatus: http.StatusForbidden}
	s, st := setupInbox(t, f)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n, err := st.MarkNotificationsLocal(ctx, []string{"n2", "n1"}, true, time.Now()); err != nil || n < 1 {
		t.Fatalf("mark = %d, %v", n, err)
	}
	ops, _ := st.ListOps(ctx)
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	rs := results(lines())
	if len(rs) != len(ops) || len(ops) == 0 {
		t.Fatalf("%d entries, results = %v", len(ops), rs)
	}
	for _, r := range rs {
		if r["result"] != "discarded" || lineReason(r) != "inbox_read_only" {
			t.Fatalf("line = %v", r)
		}
	}
	assertOutboxEmpty(t, st)
}

// A mark-read sent in a Run (the pull included) is one sent line, with no queued line from
// the pull.
func TestAuditAttackRunWritesResultOnce(t *testing.T) {
	f := &inboxServer{}
	s, st := setupInbox(t, f)
	lines := attachAudit(t, st)
	ctx := asMCP(context.Background())
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkNotificationsLocal(ctx, []string{"n2"}, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	q := countOf(lines(), "queued")
	if _, err := s.Run(ctx, false); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	rs := results(ls)
	if len(rs) != 1 || rs[0]["result"] != "sent" || countOf(ls, "queued") != q {
		t.Fatalf("lines = %v", ls)
	}
}

// The push's own rewrites (a created task moved into its section, its local gid replaced
// in what follows) write no queued line, and a create with follow-ups is one sent line
// per entry.
func TestAuditAttackRewritesWriteNoQueued(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	_ = ws
	ctx := asMCP(context.Background())
	must(t, st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "Todo"}, {GID: "s2", Name: "Doing"}}))
	parent, err := st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", SectionGID: "s2", Name: "親"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskLocal(ctx, store.NewTask{ParentGID: parent, Name: "子"}, now); err != nil {
		t.Fatal(err)
	}
	must(t, st.UpdateTaskLocal(ctx, parent, map[string]any{"name": "親2"}, now))
	ops, _ := st.ListOps(ctx)
	before := countOf(lines(), "queued")
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	if got := countOf(ls, "queued"); got != before {
		t.Fatalf("push wrote %d queued lines", got-before)
	}
	seen := map[any]int{}
	for _, r := range results(ls) {
		seen[r["op"]]++
		if r["result"] != "sent" {
			t.Fatalf("line = %v", r)
		}
	}
	for _, o := range ops {
		if seen[float64(o.ID)] < 1 {
			t.Fatalf("no result for op %d (%s): %v", o.ID, o.Kind, results(ls))
		}
	}
	assertOutboxEmpty(t, st)
}

// The dry run's copy of the store (SetAudit(nil)) writes nothing, and the push through it
// still works.
func TestAuditAttackNoAuditNoLines(t *testing.T) {
	_, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, now))
	before := len(lines())
	st.SetAudit(nil)
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-21"}, now))
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(lines()); got != before {
		t.Fatalf("lines grew from %d to %d without a record", before, got)
	}
}

// No line carries a path of this machine (the file queued, the cache copy).
func TestAuditAttackNoLocalPaths(t *testing.T) {
	_, _, s, st := setupPush(t)
	ctx := asMCP(context.Background())
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	src := filepath.Join(dir, "very-secret-dir", "report.txt")
	must(t, os.MkdirAll(filepath.Dir(src), 0o755))
	must(t, os.WriteFile(src, []byte("hello"), 0o600))
	if _, err := st.UploadAttachmentLocal(ctx, "t1", src, filepath.Join(dir, "cache"), now); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	ls := auditLines(t, path)
	if len(results(ls)) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		b, _ := json.Marshal(l)
		if strings.Contains(string(b), "very-secret-dir") || strings.Contains(string(b), dir) {
			t.Fatalf("a local path in %s", b)
		}
	}
}

var _ = outbox.KindUpdateTask
