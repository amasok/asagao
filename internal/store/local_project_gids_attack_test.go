package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math/rand/v2"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"modernc.org/sqlite"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the local_project_gids of the rows (Issue #319).

type fuzzTask struct {
	assignee, parent, name string
	completed, exists      bool
}

func fuzzRead(t *testing.T, s *Store, g string) fuzzTask {
	t.Helper()
	var f fuzzTask
	err := s.db.QueryRow("SELECT assignee_gid, parent_gid, name, completed FROM tasks WHERE gid = ?", g).
		Scan(&f.assignee, &f.parent, &f.name, &f.completed)
	if err == sql.ErrNoRows {
		return f
	}
	must(t, err)
	f.exists = true
	return f
}

// fuzzLinked is the oracle of linkedProjectsTx for an Asana task, from the two tables.
func fuzzLinked(t *testing.T, s *Store, g string) []string {
	t.Helper()
	var out []string
	for hop := 0; g != "" && hop < maxProjectHops; hop++ {
		ps, err := queryStrings(context.Background(), s.db, "SELECT project_gid FROM desk_links WHERE task_gid = ?", g)
		must(t, err)
		out = append(out, ps...)
		g = fuzzRead(t, s, g).parent
	}
	return slices.Compact(slices.Sorted(slices.Values(out)))
}

// Whatever is combined (assignees, parents, completing, unsent set_parent and assignee,
// listing and unlisting, gone tasks): a row of a task that is not mine before nor after
// has its local projects, those are the listings before and after, and what changed of a
// task that is mine or listed is one row. With no reference at all, the rows are only of
// my tasks and have none.
func TestAttackFuzzListedRows(t *testing.T) {
	const tasks = 12
	users := []string{"me", "u2", ""}
	for _, withLinks := range []bool{true, false} {
		for seed := range uint64(6) {
			t.Run(fmt.Sprintf("links=%v/seed=%d", withLinks, seed), func(t *testing.T) {
				r := rand.New(rand.NewPCG(seed, 319))
				s := changesStore(t)
				ctx := context.Background()
				gid := func() string { return fmt.Sprintf("x%d", r.IntN(tasks)) }
				server := map[string]model.Task{}
				var projects []string
				for i := range 3 {
					p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: fmt.Sprintf("P%d", i)}, desk.ByTUI, testNow)
					must(t, err)
					projects = append(projects, p)
				}
				// the server's parent always has a smaller number: Asana has no cycle
				mutate := func(g string) model.Task {
					m, ok := server[g]
					if !ok {
						m = model.Task{GID: g, Name: g, ModifiedAt: chNew}
					}
					var n int
					fmt.Sscanf(g, "x%d", &n)
					switch r.IntN(5) {
					case 0:
						m.Name = fmt.Sprintf("%s-%d", g, r.IntN(5))
					case 1:
						m.Completed = !m.Completed
					case 2:
						u := users[r.IntN(3)]
						if m.Assignee = nil; u != "" {
							m.Assignee = &model.Ref{GID: u}
						}
					case 3:
						if m.Parent = nil; n > 0 && r.IntN(4) > 0 {
							m.Parent = &model.Ref{GID: fmt.Sprintf("x%d", r.IntN(n))}
						}
					}
					server[g] = m
					return m
				}
				var last int64
				newRows := func() []readmodel.AsanaChange {
					page, err := s.AsanaChangesAfter(ctx, last, 0)
					must(t, err)
					if len(page.Rows) > 0 {
						last = page.Rows[len(page.Rows)-1].ID
					}
					return page.Rows
				}
				others := 0 // rows of tasks not mine: the run must reach them
				defer func() {
					if !t.Failed() && (others > 0) != withLinks {
						t.Errorf("%d rows of tasks not mine, links %v", others, withLinks)
					}
				}()
				check := func(step int, c readmodel.AsanaChange, mine bool, want []string) {
					t.Helper()
					if !mine {
						others++
					}
					if !mine && len(c.LocalProjectGIDs) == 0 {
						t.Fatalf("step %d: a row of a task not mine without local projects: %+v", step, c)
					}
					if !slices.Equal(c.LocalProjectGIDs, want) {
						t.Fatalf("step %d: local projects %v, want %v: %+v", step, c.LocalProjectGIDs, want, c)
					}
				}
				for step := range 300 {
					switch r.IntN(10) {
					case 0:
						if a, b := gid(), gid(); r.IntN(3) == 0 {
							_ = s.SetParentLocal(ctx, a, "", Position{}, testNow)
						} else {
							_ = s.SetParentLocal(ctx, a, b, Position{}, testNow)
						}
					case 1:
						_ = s.UpdateTaskLocal(ctx, gid(), map[string]any{"assignee": users[r.IntN(2)]}, testNow)
					case 2:
						if withLinks {
							_, _ = s.DeskLink(ctx, []string{gid()}, projects[r.IntN(3)], "", desk.ByTUI, testNow)
						}
					case 3:
						if withLinks {
							_, _, _ = s.DeskUnlink(ctx, []string{gid()}, "", desk.ByTUI, testNow)
						}
					case 4:
						before := map[string]fuzzTask{}
						linked := map[string][]string{}
						for i := range tasks {
							g := fmt.Sprintf("x%d", i)
							before[g], linked[g] = fuzzRead(t, s, g), fuzzLinked(t, s, g)
						}
						_, err := s.DeleteGoneTasks(ctx, []string{gid()})
						must(t, err)
						rows := map[string]int{}
						for _, c := range newRows() {
							rows[c.TaskGID]++
							check(step, c, before[c.TaskGID].assignee == "me", linked[c.TaskGID])
						}
						for g, b := range before {
							want := 0
							if b.exists && !fuzzRead(t, s, g).exists && (b.assignee == "me" || len(linked[g]) > 0) {
								want = 1
							}
							if rows[g] != want {
								t.Fatalf("step %d: %d removed rows of %s, want %d (%+v %v)", step, rows[g], g, want, b, linked[g])
							}
						}
					default:
						g := gid()
						m := mutate(g)
						before, lb := fuzzRead(t, s, g), fuzzLinked(t, s, g)
						pullMine(t, s, m)
						after, la := fuzzRead(t, s, g), fuzzLinked(t, s, g)
						fetched := ""
						if m.Assignee != nil {
							fetched = m.Assignee.GID
						}
						mine := before.assignee == "me" || after.assignee == "me" || fetched == "me"
						want := slices.Compact(slices.Sorted(slices.Values(slices.Concat(lb, la))))
						rows := newRows()
						for _, c := range rows {
							if c.TaskGID != g {
								t.Fatalf("step %d: a row of %s on the pull of %s", step, c.TaskGID, g)
							}
							check(step, c, mine, want)
						}
						changed := before.exists && (before != after)
						switch {
						case len(rows) > 1:
							t.Fatalf("step %d: rows = %+v", step, rows)
						case changed && (mine || len(want) > 0) && len(rows) != 1:
							t.Fatalf("step %d: no row for %+v -> %+v (mine %v, %v)", step, before, after, mine, want)
						case before.exists && before == after && len(rows) != 0:
							t.Fatalf("step %d: a row for nothing: %+v", step, rows)
						}
					}
				}
			})
		}
	}
}

// A local task under Asana tasks: together maxProjectHops tasks up to the listed one, and
// no more. Comments, completing and moving rows.
func TestAttackHopsAcrossLocalAndAsana(t *testing.T) {
	ctx := context.Background()
	for _, above := range []int{0, 2, 5} { // Asana tasks under the listed a0
		t.Run(fmt.Sprint(above), func(t *testing.T) {
			s := changesStore(t)
			chain := []model.Task{theirs("a0", "", "x")}
			for i := 1; i <= above; i++ {
				chain = append(chain, theirs(fmt.Sprintf("a%d", i), fmt.Sprintf("a%d", i-1), "x"))
			}
			must(t, s.UpsertTasks(ctx, chain))
			p := listIn(t, s, "窓口", "a0")
			parent := fmt.Sprintf("a%d", above)
			for depth := 1; depth <= maxProjectHops+1; depth++ {
				g, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: parent, Name: "子"}, desk.ByTUI, testNow)
				if err != nil {
					t.Logf("depth %d: %v", depth, err)
					return
				}
				parent = g
				_, err = s.DeskAddComment(ctx, g, "メモ", desk.ByTUI, testNow)
				must(t, err)
				var want []string
				if depth+above+1 <= maxProjectHops {
					want = []string{p}
				}
				if a := newestRow(t, s, desk.ActionAddComment); !slices.Equal(a.LocalProjectGIDs, want) {
					t.Errorf("%d local under %d Asana: %v, want %v", depth, above+1, a.LocalProjectGIDs, want)
				}
			}
		})
	}
}

// Parents that go round (only a broken store has them) end, for Asana and local tasks.
func TestAttackParentCycles(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{theirs("a", "", "A"), theirs("b", "a", "B")}))
	p := listIn(t, s, "窓口", "a")
	_, err := s.db.Exec("UPDATE tasks SET parent_gid = 'b' WHERE gid = 'a'")
	must(t, err)
	for _, g := range []string{"a", "b"} {
		got, err := linkedProjectsTx(ctx, s.db, g)
		must(t, err)
		if !slices.Equal(got, []string{p}) {
			t.Errorf("%s: %v", g, got)
		}
	}
	pullMine(t, s, theirs("b", "a", "renamed"))
	if got := changes(t, s); len(got) != 1 || !slices.Equal(got[0].LocalProjectGIDs, []string{p}) {
		t.Errorf("rows = %+v", got)
	}
	d1, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "a", Name: "1"}, desk.ByTUI, testNow)
	must(t, err)
	d2, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: d1, Name: "2"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.db.Exec("UPDATE desk_tasks SET parent_gid = ? WHERE gid = ?", d2, d1)
	must(t, err)
	got, err := linkedProjectsTx(ctx, s.db, d1)
	if err != nil || got != nil {
		t.Errorf("local cycle: %v %v", got, err)
	}
}

// A local task moved under a listed task has its local project; moved out of it, none.
func TestAttackLocalTaskMovedUnderAndOut(t *testing.T) {
	ctx := context.Background()
	s, p, _, _ := linkStore(t)
	other, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "別"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskLink(ctx, []string{"1301"}, p, "", desk.ByTUI, testNow)
	must(t, err)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: other, Name: "子"}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskSetParent(ctx, g, "1301", Position{}, desk.ByTUI, testNow))
	if a := newestRow(t, s, desk.ActionSetParent); !slices.Equal(a.LocalProjectGIDs, []string{p}) {
		t.Errorf("moved under: %+v", a)
	}
	must(t, s.DeskMoveTask(ctx, g, other, "", Position{}, desk.ByTUI, testNow))
	if a := newestRow(t, s, desk.ActionMoveTask); a.LocalProjectGIDs != nil {
		t.Errorf("moved out: %+v", a)
	}
}

// A local task sent under a listed Asana task: the row of where it went has the window.
func TestAttackSentUnderListedTask(t *testing.T) {
	for _, listed := range []string{"1301", "1302"} {
		t.Run(listed, func(t *testing.T) {
			ctx := context.Background()
			s, p, _, _ := linkStore(t)
			q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
			must(t, err)
			_, err = s.DeskLink(ctx, []string{listed}, p, "", desk.ByTUI, testNow)
			must(t, err)
			g, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: q, Name: "上げる"}, desk.ByTUI, testNow)
			must(t, err)
			in := sendInput(g)
			in.Target = readmodel.DeskSendTarget{Parent: "1301"}
			res, err := s.DeskSendTask(ctx, in, desk.ByTUI, testNow)
			must(t, err)
			for _, op := range allOps(t, s) {
				if op.TaskGID == res.TaskGID {
					must(t, s.CompleteCreate(ctx, op.ID, res.TaskGID, "888", nil))
				}
			}
			_, err = s.SettleDeskSends(ctx, testNow)
			must(t, err)
			rows, err := s.DeskActivity(ctx, 0, 0)
			must(t, err)
			var want []string
			if listed == "1301" {
				want = []string{p}
			}
			found := false
			for _, a := range rows {
				if a.SentTo == "888" {
					found = true
					if !slices.Equal(a.LocalProjectGIDs, want) {
						t.Errorf("row = %+v, want %v", a, want)
					}
				}
			}
			if !found {
				t.Fatalf("no row of the send: %+v", rows)
			}
		})
	}
}

// Every outcome of an approval of a task made under a listed one, and of one approval of
// several writes, has the local projects of all of them.
func TestAttackApprovalOutcomes(t *testing.T) {
	ctx := context.Background()
	want := func(t *testing.T, s *Store, action desk.Action, locals []string) {
		t.Helper()
		rows := approvalRows(t, s, apvA)
		a := rows[len(rows)-1]
		if a.Action != string(action) || !slices.Equal(a.LocalProjectGIDs, locals) {
			t.Errorf("%s: row = %+v, want local projects %v", action, a, locals)
		}
	}
	t.Run("create under", func(t *testing.T) {
		s := textFieldStore(t)
		p := listIn(t, s, "窓口", "t1")
		local, err := s.CreateTaskLocal(asQueue(apvA, "create_task"), NewTask{Name: "子", ParentGID: "t1"}, testNow)
		must(t, err)
		sealed(t, s, apvA)
		must(t, s.HoldApproval(ctx, apvA, "x"))
		want(t, s, desk.ActionApprovalHeld, []string{p})
		approveAll(t, s, apvA)
		must(t, s.FailApproval(ctx, apvA, "x"))
		want(t, s, desk.ActionApprovalFailed, []string{p})
		approveAll(t, s, apvA)
		ops := approvalOpsOf(t, s, apvA)
		must(t, s.CompleteCreate(ctx, ops[0].ID, local, "900", nil))
		_, err = s.SettleApprovals(ctx, testNow)
		must(t, err)
		want(t, s, desk.ActionApprovalSent, []string{p})
	})
	t.Run("several writes", func(t *testing.T) {
		s := textFieldStore(t)
		a, b := listIn(t, s, "A", "t1"), listIn(t, s, "B", "t2")
		q := asQueue(apvA, "update_task")
		must(t, s.UpdateTaskLocal(q, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		must(t, s.UpdateTaskLocal(q, "t2", map[string]any{"due_on": "2026-12-24"}, testNow))
		sealed(t, s, apvA)
		must(t, s.HoldApproval(ctx, apvA, "x"))
		want(t, s, desk.ActionApprovalHeld, sorted(a, b))
		approveAll(t, s, apvA)
		for _, op := range approvalOpsOf(t, s, apvA) {
			must(t, s.CompleteApprovedOp(ctx, op.ID))
		}
		_, err := s.SettleApprovals(ctx, testNow)
		must(t, err)
		want(t, s, desk.ActionApprovalSent, sorted(a, b))
	})
}

// A dropped write to a listed task's subtree has the local project: a comment on it, and
// a task made under it.
func TestAttackDroppedWritesUnderListed(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{theirs("sub", "t2", "S")}))
	p := listIn(t, s, "窓口", "t2")
	_, err := s.AddCommentLocal(ctx, "sub", "コメント", UserRef{GID: "me"}, testNow)
	must(t, err)
	_, err = s.CreateTaskLocal(ctx, NewTask{Name: "子", ParentGID: "sub"}, testNow)
	must(t, err)
	_, err = s.DiscardDeletedTask(ctx, "t2", "gone", testNow)
	must(t, err)
	got := changes(t, s)
	if len(got) != 2 {
		t.Fatalf("rows = %+v", got)
	}
	for _, c := range got {
		if c.Op != readmodel.AsanaChangeWriteDropped || !slices.Equal(c.LocalProjectGIDs, []string{p}) {
			t.Errorf("row = %+v", c)
		}
	}
}

// A store of migration 45 reads its rows without local projects after 46, and another
// account empties the record.
func TestAttackMigrate46AndAccount(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	must(t, s.SetMeGID(ctx, "me"))
	rollbackTo(t, s.db, 45)
	_, err := s.db.Exec(`INSERT INTO asana_changes(at, op, task_gid) VALUES('x', 'task_changed', 't1')`)
	must(t, err)
	_, err = s.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, name) VALUES('x', 'tui', 'add_comment', 't1', '')`)
	must(t, err)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	got := changes(t, s)
	if len(got) != 1 || got[0].LocalProjectGIDs != nil || got[0].TaskGID != "t1" {
		t.Fatalf("rows = %+v", got)
	}
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	if len(acts) != 1 || acts[0].LocalProjectGIDs != nil {
		t.Fatalf("activity = %+v", acts)
	}
	must(t, s.SetMeGID(ctx, "other"))
	if got := changes(t, s); len(got) != 0 {
		t.Fatalf("after another account: %+v", got)
	}
}

type queryLog struct {
	on      bool
	queries []string
	begins  int
}

type countConnector struct {
	safeConnector
	log *queryLog
}

func (c countConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.safeConnector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return countConn{conn.(safeConn), c.log}, nil
}

type countConn struct {
	safeConn
	log *queryLog
}

func (c countConn) note(q string) {
	if c.log.on {
		c.log.queries = append(c.log.queries, strings.Join(strings.Fields(q), " "))
	}
}

func (c countConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	c.note(q)
	return c.safeConn.QueryContext(ctx, q, a)
}

func (c countConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	c.note(q)
	return c.safeConn.ExecContext(ctx, q, a)
}

func (c countConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	c.note(q)
	return c.safeConn.PrepareContext(ctx, q)
}

func (c countConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	if c.log.on {
		c.log.begins++
	}
	return c.safeConn.BeginTx(ctx, o)
}

// With no reference at all, a pull adds one EXISTS per transaction and nothing per task.
func TestAttackPullWithoutLinksIsNotHeavier(t *testing.T) {
	ctx := context.Background()
	s := changesStore(t)
	var batch []model.Task
	for i := range 50 {
		batch = append(batch, theirs(fmt.Sprintf("n%d", i), "t1", "x"))
	}
	batch = append(batch, myTask(), othersTask())
	must(t, s.UpsertTasks(ctx, batch))
	log := &queryLog{}
	dsn := "file:" + (&url.URL{Path: s.path}).EscapedPath() + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"
	old := s.db
	s.db = sql.OpenDB(countConnector{safeConnector{dsn: dsn, drv: &sqlite.Driver{}}, log})
	t.Cleanup(func() { s.db.Close(); s.db = old })
	for i := range batch { // renamed and moved: what would look at the new parent
		batch[i].Name = "y"
		batch[i].Parent = &model.Ref{GID: "t2"}
		if batch[i].GID == "t2" {
			batch[i].Parent = nil
		}
	}
	log.on = true
	pullMine(t, s, batch...)
	log.on = false
	exists, other := 0, []string{}
	for _, q := range log.queries {
		switch {
		case q == "SELECT EXISTS(SELECT 1 FROM desk_links)":
			exists++
		case strings.Contains(q, "desk_links"), strings.Contains(q, "desk_tasks"), strings.Contains(q, "up(gid, hop) AS ( VALUES(?1, 1) UNION SELECT t.parent_gid, hop + 1 FROM up JOIN tasks t ON t.gid = up.gid WHERE t.parent_gid <> '' AND hop < ?2) SELECT DISTINCT l."):
			other = append(other, q)
		}
	}
	if log.begins == 0 || exists != log.begins || len(other) != 0 {
		t.Errorf("%d transactions, %d EXISTS, others: %q", log.begins, exists, other)
	}
}
