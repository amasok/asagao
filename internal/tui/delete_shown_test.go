package tui

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// A delete of one thing takes no more than its question said: with a subtask (a task of the
// project) made since, nothing is deleted, and asking again says how many go now.
func TestDeleteNoMoreThanAsked(t *testing.T) {
	t.Parallel()
	late := "あとから足した"
	for name, c := range map[string]struct {
		open   func(h *harness) // asks
		asked  string           // in the question asked again
		add    func(t *testing.T, st *store.Store, task, memo string)
		reason string
	}{
		"a local task": {
			open: func(h *harness) {
				h.openDeskProject("作業メモ")
				h.selectTaskNamed("#123 を直す手順")
				h.key("d")
			},
			asked: "サブタスク 3 件", reason: "サブタスクが増えていた",
			add: func(t *testing.T, st *store.Store, task, _ string) {
				newDeskWriter(t, st, "mcp:claude", testNow).task(desk.NewTask{ParentGID: task, Name: late})
			},
		},
		"a local project": {
			open: func(h *harness) {
				h.openDeskProject("作業メモ")
				h.run(h.m.deleteLocalProject())
			},
			asked: "5 件", reason: "タスクが増えていた",
			add: func(t *testing.T, st *store.Store, _, memo string) {
				newDeskWriter(t, st, "mcp:claude", testNow).task(desk.NewTask{ProjectGID: memo, Name: late})
			},
		},
		"a subtask in the local tab": {
			open: func(h *harness) {
				h.selectTaskNamed("ソファを買う")
				h.openLocal()
				h.key("g", "d")
			},
			asked: "サブタスク 1 件", reason: "サブタスクが増えていた",
			add: func(t *testing.T, st *store.Store, _, _ string) {
				ai := newDeskWriter(t, st, "mcp:claude", testNow)
				a, err := st.DeskAnchored(context.Background(), "t1", 0)
				if err != nil || len(a.Subtasks) != 1 {
					t.Fatal(a, err)
				}
				ai.task(desk.NewTask{ParentGID: a.Subtasks[0].GID, Name: late})
			},
		},
		"an Asana task": {
			open: func(h *harness) {
				h.selectTaskNamed("ソファを買う")
				h.key("d")
			},
			asked: "サブタスク", reason: "サブタスクが増えていた",
			add: func(t *testing.T, st *store.Store, _, _ string) {
				sub := asana.Task{GID: "late", Name: late, Parent: &asana.Ref{GID: "t1"}, CreatedAt: testNow, ModifiedAt: testNow}
				if err := st.UpsertTasks(context.Background(), []asana.Task{sub}); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := fixtureStore(t)
			memo, task := deskNotes(t, st)
			newDeskWriter(t, st, desk.ByTUI, testNow).task(desk.NewTask{ParentGID: "t1", Name: "ローカルのサブタスク"})
			h := deskHarness(t, st, 160, 40)
			db, err := sql.Open("sqlite", st.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			count := func() (n int) { // what is there: a delete, made or queued, makes it less
				t.Helper()
				if err := db.QueryRow(`SELECT (SELECT count(*) FROM desk_projects) + (SELECT count(*) FROM desk_tasks)
					- (SELECT count(*) FROM outbox)`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			c.open(h)
			if h.m.picker == nil {
				t.Fatalf("not asked; status %q\n%s", h.m.status, h.screen())
			}
			c.add(t, st, task, memo)
			before := count()
			h.key("j", "enter")
			if n := count(); n != before {
				t.Errorf("deleted with one that was not asked about: %d rows, had %d", n, before)
			}
			if !strings.Contains(h.m.status, c.reason) {
				t.Errorf("status %q", h.m.status)
			}
			h.reload()
			c.open(h)
			if h.m.picker == nil || !strings.Contains(h.m.picker.title+strings.Join(h.m.picker.body, "\n"), c.asked) {
				t.Fatalf("asked again: %+v; status %q", h.m.picker, h.m.status)
			}
			h.key("j", "enter")
			if n := count(); n >= before {
				t.Errorf("not deleted when asked again: %d rows; status %q", n, h.m.status)
			}
		})
	}
}
