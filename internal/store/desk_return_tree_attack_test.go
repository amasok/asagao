package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the return of the tree under a refused task (Issue #472).

// dumpRows is every row of every table, but the counter of the injected fault.
func dumpRows(t *testing.T, s *Store) string {
	t.Helper()
	ctx := context.Background()
	names, err := func() ([]string, error) {
		rows, err := s.db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name <> 'fault' ORDER BY name")
		if err != nil {
			return nil, err
		}
		return scanStrings(rows)
	}()
	must(t, err)
	var b strings.Builder
	for _, n := range names {
		rows, err := s.db.QueryContext(ctx, "SELECT * FROM "+n)
		if err != nil {
			continue // (a virtual table's)
		}
		cols, err := rows.Columns()
		must(t, err)
		var lines []string
		for rows.Next() {
			v := make([]any, len(cols))
			p := make([]any, len(cols))
			for i := range v {
				p[i] = &v[i]
			}
			must(t, rows.Scan(p...))
			lines = append(lines, fmt.Sprint(v...))
		}
		must(t, rows.Err())
		rows.Close()
		slices.Sort(lines)
		fmt.Fprintf(&b, "== %s\n%s\n", n, strings.Join(lines, "\n"))
	}
	return b.String()
}

// faultScene is a tree that makes the refusal write every kind of row.
func faultScene(t *testing.T) (*Store, Op) {
	t.Helper()
	ctx := context.Background()
	s := refusedStore(t)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "一緒に上げた子", ParentGID: parent}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(parent), desk.ByTUI, testNow)
	must(t, err)
	create := allOps(t, s)[0]
	agent := asQueue(apvA, "create_task")
	a := under(t, s, agent, create.TaskGID, NewTask{Name: "AI の子"})
	_, err = s.AddCommentLocal(agent, a, "AI のコメント", UserRef{GID: "me"}, testNow)
	must(t, err)
	sealed(t, s, apvA)
	b := under(t, s, ctx, create.TaskGID, NewTask{Name: "子", AssigneeGID: "u1"})
	under(t, s, ctx, b, NewTask{Name: "孫"})
	_, err = s.AddTagLocal(ctx, b, "g1", "", testNow)
	must(t, err)
	execT(t, s, "INSERT INTO task_custom_fields(task_gid, field_gid) VALUES(?, 'cf1')", b)
	_, err = s.SetCustomFieldLocal(ctx, b, "cf1", "o1", testNow)
	must(t, err)
	_, err = s.AddCommentLocal(ctx, create.TaskGID, "親へ", UserRef{GID: "me"}, testNow)
	must(t, err)
	moveTo(t, s, b, "t2")
	moveTo(t, s, "t1a", create.TaskGID)
	_, err = s.DuplicateTaskLocal(ctx, "t1a", "写し", testNow)
	must(t, err)
	return s, create
}

// A failure of any single write, of any table, leaves every table as it was.
func TestAttackRefusedTreeFailsAtEveryWrite(t *testing.T) {
	failsAtEveryWrite(t, faultScene, func(s *Store, create Op) error {
		_, _, err := s.DiscardRejectedSend(context.Background(), create.ID, "400", testNow.Add(time.Hour))
		return err
	})
}

// failsAtEveryWrite does do in scene with each of its writes failing, one after the other.
func failsAtEveryWrite(t *testing.T, scene func(*testing.T) (*Store, Op), do func(*Store, Op) error) {
	for _, table := range []string{"desk_tasks", "desk_comments", "desk_field_values", "desk_activity", "discarded_changes",
		"outbox", "approvals", "tasks", "sync_state", "stories"} {
		for _, verb := range []string{"INSERT", "UPDATE", "DELETE"} {
			t.Run(table+" "+verb, func(t *testing.T) {
				s, create := scene(t)
				execT(t, s, "CREATE TABLE fault(n INTEGER)")
				execT(t, s, "INSERT INTO fault VALUES(0)")
				execT(t, s, fmt.Sprintf(`CREATE TRIGGER broken BEFORE %s ON %s BEGIN UPDATE fault SET n = n - 1;
					SELECT RAISE(ABORT, 'broken') FROM fault WHERE n = 0; END`, verb, table))
				before := dumpRows(t, s)
				for k := 1; k < 200; k++ {
					execT(t, s, "UPDATE fault SET n = ?", k)
					err := do(s, create)
					if err == nil {
						if n := cacheStr(t, s, "SELECT n FROM fault"); n == "0" || strings.HasPrefix(n, "-") {
							t.Fatalf("write %d failed and nothing was said", k)
						}
						return // every write of this kind was tried
					}
					if !strings.Contains(err.Error(), "broken") {
						t.Fatalf("write %d: %v", k, err)
					}
					if after := dumpRows(t, s); after != before {
						t.Fatalf("write %d left a change:\n--- before\n%s\n--- after\n%s", k, before, after)
					}
				}
				t.Fatal("more than 200 writes")
			})
		}
	}
}

// The children's creates after the refusal, and the refusal told twice at once.
func TestAttackRefusedTreeToldAgain(t *testing.T) {
	ctx := context.Background()
	s, create := faultScene(t)
	var ids []int64
	for _, op := range allOps(t, s) {
		ids = append(ids, op.ID)
	}
	s2 := secondStore(t, s)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	done := make([]bool, 2)
	for i, st := range []*Store{s, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, done[i], errs[i] = st.DiscardRejectedSend(ctx, create.ID, "400", testNow.Add(time.Hour))
		}()
	}
	wg.Wait()
	ok := 0
	for i := range errs {
		if errs[i] == nil && done[i] {
			ok++
		} else if !errors.Is(errs[i], ErrNotFound) {
			t.Errorf("call %d: %v %v", i, done[i], errs[i])
		}
	}
	if ok != 1 {
		t.Errorf("%d calls handled it", ok)
	}
	after := dumpRows(t, s)
	for _, id := range ids {
		_, _, err := s.DiscardRejectedSend(ctx, id, "400", testNow.Add(2*time.Hour))
		if op := cacheStr(t, s, "SELECT count(*) FROM outbox WHERE id = ?", id); op == "0" && !errors.Is(err, ErrNotFound) {
			t.Errorf("entry %d: %v", id, err)
		}
	}
	if dumpRows(t, s) != after {
		t.Error("telling it again changed the store")
	}
}

func secondStore(t *testing.T, s *Store) *Store {
	t.Helper()
	var seq int
	var name, file string
	must(t, s.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &file))
	s2, err := Open(context.Background(), file)
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	return s2
}

// Another process writes into the tree while it is refused: each write either comes back
// (or is recorded), or is refused to its writer. Nothing is left behind, nothing twice.
func TestAttackRefusedTreeWithConcurrentWrites(t *testing.T) {
	endsAmidWrites(t, func(s *Store, create Op) { refuse(t, s, create) })
}

// endsAmidWrites ends the send of a task by end while another process writes under it.
func endsAmidWrites(t *testing.T, end func(*Store, Op)) {
	ctx := context.Background()
	for round := range 12 {
		s := refusedStore(t)
		create := sendingTask(t, s, "親")
		root := create.TaskGID
		child := under(t, s, ctx, root, NewTask{Name: "子"})
		w := secondStore(t, s)
		var tasks, comments []string
		var tags, moved int
		started := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 40 {
				if i == round*3 {
					close(started)
				}
				name := fmt.Sprintf("並行%d", i)
				switch i % 4 {
				case 0:
					if _, err := w.CreateTaskLocal(ctx, NewTask{Name: name, ParentGID: child, WorkspaceGID: "w1"}, testNow); err == nil {
						tasks = append(tasks, name)
					}
				case 1:
					if _, err := w.AddCommentLocal(ctx, child, name, UserRef{GID: "me"}, testNow); err == nil {
						comments = append(comments, name)
					}
				case 2:
					if _, err := w.AddTagLocal(ctx, root, "", name, testNow); err == nil {
						tags++
					}
				case 3:
					parent := child
					if i%8 == 7 {
						parent = "t2"
					}
					if g, err := w.CreateTaskLocal(ctx, NewTask{Name: name, ParentGID: root, WorkspaceGID: "w1"}, testNow); err == nil {
						tasks = append(tasks, name)
						if err := w.SetParentLocal(ctx, g, parent, Position{}, testNow); err == nil {
							moved++
						}
					}
				}
			}
		}()
		<-started
		end(s, create)
		wg.Wait()
		for _, n := range tasks {
			if got := cacheStr(t, s, "SELECT count(*) FROM desk_tasks WHERE name = ?", n); got != "1" {
				t.Errorf("round %d: %s desk tasks %s", round, got, n)
			}
		}
		for _, c := range comments {
			if got := cacheStr(t, s, "SELECT count(*) FROM desk_comments WHERE text_md = ?", c); got != "1" {
				t.Errorf("round %d: %s comments %s", round, got, c)
			}
		}
		if got := cacheStr(t, s, "SELECT count(*) FROM discarded_changes WHERE kind = 'add_tag'"); got != fmt.Sprint(tags) {
			t.Errorf("round %d: %s tags recorded of %d", round, got, tags)
		}
		wantNothingLocal(t, s)
		if t.Failed() {
			return
		}
	}
}

// A chain 60 deep and 600 siblings: all of them come back, and all are told.
func TestAttackRefusedTreeLarge(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	g := create.TaskGID
	for i := range 60 {
		g = under(t, s, ctx, g, NewTask{Name: fmt.Sprintf("深さ%02d", i)})
	}
	_, err := s.AddCommentLocal(ctx, g, "底のコメント", UserRef{GID: "me"}, testNow)
	must(t, err)
	for i := range 600 {
		under(t, s, ctx, create.TaskGID, NewTask{Name: fmt.Sprintf("兄弟%03d", i)})
	}
	ds := refuse(t, s, create)
	if len(ds) != 661 {
		t.Errorf("%d told", len(ds))
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM discarded_changes"); n != "661" {
		t.Errorf("%s recorded", n)
	}
	parent := deskNamed(t, s, "親")
	prev := parent.GID
	for i := range 60 {
		row := deskNamed(t, s, fmt.Sprintf("深さ%02d", i))
		if row.ParentGID != prev || row.ProjectGID != parent.ProjectGID {
			t.Fatalf("depth %d: %+v", i, row)
		}
		prev = row.GID
	}
	if v := cacheStr(t, s, "SELECT task_gid FROM desk_comments WHERE text_md = '底のコメント'"); v != prev {
		t.Errorf("the comment is on %s", v)
	}
	var names []string
	rows, err := s.db.Query("SELECT name FROM desk_tasks WHERE parent_gid = ? AND name LIKE '兄弟%' ORDER BY position, rowid", parent.GID)
	must(t, err)
	names, err = scanStrings(rows)
	must(t, err)
	if len(names) != 600 || !slices.IsSorted(names) {
		t.Errorf("%d siblings, sorted %v", len(names), slices.IsSorted(names))
	}
	wantNothingLocal(t, s)
}

// Moves over moves, some renumbered as a requeue does, some out and back.
func TestAttackRefusedTreeTwistedMoves(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	root := create.TaskGID
	a := under(t, s, ctx, root, NewTask{Name: "A"})
	b := under(t, s, ctx, a, NewTask{Name: "B"})
	c := under(t, s, ctx, b, NewTask{Name: "C"})
	first := moveTo(t, s, c, root)
	moveTo(t, s, b, c)
	moveTo(t, s, a, "t2")
	moveTo(t, s, c, a)
	moveTo(t, s, a, root)
	moveTo(t, s, b, "t1")
	moveTo(t, s, b, root)
	execT(t, s, "UPDATE outbox SET id = id + 1000 WHERE id = ?", first)
	moveTo(t, s, "t1a", c)
	moveTo(t, s, "t1a", "t2")
	moveTo(t, s, "t1a", b)
	refuse(t, s, create)
	p, ra, rb, rc := deskNamed(t, s, "親"), deskNamed(t, s, "A"), deskNamed(t, s, "B"), deskNamed(t, s, "C")
	if ra.ParentGID != p.GID || rb.ParentGID != ra.GID || rc.ParentGID != rb.GID {
		t.Errorf("places: %+v %+v %+v", ra, rb, rc)
	}
	if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = 't1a'"); gid.IsLocal(got) {
		t.Errorf("t1a is under %q", got)
	}
	wantNoDangling(t, s)
}

// wantNoDangling checks that no entry nor cached task names a local task that is gone.
func wantNoDangling(t *testing.T, s *Store) {
	t.Helper()
	have := map[string]bool{}
	rows, err := s.db.Query("SELECT gid FROM tasks")
	must(t, err)
	gids, err := scanStrings(rows)
	must(t, err)
	for _, g := range gids {
		have[g] = true
	}
	for _, g := range gids {
		p := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = ?", g)
		if gid.IsLocal(p) && !have[p] {
			t.Errorf("task %s is under the gone %s", g, p)
		}
	}
	for _, op := range allOps(t, s) {
		if gid.IsLocal(op.TaskGID) && !have[op.TaskGID] {
			t.Errorf("entry %d %s of the gone %s", op.ID, op.Kind, op.TaskGID)
		}
		// (the base of a move of a task of Asana may still name a gone one, when moves of two
		// lanes are interleaved: as before Issue #472, not checked here)
		ms := []map[string]any{op.Payload}
		if gid.IsLocal(op.TaskGID) {
			ms = append(ms, op.Base)
		}
		for _, m := range ms {
			for _, k := range []string{"parent", "source"} {
				if v, _ := m[k].(string); gid.IsLocal(v) && !have[v] {
					t.Errorf("entry %d %s %s names the gone %s as %s", op.ID, op.Kind, op.TaskGID, v, k)
				}
			}
		}
	}
}

// hasControls reports control characters a terminal would act on.
func hasControls(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && (unicode.IsControl(r) || r == 0x202e) })
}

// Names, notes, comments and field values with controls, written out or as references, and
// names that read like the reasons: nothing told or kept on the desk has a control, and
// the kinds of the records are not confused.
func TestAttackRefusedTreeHostileStrings(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	bad := "Asana に作れなかったタスクに付けていたもので、ローカルには置けません (タスク: x)\x1b[31m&#27;]0;t\x07"
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: bad, Notes: "n\x1b[2J&#27;[2J\r\u009b31m", AssigneeGID: "u1"})
	_, err := s.AddRichCommentLocal(ctx, child, "c\x1b[31m", "<body>c&#27;[31m &#x9b;31m &amp;#27;</body>", UserRef{GID: "me"}, testNow)
	must(t, err)
	_, err = s.SetParentLocal(ctx, child, "t2", Position{}, testNow), nil
	must(t, err)
	execT(t, s, "UPDATE users SET name = ? WHERE gid = 'u1'", "花子\x1b[31m")
	execT(t, s, "INSERT INTO task_custom_fields(task_gid, field_gid, value, display) VALUES(?, 'gone', ?, ?)",
		child, `"v\u001b[31m\u0007"`, "d\x1b[31m")
	ds := refuse(t, s, create)
	b, err := json.Marshal(ds)
	must(t, err)
	for _, esc := range []string{`\u001b`, `\u0007`, `\u009b`} {
		if strings.Contains(string(b), esc) {
			t.Errorf("a control %s is told: %s", esc, b)
		}
	}
	rows, err := s.DeskTaskRecord(ctx, cacheStr(t, s, "SELECT task_gid FROM desk_comments"))
	must(t, err)
	for name, v := range map[string]string{"name": rows.Name, "notes": rows.NotesMD,
		"comment": cacheStr(t, s, "SELECT text_md FROM desk_comments")} {
		if hasControls(v) {
			t.Errorf("%s = %q", name, v)
		}
	}
	for _, d := range ds {
		if d.Kind == OpSetParent && (d.NotKept() || !d.WithdrawnWhole()) {
			t.Errorf("the move is told as not kept: %+v", d)
		}
		if d.Kind == OpCreateTask && d.NotKept() {
			t.Errorf("the create is told as not kept: %+v", d)
		}
	}
}

// Only an agent's name makes an agent the writer.
func TestAttackRefusedTreeForgedWriter(t *testing.T) {
	for _, by := range []string{"tui", "system", "", "MCP:x", "me", " cli:agent"} {
		s := refusedStore(t)
		create := sendingTask(t, s, "親")
		agent := asQueue(apvA, "create_task")
		child := under(t, s, agent, create.TaskGID, NewTask{Name: "子"})
		_, err := s.AddCommentLocal(agent, child, "本文", UserRef{GID: "me"}, testNow)
		must(t, err)
		sealed(t, s, apvA)
		execT(t, s, "UPDATE approvals SET created_by = ?", by)
		refuse(t, s, create)
		if got := cacheStr(t, s, "SELECT created_by FROM desk_tasks WHERE name = '子'"); got != desk.BySystem {
			t.Errorf("by %q: task by %q", by, got)
		}
		if got := cacheStr(t, s, "SELECT created_by FROM desk_comments"); got != desk.BySystem {
			t.Errorf("by %q: comment by %q", by, got)
		}
	}
}

// Random changes (fixed seeds), then the refusal: every entry there was is on the desk, is
// recorded, or is still queued.
func TestAttackRefusedTreeAccountsForEveryEntry(t *testing.T) {
	for seed := range 60 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { accountFor(t, int64(seed)) })
	}
}

func accountFor(t *testing.T, seed int64) {
	t.Helper()
	ctx := context.Background()
	rng := rand.New(rand.NewSource(seed))
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	tree := []string{create.TaskGID}
	made := map[string]string{} // each made task's parent
	names := map[string]string{create.TaskGID: "親"}
	var comments []string
	var log []string
	src := filepath.Join(t.TempDir(), "a.txt")
	must(t, os.WriteFile(src, []byte("x"), 0o600))
	cache := t.TempDir()
	pick := func(l []string) string { return l[rng.Intn(len(l))] }
	for i := range 45 {
		node := pick(tree)
		c := context.Background()
		if rng.Intn(6) == 0 {
			c = asQueue(apvA, "update_task")
		}
		var err error
		k := rng.Intn(12)
		name := fmt.Sprintf("n%d", i)
		switch k {
		case 0, 1:
			var g string
			g, err = s.CreateTaskLocal(c, NewTask{Name: name, ParentGID: node, WorkspaceGID: "w1"}, testNow)
			if err == nil {
				tree = append(tree, g)
				made[g], names[g] = node, name
			}
		case 2:
			_, err = s.AddCommentLocal(c, node, name, UserRef{GID: "me"}, testNow.Add(time.Duration(i)*time.Second))
			if err == nil {
				comments = append(comments, name)
			}
		case 3:
			err = s.SetParentLocal(c, node, pick(append([]string{"t2", "", "t1"}, tree...)), Position{}, testNow)
		case 4:
			err = s.SetParentLocal(c, pick([]string{"t1a", "t1c"}), pick(append([]string{"t2", "", "t1"}, tree...)), Position{}, testNow)
		case 5:
			_, err = s.DuplicateTaskLocal(c, pick([]string{"t1a", "t1c"}), "写し"+name, testNow)
		case 6:
			_, err = s.AddTagLocal(c, node, "g1", "", testNow)
		case 7:
			err = s.SetFollowerLocal(c, node, "u3", rng.Intn(3) > 0, testNow)
		case 8:
			_, err = s.AddTimeEntryLocal(c, node, 5, "2027-01-01", UserRef{GID: "me"}, testNow)
		case 9:
			_, err = s.UploadAttachmentLocal(c, node, src, cache, testNow)
		case 10:
			err = s.UpdateTaskLocal(c, node, map[string]any{"completed": rng.Intn(2) == 0, "due_on": "2027-01-1" + fmt.Sprint(rng.Intn(10))}, testNow)
		case 11:
			err = s.UpdateTaskLocal(c, node, map[string]any{"liked": true, "assignee": pick([]string{"u1", "me", ""})}, testNow)
		}
		log = append(log, fmt.Sprintf("%d kind %d %s %v", i, k, names[node], err))
	}
	if cacheStr(t, s, "SELECT count(*) FROM approvals WHERE id = ?", apvA) != "0" {
		sealed(t, s, apvA)
	}
	type was struct {
		done bool
		due  string
	}
	values := map[string]was{}
	for _, g := range tree {
		var v was
		must(t, s.db.QueryRow("SELECT completed, due_on FROM tasks WHERE gid = ?", g).Scan(&v.done, &v.due))
		values[g] = v
	}
	// what the desk cannot hold of a task: another's assignee and a like
	var others, likes []string
	for _, g := range tree {
		if cacheStr(t, s, "SELECT COALESCE(assignee_gid, '') FROM tasks WHERE gid = ?", g) == "u1" {
			others = append(others, g)
		}
		if cacheStr(t, s, "SELECT liked FROM tasks WHERE gid = ?", g) == "1" {
			likes = append(likes, g)
		}
	}
	before := allOps(t, s)
	ds, handled, err := s.DiscardRejectedSend(ctx, create.ID, "400", testNow.Add(time.Hour))
	if err != nil || !handled {
		t.Fatalf("refusal: %v %v\n%s", handled, err, strings.Join(log, "\n"))
	}
	defer func() {
		if t.Failed() {
			t.Log(strings.Join(log, "\n"))
		}
	}()
	desks := map[string]readmodel.DeskTaskRow{}
	for _, g := range tree {
		row := deskNamed(t, s, names[g])
		desks[g] = row
		if row.Completed != values[g].done || row.DueOn != values[g].due {
			t.Errorf("%s: done %v due %q, was %+v", names[g], row.Completed, row.DueOn, values[g])
		}
	}
	for g, p := range made {
		if desks[g].ParentGID != desks[p].GID {
			t.Errorf("%s is not where it was made (%s)", names[g], names[p])
		}
	}
	for _, c := range comments {
		if n := cacheStr(t, s, "SELECT count(*) FROM desk_comments WHERE text_md = ?", c); n != "1" {
			t.Errorf("%s comments %s", n, c)
		}
	}
	told := func(g, key string) bool {
		return slices.ContainsFunc(ds, func(d Discard) bool { _, ok := d.Payload[key]; return d.TaskGID == g && d.NotKept() && ok })
	}
	for _, g := range others {
		if !told(g, "assignee") {
			t.Errorf("the assignee of %s is not told", names[g])
		}
	}
	for _, g := range likes {
		if !told(g, "liked") {
			t.Errorf("the like of %s is not told", names[g])
		}
	}
	left := map[int64]bool{}
	for _, op := range allOps(t, s) {
		left[op.ID] = true
	}
	recorded := map[string]int{}
	for _, d := range ds {
		recorded[string(d.Kind)+" "+d.TaskGID]++
	}
	wanted := map[string]int{}
	for _, op := range before {
		if left[op.ID] {
			if slices.Contains(tree, op.TaskGID) {
				t.Errorf("entry %s of %s is still queued", op.Kind, names[op.TaskGID])
			}
			continue
		}
		switch op.Kind {
		case outbox.KindAddComment, outbox.KindUpdateTask, outbox.KindSetCustomField:
		default:
			wanted[string(op.Kind)+" "+op.TaskGID]++
		}
	}
	for k, n := range wanted {
		if recorded[k] < n {
			t.Errorf("%d entries %q dropped, %d recorded", n, k, recorded[k])
		}
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM tasks WHERE gid LIKE 'local:%' AND gid NOT IN (SELECT task_gid FROM outbox)"); n != "0" {
		t.Errorf("%s local tasks with no entry", n)
	}
	if n := cacheStr(t, s, `SELECT count(*) FROM approvals a WHERE sealed_at <> '' AND state IN ('awaiting', 'held')
		AND NOT EXISTS (SELECT 1 FROM outbox WHERE approval_id = a.id)`); n != "0" {
		t.Errorf("%s empty approvals left", n)
	}
	wantNoDangling(t, s)
	if t.Failed() {
		for _, x := range []struct {
			when string
			ops  []Op
		}{{"before", before}, {"after", allOps(t, s)}} {
			for _, op := range x.ops {
				if op.Kind == OpSetParent && !gid.IsLocal(op.TaskGID) {
					t.Logf("%s %d %s -> %v base %v state %s apv %s", x.when, op.ID, op.TaskGID, op.Payload["parent"], op.Base["parent"], op.State, op.ApprovalID)
				}
			}
		}
		t.Log("tree", tree)
	}
}
