package mcpserver

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

func linkedProjects(t *testing.T, st *store.Store, gid string) []string {
	t.Helper()
	ps, err := st.DeskLinkedProjectsOf(context.Background(), gid)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range ps {
		out = append(out, p.GID)
	}
	return out
}

func exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// An update_task whose other changes the store refuses leaves the local projects as they
// were, whether it adds or takes off, and with approval required too.
func TestUpdateTaskRefusedLeavesLocalProjects(t *testing.T) {
	servers := map[string]func(t *testing.T) (*Server, *store.Store){
		"at once":  func(t *testing.T) (*Server, *store.Store) { st := seed(t); return deskServer(t, st), st },
		"approval": func(t *testing.T) (*Server, *store.Store) { s, st, _ := approvalServer(t); return s, st },
	}
	for name, server := range servers {
		t.Run(name, func(t *testing.T) {
			s, st := server(t)
			p, _ := linkProject(t, st)
			cs := connectAsEn(t, s, "test")
			// (t3 has no due date: the start date is refused by the write itself)
			wantError(t, cs, "update_task", map[string]any{"gid": "t3", "start_on": "2026-11-01", "add_local_projects": []string{p}})
			if got := linkedProjects(t, st, "t3"); len(got) != 0 {
				t.Errorf("listed in %v by a refused update", got)
			}
			var w WriteOutput
			mustCall(t, cs, "update_task", map[string]any{"gid": "t3", "add_local_projects": []string{p}}, &w)
			wantError(t, cs, "update_task", map[string]any{"gid": "t3", "start_on": "2026-11-01", "remove_local_projects": []string{p}})
			if got := linkedProjects(t, st, "t3"); len(got) != 1 {
				t.Errorf("taken off by a refused update: %v", got)
			}
			if n := pendingCount(t, st); n != 0 {
				t.Errorf("%d ops queued", n)
			}
			if n, _, err := st.ApprovalCounts(t.Context()); err != nil || n != 0 {
				t.Errorf("%d awaiting, %v", n, err)
			}
		})
	}
}

// A reference the store refuses (a limit) is found before the other changes are written.
func TestUpdateTaskLinkRefusedLeavesTheRest(t *testing.T) {
	st := seed(t)
	p, _ := linkProject(t, st)
	for range desk.MaxTaskLinks {
		q, err := st.DeskCreateProject(t.Context(), desk.NewProject{Name: "ほか"}, desk.ByTUI, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.DeskLink(t.Context(), []string{"t1"}, q, "", desk.ByTUI, testNow); err != nil {
			t.Fatal(err)
		}
	}
	cs := connectAsEn(t, deskServer(t, st), "test")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "name": "変えない", "add_local_projects": []string{p}}, "limit is reached")
	d, err := st.GetTask(t.Context(), "t1")
	if err != nil || d.Name != "ソファを買う" || pendingCount(t, st) != 0 {
		t.Errorf("name %q, %d ops, %v", d.Name, pendingCount(t, st), err)
	}
}

// When only the references cannot be written after the rest was, the error says that the
// rest is done.
func TestUpdateTaskLinkFailsAfterTheRest(t *testing.T) {
	st := seed(t)
	p, _ := linkProject(t, st)
	exec(t, st, `CREATE TRIGGER late BEFORE INSERT ON desk_links WHEN (SELECT count(*) FROM outbox) > 0
		BEGIN SELECT RAISE(ABORT, 'disk trouble'); END`)
	cs := connectAsEn(t, deskServer(t, st), "test")
	msg := wantError(t, cs, "update_task", map[string]any{"gid": "t1", "name": "新しい名前", "add_local_projects": []string{p}},
		"the other changes were taken (do not give them again; ", "on the next sync", "disk trouble")
	if strings.Count(msg, "disk trouble") != 1 {
		t.Errorf("error = %q", msg)
	}
	d, err := st.GetTask(t.Context(), "t1")
	if err != nil || d.Name != "新しい名前" || pendingCount(t, st) != 1 || len(linkedProjects(t, st, "t1")) != 0 {
		t.Errorf("name %q, %d ops, %v", d.Name, pendingCount(t, st), err)
	}
}
