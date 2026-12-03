package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// openTwo opens the same file through two stores (two connections pools, as two
// processes would).
func openTwo(t *testing.T) (*Store, *Store) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	newFile(t, path)
	a, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { a.Close() })
	b, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { b.Close() })
	return a, b
}

// Two connections write the desk at once: every write lands, the rev counts them all.
func TestAttackDeskTwoConnectionsWriteAtOnce(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	p, err := a.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	r0, err := a.DeskRev(ctx)
	must(t, err)
	const n = 25
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < n; j++ {
				_, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: fmt.Sprintf("t%d-%d", i, j)}, desk.ByTUI, testNow)
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("a write failed: %v", err)
		}
	}
	ts, err := a.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: p})
	must(t, err)
	if len(ts) != 2*n {
		t.Fatalf("%d tasks, want %d", len(ts), 2*n)
	}
	if r1, _ := b.DeskRev(ctx); r1 != r0+2*n {
		t.Fatalf("rev %d → %d, want +%d", r0, r1, 2*n)
	}
	seen := map[int64]bool{}
	rows, err := a.DeskExport(ctx)
	must(t, err)
	for _, tk := range rows.Tasks {
		if seen[tk.Position] {
			t.Fatalf("two tasks at position %v", tk.Position)
		}
		seen[tk.Position] = true
	}
}

// A delete races with creating a subtask under what is deleted: either the subtask is in
// what was kept, or its creation was refused; never a subtask without its parent.
func TestAttackDeskDeleteRacesWithANewSubtask(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	for round := 0; round < 15; round++ {
		p, err := a.DeskCreateProject(ctx, desk.NewProject{Name: fmt.Sprint("p", round)}, desk.ByTUI, testNow)
		must(t, err)
		parent, err := a.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "親"}, desk.ByTUI, testNow)
		must(t, err)
		child, err := a.DeskCreateTask(ctx, desk.NewTask{ParentGID: parent, Name: "子"}, desk.ByTUI, testNow)
		must(t, err)
		var kept readmodel.DeskRows
		var wg sync.WaitGroup
		var newChild string
		var createErr, delErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, delErr = a.DeskDeleteTask(ctx, parent, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
		}()
		go func() {
			defer wg.Done()
			newChild, createErr = b.DeskCreateTask(ctx, desk.NewTask{ParentGID: child, Name: "孫"}, desk.ByTUI, testNow)
			_ = createErr
		}()
		wg.Wait()
		if delErr != nil {
			t.Fatalf("round %d: delete: %v", round, delErr)
		}
		var orphans int
		must(t, a.db.QueryRowContext(ctx, `SELECT count(*) FROM desk_tasks t WHERE t.parent_gid <> ''
			AND NOT EXISTS (SELECT 1 FROM desk_tasks p WHERE p.gid = t.parent_gid)`).Scan(&orphans))
		if orphans != 0 {
			t.Fatalf("round %d: %d subtasks lost their parent (created %q, err %v)", round, orphans, newChild, createErr)
		}
		if createErr == nil {
			in := false
			for _, tk := range kept.Tasks {
				in = in || tk.GID == newChild
			}
			var still int
			must(t, a.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_tasks WHERE gid = ?", newChild).Scan(&still))
			if !in && still == 0 {
				t.Fatalf("round %d: the new subtask %s was deleted without being kept", round, newChild)
			}
		}
	}
}

// Same for a project: a task made in a project being deleted is kept, or refused; and a
// comment added to a task being deleted likewise.
func TestAttackDeskProjectDeleteRacesWithNewTasksAndComments(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	for round := 0; round < 15; round++ {
		p, err := a.DeskCreateProject(ctx, desk.NewProject{Name: fmt.Sprint("p", round)}, desk.ByTUI, testNow)
		must(t, err)
		first, err := a.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "既存"}, desk.ByTUI, testNow)
		must(t, err)
		var kept readmodel.DeskRows
		var wg sync.WaitGroup
		var newTask, newComment string
		var tErr, cErr error
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, _ = a.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
		}()
		go func() {
			defer wg.Done()
			newTask, tErr = b.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "新規"}, desk.ByTUI, testNow)
		}()
		go func() {
			defer wg.Done()
			newComment, cErr = b.DeskAddComment(ctx, first, "メモ", desk.ByTUI, testNow)
		}()
		wg.Wait()
		var bad int
		must(t, a.db.QueryRowContext(ctx, `SELECT
		  (SELECT count(*) FROM desk_tasks t WHERE t.project_gid <> '' AND NOT EXISTS (SELECT 1 FROM desk_projects p WHERE p.gid = t.project_gid))
		+ (SELECT count(*) FROM desk_sections s WHERE NOT EXISTS (SELECT 1 FROM desk_projects p WHERE p.gid = s.project_gid))
		+ (SELECT count(*) FROM desk_comments c WHERE NOT EXISTS (SELECT 1 FROM desk_tasks t WHERE t.gid = c.task_gid))`).Scan(&bad))
		if bad != 0 {
			t.Fatalf("round %d: %d rows lost what they belong to (task err %v, comment err %v)", round, bad, tErr, cErr)
		}
		if len(kept.Projects) == 1 { // the delete won
			inKept := func(g string) bool {
				for _, tk := range kept.Tasks {
					if tk.GID == g {
						return true
					}
				}
				for _, c := range kept.Comments {
					if c.GID == g {
						return true
					}
				}
				return false
			}
			for _, g := range []string{newTask, newComment} {
				if g == "" {
					continue
				}
				var n int
				must(t, a.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM desk_tasks WHERE gid = ?) + (SELECT count(*) FROM desk_comments WHERE gid = ?)`, g, g).Scan(&n))
				if n == 0 && !inKept(g) {
					t.Fatalf("round %d: %s was deleted without being kept", round, g)
				}
			}
		}
	}
}

// What a failed keep leaves: the rows, the activity and the rev are as they were.
func TestAttackDeskFailedKeepChangesNothing(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	fillDesk(t, s)
	before := takeDeskSnapshot(t, s)
	rev, _ := s.DeskRev(ctx)
	acts, _ := s.DeskActivity(ctx, 0, 0)
	rows, err := s.DeskExport(ctx)
	must(t, err)
	boom := errors.New("disk full")
	for _, p := range rows.Projects {
		if _, err := s.DeskDeleteProject(ctx, p.GID, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return boom }); !errors.Is(err, boom) && !errors.Is(err, ErrDeskSending) {
			t.Fatalf("project %s: %v", p.GID, err)
		}
	}
	for _, tk := range rows.Tasks {
		if _, err := s.DeskDeleteTask(ctx, tk.GID, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return boom }); err == nil {
			// being sent: refused as well, either way nothing may change
			t.Fatalf("task %s: deleted although keep failed", tk.GID)
		}
	}
	for _, c := range rows.Comments {
		if _, err := s.DeskDeleteComment(ctx, c.GID, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return boom }); err == nil {
			t.Fatalf("comment %s: deleted although keep failed", c.GID)
		}
	}
	checkDeskKept(t, s, before, "a failed keep")
	if r, _ := s.DeskRev(ctx); r != rev {
		t.Fatalf("rev %d → %d", rev, r)
	}
	if after, _ := s.DeskActivity(ctx, 0, 0); len(after) != len(acts) {
		t.Fatalf("activity %d → %d", len(acts), len(after))
	}
}

// The cache clearing paths from a second connection while the desk is written: the desk
// tables are never touched, and a reset from one connection keeps what the other wrote.
func TestAttackDeskSurvivesAResetFromAnotherConnection(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	fillDesk(t, a)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = a.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprint("w", i)}, desk.ByTUI, testNow)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			_, _ = b.ResetUpTo(ctx, AnyUnsent, testNow)
			_ = b.PruneProjects(ctx, "w1", nil)
			_ = b.PruneWorkspaces(ctx, nil)
			_, _ = b.PruneTasks(ctx, map[string]bool{})
		}
	}()
	wg.Wait()
	ts, err := a.DeskTasks(ctx, readmodel.TaskFilter{})
	must(t, err)
	if len(ts) < 3+10 {
		t.Fatalf("%d desk tasks left, want at least %d: %v", len(ts), 13, deskTitles(ts))
	}
}

// Moves and parents that would break the shape of the desk are refused, and a refusal
// changes nothing.
func TestAttackDeskShapeIsKept(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p1, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p1"}, desk.ByTUI, testNow)
	must(t, err)
	p2, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p2"}, desk.ByTUI, testNow)
	must(t, err)
	sec2, err := s.DeskCreateSection(ctx, p2, "他", Position{}, desk.ByTUI, testNow)
	must(t, err)
	a, _ := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p1, Name: "a"}, desk.ByTUI, testNow)
	a1, _ := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "a1"}, desk.ByTUI, testNow)
	a11, _ := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a1, Name: "a11"}, desk.ByTUI, testNow)
	b, _ := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p2, Name: "b"}, desk.ByTUI, testNow)
	before := takeDeskSnapshot(t, s)
	for name, f := range map[string]func() error{
		"parent itself":           func() error { return s.DeskSetParent(ctx, a, a, Position{}, desk.ByTUI, testNow) },
		"parent a child":          func() error { return s.DeskSetParent(ctx, a, a1, Position{}, desk.ByTUI, testNow) },
		"parent a grandchild":     func() error { return s.DeskSetParent(ctx, a, a11, Position{}, desk.ByTUI, testNow) },
		"parent not a local task": func() error { return s.DeskSetParent(ctx, a, "1209", Position{}, desk.ByTUI, testNow) },
		"parent missing":          func() error { return s.DeskSetParent(ctx, a, "desk:0000000000000000", Position{}, desk.ByTUI, testNow) },
		"move next to itself":     func() error { return s.DeskMoveTask(ctx, a, p1, "", Position{Before: a}, desk.ByTUI, testNow) },
		"move next to a stranger": func() error { return s.DeskMoveTask(ctx, a, p1, "", Position{After: b}, desk.ByTUI, testNow) },
		"move next to nothing":    func() error { return s.DeskMoveTask(ctx, a, p1, "", Position{Before: "x"}, desk.ByTUI, testNow) },
		"section of another project": func() error {
			return s.DeskMoveTask(ctx, a, p1, sec2, Position{}, desk.ByTUI, testNow)
		},
		"project that is not there": func() error {
			return s.DeskMoveTask(ctx, a, "desk:0000000000000000", "", Position{}, desk.ByTUI, testNow)
		},
		"an Asana project":       func() error { return s.DeskMoveTask(ctx, a, "p1", "", Position{}, desk.ByTUI, testNow) },
		"a task as a project":    func() error { return s.DeskMoveTask(ctx, a, b, "", Position{}, desk.ByTUI, testNow) },
		"a subtask in a section": func() error { return s.DeskMoveTask(ctx, a1, p1, "", Position{Before: a11}, desk.ByTUI, testNow) },
		"create under a stranger": func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "x", Name: "x"}, desk.ByTUI, testNow)
			return err
		},
		"create in a section of another project": func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p1, SectionGID: sec2, Name: "x"}, desk.ByTUI, testNow)
			return err
		},
		"empty name": func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "  "}, desk.ByTUI, testNow)
			return err
		},
		"bad date": func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", DueOn: "2026-13-45"}, desk.ByTUI, testNow)
			return err
		},
		"comment on nothing": func() error {
			_, err := s.DeskAddComment(ctx, "desk:0000000000000000", "x", desk.ByTUI, testNow)
			return err
		},
		"empty comment": func() error { _, err := s.DeskAddComment(ctx, a, " \n", desk.ByTUI, testNow); return err },
		"section delete with tasks": func() error {
			d, _ := s.DeskTask(ctx, a)
			return s.DeskDeleteSection(ctx, d.Memberships[0].SectionGID, desk.ByTUI, testNow)
		},
	} {
		if err := f(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	checkDeskKept(t, s, before, "refused writes")
	// every parent chain ends at a top-level task in the same project
	rows, err := s.DeskExport(ctx)
	must(t, err)
	byGID := map[string]readmodel.DeskTaskRow{}
	for _, tk := range rows.Tasks {
		byGID[tk.GID] = tk
	}
	for _, tk := range rows.Tasks {
		for hops, cur := 0, tk; cur.ParentGID != ""; hops++ {
			par, ok := byGID[cur.ParentGID]
			if !ok || hops > 10 || par.ProjectGID != tk.ProjectGID {
				t.Fatalf("task %s: broken chain at %s", tk.Name, cur.ParentGID)
			}
			cur = par
		}
	}
}

// Moving a task with subtasks to another project takes them along, and a subtask moved
// with MoveTask comes out as a top-level task (not left with a parent in another project).
func TestAttackDeskMovingKeepsTheTree(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p1, _ := s.DeskCreateProject(ctx, desk.NewProject{Name: "p1"}, desk.ByTUI, testNow)
	p2, _ := s.DeskCreateProject(ctx, desk.NewProject{Name: "p2"}, desk.ByTUI, testNow)
	a, _ := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p1, Name: "a"}, desk.ByTUI, testNow)
	a1, _ := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "a1"}, desk.ByTUI, testNow)
	a11, _ := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a1, Name: "a11"}, desk.ByTUI, testNow)
	must(t, s.DeskMoveTask(ctx, a, p2, "", Position{}, desk.ByTUI, testNow))
	for _, g := range []string{a, a1, a11} {
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if r.ProjectGID != p2 {
			t.Fatalf("%s stayed in %s", r.Name, r.ProjectGID)
		}
	}
	must(t, s.DeskMoveTask(ctx, a1, p1, "", Position{}, desk.ByTUI, testNow))
	r1, _ := s.DeskTaskRecord(ctx, a1)
	r11, _ := s.DeskTaskRecord(ctx, a11)
	if r1.ParentGID != "" || r1.ProjectGID != p1 || r1.SectionGID == "" || r11.ProjectGID != p1 || r11.ParentGID != a1 {
		t.Fatalf("a1 %+v / a11 %+v", r1, r11)
	}
	ts := mustDeskTasks(t, s, readmodel.TaskFilter{ProjectGID: p1})
	if len(ts) != 1 || ts[0].GID != a1 {
		t.Fatalf("p1 shows %v", deskTitles(ts))
	}
}

// A search is for the text, not for a pattern: % _ and \ are only themselves.
func TestAttackDeskSearchIsNotAPattern(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	for _, n := range []string{"a_b", "axb", "100%", "1000", `c\d`, "cd", "O'Reilly", `x"y`} {
		_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: n}, desk.ByTUI, testNow)
		must(t, err)
	}
	for q, want := range map[string]int{"a_b": 1, "%": 1, "_": 1, `\`: 1, "100%": 1, "O'Reilly": 1, `x"y`: 1, "'; DROP TABLE desk_tasks; --": 0} {
		got := mustDeskTasks(t, s, readmodel.TaskFilter{Query: q})
		if len(got) != want {
			t.Errorf("search %q found %v, want %d", q, deskTitles(got), want)
		}
	}
	if n := len(mustDeskTasks(t, s, readmodel.TaskFilter{})); n != 8 {
		t.Fatalf("%d tasks left", n)
	}
}
