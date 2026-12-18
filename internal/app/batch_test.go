package app_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
)

// A batch of an agent's writes (Issue #294 段 1, tasks.md 1.6・1.8): app.Batch over a real
// store, with an agent's context whose writes wait for approval or not.

const batchID = "apv_bbbbbbbbbbbbbbbbbbbb"

type batchEnv struct {
	t    *testing.T
	path string
	st   *store.Store
	uc   *app.UseCases
	now  time.Time
}

func newBatchEnv(t *testing.T) *batchEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}, {GID: "w2", Name: "WS2"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.UpsertProjects(ctx, "w2", []asana.Project{{GID: "p2", Name: "P2", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "A"}}))
	in := func(p string) []asana.Membership {
		return []asana.Membership{{Project: &asana.Ref{GID: p}, Section: &asana.Ref{GID: "s1"}}}
	}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ログイン", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"}, Memberships: in("p1")},
		{GID: "t2", Name: "画面", Workspace: &asana.Ref{GID: "w1"}, Memberships: in("p1")},
		{GID: "t3", Name: "子", Workspace: &asana.Ref{GID: "w1"}, Parent: &asana.Ref{GID: "t1"}},
		{GID: "x1", Name: "別", Workspace: &asana.Ref{GID: "w2"}},
	}))
	uc := app.NewUseCases(app.Ports{Tasks: st, Comments: st, Relations: st, Sections: st, TaskOps: st, Desk: st,
		Approvals: st, ApprovalDecisions: st, Batches: st}, richtext.Converter{})
	return &batchEnv{t: t, path: path, st: st, uc: uc, now: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)}
}

// agent is an agent's context (mcp:x) whose writes wait for approval batchID (queue), or
// not.
func agent(queue bool) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "write_batch"})
	if queue {
		return approval.WithDecision(ctx, approval.Queue(batchID, "mcp:x", "write_batch"))
	}
	return approval.WithDecision(ctx, approval.Off())
}

func (e *batchEnv) run(ctx context.Context, in app.BatchInput) (app.BatchResult, error) {
	e.t.Helper()
	return e.uc.Batch(func() time.Time { return e.now }, nil).Run(ctx, in)
}

func w(op, ref string, args map[string]any) app.BatchWrite {
	return app.BatchWrite{Op: op, Ref: ref, Args: args}
}

func fiveWrites() []app.BatchWrite {
	return []app.BatchWrite{
		w("create_task", "m1", map[string]any{"name": "v1.0", "project": "p1", "resource_subtype": "milestone", "due_on": "2026-12-26"}),
		w("set_parent", "", map[string]any{"gid": "t1", "parent": "$m1"}),
		w("set_parent", "", map[string]any{"gid": "t2", "parent": "$m1"}),
		w("update_task", "", map[string]any{"gid": "t1", "due_on": "2026-12-24"}),
		w("add_comment", "", map[string]any{"gid": "t1", "text": "v1.0 に入れました"}),
	}
}

// outboxCount is how many entries the outbox has, an approval's or not, and how many local
// tasks the cache has.
func (e *batchEnv) outboxCount() int {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	var n, local int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM outbox), (SELECT count(*) FROM tasks WHERE gid LIKE 'local:%')").Scan(&n, &local); err != nil {
		e.t.Fatal(err)
	}
	return n + local
}

// Five writes waiting for approval are one approval of five entries, built, with the reason
// kept and each entry's write remembered (design.md 7 章 1, 2c).
func TestBatchQueuesOneApproval(t *testing.T) {
	e := newBatchEnv(t)
	ctx := agent(true)
	res, err := e.run(ctx, app.BatchInput{Writes: fiveWrites(), Reason: "  v1.0 にまとめます\n期日は #120 に合わせました  "})
	if err != nil {
		t.Fatal(err)
	}
	if res.ApprovalID != batchID || !res.ReasonKept || len(res.Writes) != 5 {
		t.Fatalf("res = %+v", res)
	}
	for i, wr := range res.Writes {
		if wr.N != i+1 || len(wr.Seqs) != 1 || wr.Seqs[0] != i+1 {
			t.Errorf("write %d = %+v", i+1, wr)
		}
	}
	if !strings.HasPrefix(res.Writes[0].GID, "local:") || res.Writes[0].Ref != "m1" {
		t.Errorf("create = %+v", res.Writes[0])
	}
	if err := e.st.SealApproval(context.Background(), batchID, e.now); err != nil {
		t.Fatal(err)
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Building != approval.BuildDone || len(rec.Ops) != 5 || rec.Rationale != "v1.0 にまとめます\n期日は #120 に合わせました" {
		t.Fatalf("record = building %d, %d ops, rationale %q", rec.Building, len(rec.Ops), rec.Rationale)
	}
	if !strings.Contains(rec.Summary, "ほか") {
		t.Errorf("summary = %q, want ほか N 件", rec.Summary)
	}
	d, err := e.uc.ApprovalReads(func() time.Time { return e.now }).Show(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Rationale == "" || d.EditedBy != nil {
		t.Errorf("show = rationale %q, edited %v", d.Rationale, d.EditedBy)
	}
	for i, op := range d.Ops {
		if op.InputN != i+1 {
			t.Errorf("op %d input_n = %d", op.Seq, op.InputN)
		}
	}
	items, err := e.uc.ApprovalReads(func() time.Time { return e.now }).List(context.Background(), false)
	if err != nil || len(items) != 1 || items[0].Ops != 5 || !items[0].HasRationale || items[0].Edited {
		t.Fatalf("list = %+v, %v", items, err)
	}
}

// A write refused before anything is written leaves nothing (design.md 7 章 2, 3).
func TestBatchRefusedBeforeWriting(t *testing.T) {
	cases := map[string]func([]app.BatchWrite) []app.BatchWrite{
		"bad date": func(ws []app.BatchWrite) []app.BatchWrite {
			ws[2].Args["insert_before"] = "nowhere"
			return ws
		},
		"undefined ref": func(ws []app.BatchWrite) []app.BatchWrite {
			ws[1].Args["parent"] = "$m2"
			return ws
		},
		"ref used before it is made": func(ws []app.BatchWrite) []app.BatchWrite {
			return append([]app.BatchWrite{w("add_comment", "", map[string]any{"gid": "$m1", "text": "x"})}, ws...)
		},
		"ref twice": func(ws []app.BatchWrite) []app.BatchWrite {
			return append(ws, w("create_task", "m1", map[string]any{"name": "again", "project": "p1"}))
		},
		"milestone start": func(ws []app.BatchWrite) []app.BatchWrite {
			return append(ws, w("update_task", "", map[string]any{"gid": "$m1", "start_on": "2026-12-20"}))
		},
		"other workspace": func(ws []app.BatchWrite) []app.BatchWrite {
			return append(ws, w("set_parent", "", map[string]any{"gid": "x1", "parent": "$m1"}))
		},
		"desk": func(ws []app.BatchWrite) []app.BatchWrite {
			return append(ws, w("add_comment", "", map[string]any{"gid": "desk:abc", "text": "x"}))
		},
		"a tool's own dry_run": func(ws []app.BatchWrite) []app.BatchWrite {
			ws[3].Args["dry_run"] = true
			return ws
		},
		"unknown key": func(ws []app.BatchWrite) []app.BatchWrite {
			ws[3].Args["tags"] = []any{"x"}
			return ws
		},
		"project by name": func(ws []app.BatchWrite) []app.BatchWrite {
			ws[0].Args["project"] = "P"
			return ws
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			e := newBatchEnv(t)
			_, err := e.run(agent(true), app.BatchInput{Writes: edit(fiveWrites())})
			var be *app.BatchError
			if !errors.As(err, &be) {
				t.Fatalf("err = %v, want a BatchError", err)
			}
			if n := e.outboxCount(); n != 0 {
				t.Errorf("outbox = %d entries", n)
			}
			if _, err := e.st.GetApprovalRecord(context.Background(), batchID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("approval = %v", err)
			}
		})
	}
}

// 51 writes are refused, as are a reason too long or with a control character.
func TestBatchBounds(t *testing.T) {
	e := newBatchEnv(t)
	var many []app.BatchWrite
	for range approval.MaxBatch + 1 {
		many = append(many, w("add_comment", "", map[string]any{"gid": "t1", "text": "x"}))
	}
	if _, err := e.run(agent(true), app.BatchInput{Writes: many}); err == nil {
		t.Error("51 writes were taken")
	}
	for _, r := range []string{strings.Repeat("あ", 2001), strings.Repeat("a\n", 20) + "a", "a\x1bb", "a\u0085b", "a\xffb"} {
		if _, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: r}); err == nil {
			t.Errorf("reason %q was taken", r)
		}
	}
	if n := e.outboxCount(); n != 0 {
		t.Errorf("outbox = %d entries", n)
	}
}

// A write refused once some are queued takes all of them back: nothing is left, the cache
// is as it was, and the ID is never made again (design.md 7 章 2).
func TestBatchRefusedWhileWritingTakesAllBack(t *testing.T) {
	e := newBatchEnv(t)
	ws := fiveWrites()
	// t3 is t1's child: making t1 t3's child is a loop, found only when it is written
	ws = append(ws, w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"}))
	_, err := e.run(agent(true), app.BatchInput{Writes: ws, Reason: "r"})
	var be *app.BatchError
	if !errors.As(err, &be) || be.N != 6 {
		t.Fatalf("err = %v", err)
	}
	if n := e.outboxCount(); n != 0 {
		t.Errorf("outbox = %d entries", n)
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil || rec.State != approval.StateAbandoned {
		t.Fatalf("approval = %+v, %v", rec, err)
	}
	task, err := e.st.GetTask(context.Background(), "t1")
	if err != nil || task.DueOn != "2026-12-20" {
		t.Errorf("t1 = %+v, %v", task, err)
	}
	// the same call writing on is refused: the ID is not made again
	if err := e.st.UpdateTaskLocal(agent(true), "t2", map[string]any{"name": "x"}, e.now); !errors.Is(err, approval.ErrSealed) {
		t.Errorf("a write after it was taken back = %v", err)
	}
	items, _ := e.uc.ApprovalReads(func() time.Time { return e.now }).List(context.Background(), true)
	if len(items) != 1 || items[0].State != approval.StateAbandoned {
		t.Errorf("list --all = %+v", items)
	}
}

// Not waiting for approval, the writes are written up to the one refused; the answer says
// which were and the gids made by their refs (design.md 7 章 4).
func TestBatchOffWritesUpToTheRefused(t *testing.T) {
	e := newBatchEnv(t)
	ws := fiveWrites()[:2]
	ws = append(ws, w("set_parent", "", map[string]any{"gid": "t1", "parent": "t3"}), fiveWrites()[4])
	res, err := e.run(agent(false), app.BatchInput{Writes: ws, Reason: "not kept"})
	if err == nil {
		t.Fatal("no error")
	}
	if res.ApprovalID != "" || res.ReasonKept || len(res.Writes) != 4 {
		t.Fatalf("res = %+v", res)
	}
	if !*res.Writes[0].Done || !strings.HasPrefix(res.Writes[0].GID, "local:") || res.Writes[0].Ref != "m1" {
		t.Errorf("write 1 = %+v", res.Writes[0])
	}
	if *res.Writes[2].Done || res.Writes[2].Error == "" || *res.Writes[3].Done {
		t.Errorf("writes 3, 4 = %+v %+v", res.Writes[2], res.Writes[3])
	}
}

// A dry run writes nothing and plans each write.
func TestBatchDryRun(t *testing.T) {
	e := newBatchEnv(t)
	res, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || len(res.Writes) != 5 || res.Writes[1].GID != "t1" || res.Writes[0].GID != "$m1" {
		t.Fatalf("res = %+v", res)
	}
	if n := e.outboxCount(); n != 0 {
		t.Errorf("outbox = %d entries", n)
	}
}

// The entry point's check sees every write, and one it refuses leaves nothing.
func TestBatchAllow(t *testing.T) {
	e := newBatchEnv(t)
	var seen []string
	_, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Allow: func(c app.BatchCheck) error {
		seen = append(seen, c.Op)
		if c.Op == "add_comment" {
			return errors.New("not allowed")
		}
		return nil
	}})
	var be *app.BatchError
	if !errors.As(err, &be) || be.N != 5 || len(seen) != 5 {
		t.Fatalf("err = %v, seen %v", err, seen)
	}
	if n := e.outboxCount(); n != 0 {
		t.Errorf("outbox = %d entries", n)
	}
}
