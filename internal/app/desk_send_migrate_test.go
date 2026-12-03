package app_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// A process started before migration 31 (an MCP server left running across the upgrade)
// sends a desk task's create: Asana makes it, then the old process's re-pointing fails on
// the desk's dropped columns, so its write is rolled back and the entry is left being
// sent. The new process checks the create in Asana, finds it and makes the desk task a
// mark of it: the task is not made twice (place design 6 章「古いプロセス」).
func TestDeskSendAfterAnOldProcessFailsOnTheDroppedColumns(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "古いプロセスが送った"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居"})
	local := out.TaskGID

	// The old process: the create sent, Asana made it…
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) != 1 {
		t.Fatalf("ops %+v", ops)
	}
	e.must(e.st.CountAttempt(e.ctx, ops[0].ID, time.Now()))
	_, err = e.st.BeginSend(e.ctx, ops[0].ID, time.Now())
	e.must(err)
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "8888", "name": "古いプロセスが送った", "_project": "p1",
		"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": ref("me"), "workspace": ref("w1")})
	// …and its re-pointing of the desk (its SQL of before migration 31) fails.
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	_, err = db.ExecContext(e.ctx, "UPDATE desk_tasks SET sent_to = ?, notes_md = '', maybe_in_asana_since = '' WHERE gid = ?", "8888", a)
	db.Close()
	if err == nil || !strings.Contains(err.Error(), "sent_to") {
		t.Fatalf("the old SQL did not fail: %v", err)
	}

	// The new process.
	e.push(true)
	r := e.record(a)
	if r.SentTo != "8888" || r.MaybeInAsanaSince != "" {
		t.Fatalf("not settled as the task Asana made: %+v (local %s, outbox %d)", r, local, e.unsent())
	}
	if n := len(e.fake.named("古いプロセスが送った")); n != 1 {
		t.Fatalf("made %d times", n)
	}
}
