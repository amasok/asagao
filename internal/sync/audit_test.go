package sync

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// auditPush is setupPush with the store recording its writes (the process's entry point:
// cli); lines reads the record.
func auditPush(t *testing.T) (*writeServer, *Syncer, *store.Store, func() []map[string]any) {
	t.Helper()
	ws, _, s, st := setupPush(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	return ws, s, st, func() []map[string]any { return auditLines(t, path) }
}

func auditLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

// results are the result lines of ls.
func results(ls []map[string]any) []map[string]any {
	var out []map[string]any
	for _, l := range ls {
		if l["event"] == "result" {
			out = append(out, l)
		}
	}
	return out
}

func asMCP(ctx context.Context) context.Context {
	// an agent's entry point decides at each call whether its writes wait (Issue #246): off
	return approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:claude-code", Tool: "update_task"}), approval.Off())
}

func lineReason(l map[string]any) any {
	r, _ := l["reason"].(map[string]any)
	return r["code"]
}

// A sent change is one result line: by the process that pushed (not who queued it), the
// tool push, the attempts, what it changed; the push writes no queued line of its own.
func TestAuditPushSentLine(t *testing.T) {
	_, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, now))
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	ls := lines()
	if len(ls) != 2 || ls[0]["event"] != "queued" {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[1]
	if l["event"] != "result" || l["result"] != "sent" || l["by"] != "cli" || l["tool"] != "push" ||
		l["attempts"] != float64(1) || l["op"] != ls[0]["op"] || l["queued_at"] != ls[0]["queued_at"] || l["verified"] != nil {
		t.Fatalf("line = %v", l)
	}
	cs, _ := l["changes"].(map[string]any)
	if c, _ := cs["due_on"].(map[string]any); c["after"] != "2026-11-20" {
		t.Fatalf("changes = %v", cs)
	}
}

// A conflict is a conflict line; kept local and pushed again, a sent line.
func TestAuditPushConflictThenSent(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "C"}, now))
	ws.tasks["t1"].Name = "B"
	if res, err := s.Push(ctx); err != nil || res.Conflicts != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "conflict" {
		t.Fatalf("results = %v", rs)
	}
	ops, _ := st.ListOps(ctx)
	must(t, st.ResolveKeepLocal(ctx, ops[0].ID))
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	rs = results(lines())
	if len(rs) != 2 || rs[1]["result"] != "sent" {
		t.Fatalf("results = %v", rs)
	}
}

// Offline, nothing is decided and nothing is written; the next push writes the one line.
func TestAuditPushOfflineWritesNothingUntilSent(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, now))
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/users/me" {
			return false
		}
		hj, _ := rw.(http.Hijacker)
		c, _, _ := hj.Hijack()
		c.Close()
		return true
	})
	if _, err := s.Push(ctx); err == nil {
		t.Fatal("push should fail offline")
	}
	if rs := results(lines()); len(rs) != 0 {
		t.Fatalf("offline wrote %v", rs)
	}
	ws.setHook(nil)
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	if rs := results(lines()); len(rs) != 1 || rs[0]["result"] != "sent" {
		t.Fatalf("results = %v", rs)
	}
}

// A created task is sent under Asana's gid (local_gid: the one it was queued with); a
// create whose answer was lost is written once, when the check (right after) finds it
// (verified).
func TestAuditPushCreateVerified(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	local, err := st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "届いたかも"}, now)
	if err != nil {
		t.Fatal(err)
	}
	ws.setFailAfter("POST /tasks", 1) // created, but the answer is lost
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "sent" || rs[0]["verified"] != true {
		t.Fatalf("results = %v", rs)
	}
	tg, _ := rs[0]["target"].(map[string]any)
	if tg["local_gid"] != local || tg["gid"] == local || tg["gid"] == "" {
		t.Fatalf("target = %v", tg)
	}
}

// crashStore completes no create, and stops the push there: as if the process died
// between the line and the store.
type crashStore struct {
	*store.Store
	die func()
}

func (c crashStore) CompleteCreate(context.Context, int64, string, string, *outbox.MoveTarget) error {
	if c.die != nil {
		c.die()
	}
	return errors.New("the process died")
}

// The line is written before the store completes the entry: a process that dies between
// them leaves the entry to check, and the next push writes one more sent line (verified)
// of the same op and queued_at. Twice, never none.
func TestAuditPushCrashWritesTwiceNeverNone(t *testing.T) {
	_, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	if _, err := st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "落ちた"}, now); err != nil {
		t.Fatal(err)
	}
	p := s.Pusher()
	dying, die := context.WithCancel(ctx)
	p.Store = withAudit(crashStore{st, die})
	_, _ = p.Push(dying)
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "sent" {
		t.Fatalf("results = %v", rs)
	}
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	rs = results(lines())
	if len(rs) != 2 || rs[1]["result"] != "sent" || rs[1]["verified"] != true ||
		rs[1]["op"] != rs[0]["op"] || rs[1]["queued_at"] != rs[0]["queued_at"] {
		t.Fatalf("results = %v", rs)
	}
	assertOutboxEmpty(t, st)
}

// A change to a task deleted in Asana is discarded (gone); one Asana refuses fails
// (rejected).
func TestAuditPushGoneAndRejected(t *testing.T) {
	ws, s, st, lines := auditPush(t)
	ctx := asMCP(context.Background())
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, now))
	ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut {
			rw.WriteHeader(http.StatusForbidden)
			_, _ = rw.Write([]byte(`{"errors":[{"message":"not yours"}]}`))
			return true
		}
		return false
	})
	_, _ = s.Push(ctx)
	rs := results(lines())
	if len(rs) != 1 || rs[0]["result"] != "failed" || lineReason(rs[0]) != "rejected" {
		t.Fatalf("results = %v", rs)
	}

	ws.setHook(nil)
	ops, _ := st.ListOps(ctx)
	must(t, st.RetryOp(ctx, ops[0].ID))
	delete(ws.tasks, "t1")
	_, _ = s.Push(ctx)
	rs = results(lines())
	if len(rs) != 2 || rs[1]["result"] != "discarded" || lineReason(rs[1]) != "gone" {
		t.Fatalf("results = %v", rs)
	}
}

// A store without a record (a dry run's copy) writes nothing, and is not wrapped twice.
func TestAuditWrapOnce(t *testing.T) {
	_, _, _, st := setupPush(t)
	w := withAudit(st)
	if withAudit(w) != w {
		t.Fatal("wrapped twice")
	}
	if _, ok := withAudit(crashStore{Store: st}).(*auditedPushStore); !ok {
		t.Fatal("a store giving the record is wrapped")
	}
}
