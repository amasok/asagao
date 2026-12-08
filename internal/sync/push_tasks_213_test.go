package sync

import (
	"context"
	"reflect"
	"testing"
	"time"

	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// Issue #213: branches of push_tasks.go no test went through, where a mistake changes the
// due date in Asana or blocks (or lets through) the user's edit.

func TestWithDue213(t *testing.T) {
	dueAt := time.Date(2026, 12, 10, 15, 30, 0, 0, time.FixedZone("JST", 9*3600))
	for _, c := range []struct {
		name   string
		fields map[string]any
		server model.Task
		want   map[string]any
	}{
		{"no start date: as it is", map[string]any{"name": "x"}, model.Task{DueOn: "2026-12-10"},
			map[string]any{"name": "x"}},
		{"due_on given: as it is", map[string]any{"start_on": "2026-12-01", "due_on": "2026-12-09"}, model.Task{DueOn: "2026-12-10"},
			map[string]any{"start_on": "2026-12-01", "due_on": "2026-12-09"}},
		{"due_at given: as it is, no due_on added", map[string]any{"start_on": "2026-12-01", "due_at": "2026-12-09T00:00:00Z"}, model.Task{DueOn: "2026-12-10"},
			map[string]any{"start_on": "2026-12-01", "due_at": "2026-12-09T00:00:00Z"}},
		{"server due_at sent as it is, in UTC", map[string]any{"start_on": "2026-12-01"}, model.Task{DueAt: &dueAt},
			map[string]any{"start_on": "2026-12-01", "due_at": "2026-12-10T06:30:00Z"}},
		{"server due_on", map[string]any{"start_on": "2026-12-01"}, model.Task{DueOn: "2026-12-10"},
			map[string]any{"start_on": "2026-12-01", "due_on": "2026-12-10"}},
		{"clearing a start date Asana does not have: nothing", map[string]any{"start_on": nil}, model.Task{},
			map[string]any{}},
		{"clearing a start date Asana has, no due: due_on null", map[string]any{"start_on": nil}, model.Task{StartOn: "2026-12-01"},
			map[string]any{"start_on": nil, "due_on": nil}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := withDue(c.fields, &c.server); !reflect.DeepEqual(got, c.want) {
				t.Errorf("withDue = %v; want %v", got, c.want)
			}
		})
	}
}

// The due day of a task due at a time is its local day.
func TestStartOnBlockedByDueAt213(t *testing.T) {
	due := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	server := &model.Task{DueAt: &due}
	for _, c := range []struct {
		start   string
		blocked bool
	}{
		{"2026-12-09", false},
		{"2026-12-10", false},
		{"2026-12-11", true},
	} {
		start := c.start
		got := startOnBlocked(outbox.UpdateTask{StartOn: &start}, server)
		if (got != "") != c.blocked {
			t.Errorf("start %s, due at %v: %q; blocked want %v", c.start, due, got, c.blocked)
		}
	}
	// A zero due_at is no due date.
	start := "2026-12-01"
	zero := time.Time{}
	if got := startOnBlocked(outbox.UpdateTask{StartOn: &start}, &model.Task{DueAt: &zero}); got == "" {
		t.Error("a zero due_at was taken as a due date")
	}
	if got := serverDueDay(&model.Task{DueOn: "2026-12-05", DueAt: &due}); got != "2026-12-05" {
		t.Errorf("serverDueDay with both = %q; want due_on", got)
	}
}

// An entry of a task whose create failed (still local:…) is a 404 without asking Asana
// (the Pusher has no API: a request would panic), so it is dropped as gone, not sent.
func TestPushOfLocalTaskIsGone213(t *testing.T) {
	_, _, _, st := setupPush(t)
	ctx := context.Background()
	local, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "作れなかった", ProjectGID: "p1"}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := &Pusher{Store: st}
	op := outbox.Op{ID: 999, TaskGID: local}
	for name, err := range map[string]error{
		"move":   p.pushMove(ctx, op, outbox.MoveTask{Project: "p1", Section: "s1"}),
		"delete": p.pushDelete(ctx, op, outbox.DeleteTask{}),
		// the parent is local: the task is real, its new parent's create failed
		"set_parent": p.pushSetParent(ctx, outbox.Op{ID: 999, TaskGID: "t1"}, outbox.SetParent{Parent: local}),
	} {
		if !isNotFound(err) {
			t.Errorf("%s: %v; want a 404", name, err)
		}
	}
	if _, err := p.pushUpdate(ctx, op, outbox.UpdateTask{}); !isNotFound(err) {
		t.Errorf("update: %v; want a 404", err)
	}
	if _, err := p.pushCreate(ctx, op, outbox.CreateTask{Name: "子", Parent: local}); !isNotFound(err) {
		t.Errorf("create under a local parent: %v; want a 404", err)
	}
}

// A field not fetched (a partial task) is not compared: its zero value is not a conflict.
func TestUpdateConflictsPartial213(t *testing.T) {
	approved, name := "approved", "new"
	op := outbox.Op{Base: map[string]any{"approval_status": "pending", "name": "old"}}
	p := outbox.UpdateTask{ApprovalStatus: &approved, Name: &name}
	server := &model.Task{Name: "old", ApprovalStatus: "", Partial: true}
	if got := updateConflicts(op, p, server); got != nil {
		t.Errorf("partial task: conflicts %v; want none", got)
	}
	// Fetched in full, the same value is a change in Asana: a conflict.
	server.Partial = false
	server.ApprovalStatus = "rejected"
	got := updateConflicts(op, p, server)
	if len(got) != 1 || got["approval_status"] != "rejected" {
		t.Errorf("full task: conflicts %v; want approval_status rejected", got)
	}
	// html_notes is never compared (Asana normalizes it).
	h := "<body>mine</body>"
	op.Base["html_notes"] = "<body>base</body>"
	server.HTMLNotes = "<body>theirs</body>"
	if got := updateConflicts(op, outbox.UpdateTask{HTMLNotes: &h}, server); got != nil {
		t.Errorf("html_notes: conflicts %v; want none", got)
	}
}
