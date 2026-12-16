package store

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local-only data stays as it is through everything that clears the cache (Issue #99,
// design.md 5 章 "消えないこと"): this checks it by running them, which catches a table name
// built from parts that the string check of archtest cannot see.

// deskSnapshot is every row of the desk tables (but the activity, which only grows).
type deskSnapshot struct {
	Rows readmodel.DeskRows
	Meta map[string]string
}

func takeDeskSnapshot(t *testing.T, s *Store) deskSnapshot {
	t.Helper()
	ctx := context.Background()
	var snap deskSnapshot
	var err error
	snap.Rows.Projects, err = deskRows(ctx, s.db, scanDeskProject, "SELECT "+deskProjectColumns+" FROM desk_projects ORDER BY gid")
	must(t, err)
	snap.Rows.Sections, err = deskRows(ctx, s.db, scanDeskSection, "SELECT "+deskSectionColumns+" FROM desk_sections ORDER BY gid")
	must(t, err)
	snap.Rows.Tasks, err = deskRows(ctx, s.db, scanDeskTask, "SELECT "+deskTaskColumns+" FROM desk_tasks ORDER BY gid")
	must(t, err)
	snap.Rows.Comments, err = deskRows(ctx, s.db, scanDeskComment, "SELECT "+deskCommentColumns+" FROM desk_comments ORDER BY gid")
	must(t, err)
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM desk_meta")
	must(t, err)
	defer rows.Close()
	snap.Meta = map[string]string{}
	for rows.Next() {
		var k, v string
		must(t, rows.Scan(&k, &v))
		if k == deskMetaAsanaRev || k == deskMetaAsanaRevBy {
			continue // Asana's revision: the cache's, which these clear (Issue #283)
		}
		snap.Meta[k] = v
	}
	return snap
}

// fillDesk puts a bit of everything on the desk: the default project with a task, a
// subtask and a comment, another project with two sections, and a task being sent.
func fillDesk(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "手順を書く", NotesMD: "# 見出し\n- [ ] 1"}, "mcp:claude-code", testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "サブ", Completed: true}, "mcp:claude-code", testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "調べたこと: /tmp/x", "mcp:claude-code", testNow)
	must(t, err)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "ブログ下書き", Color: "light-green"}, desk.ByTUI, testNow)
	must(t, err)
	sec, err := s.DeskCreateSection(ctx, p, "書く", Position{}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, SectionGID: sec, Name: "記事", DueOn: "2026-12-24"}, desk.ByTUI, testNow)
	must(t, err)
	setSent(t, s, b, sendSending, "local:0123456789abcdef", deskTime(testNow))
}

func checkDeskKept(t *testing.T, s *Store, before deskSnapshot, what string) {
	t.Helper()
	if after := takeDeskSnapshot(t, s); !reflect.DeepEqual(after, before) {
		t.Fatalf("%s changed the desk:\nbefore %+v\nafter  %+v", what, before, after)
	}
}

func TestDeskSurvivesWhatClearsTheCache(t *testing.T) {
	ctx := context.Background()
	// A reset clears the outbox and the mappings: the task being sent, whose send then
	// leaves no trace, comes back to the desk, as maybe in Asana since it was sent.
	returned := func(snap *deskSnapshot) {
		for i, tk := range snap.Rows.Tasks {
			if tk.SentTo != "" {
				tk.SentTo, tk.ReturnedAt, tk.MaybeInAsanaSince, tk.MaybePlace = "", deskTime(testNow), tk.SentAt, "asana"
				snap.Rows.Tasks[i] = tk
			}
		}
		snap.Meta[deskMetaRev] = "8"
	}
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, s *Store)
		want func(*deskSnapshot)
	}{
		{"full sync prune of tasks", func(t *testing.T, s *Store) {
			n, err := s.PruneTasks(ctx, map[string]bool{})
			must(t, err)
			if n == 0 {
				t.Fatal("nothing pruned: the test does not test")
			}
		}, nil},
		{"events 404/403 (DeleteGoneTasks)", func(t *testing.T, s *Store) {
			_, err := s.DeleteGoneTasks(ctx, []string{"t1", "t2", "t3", "t4", "t1a"})
			must(t, err)
		}, nil},
		{"ReplaceSections", func(t *testing.T, s *Store) {
			must(t, s.ReplaceSections(ctx, "p1", nil))
		}, nil},
		{"PruneProjects", func(t *testing.T, s *Store) {
			must(t, s.PruneProjects(ctx, "w1", nil))
		}, nil},
		{"PruneWorkspaces", func(t *testing.T, s *Store) {
			must(t, s.PruneWorkspaces(ctx, nil))
		}, nil},
		{"ReplaceStories", func(t *testing.T, s *Store) {
			must(t, s.ReplaceStories(ctx, "t3", nil, testNow))
		}, nil},
		{"ResetUpTo", func(t *testing.T, s *Store) {
			must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "未送信"}, testNow))
			_, err := s.ResetUpTo(ctx, AnyUnsent, testNow)
			must(t, err)
			if st, _ := s.Stats(ctx); st.Tasks != 0 {
				t.Fatalf("reset left %d tasks", st.Tasks)
			}
		}, returned},
		{"ResetWithBackup", func(t *testing.T, s *Store) {
			_, err := s.ResetWithBackup(ctx, filepath.Join(t.TempDir(), "backups"), AnyUnsent, testNow)
			must(t, err)
		}, returned},
		{"re-upsert of the cache", func(t *testing.T, s *Store) {
			must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "上書き"}}))
			must(t, s.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "p"}}, "me"))
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStore(t)
			fillDesk(t, s)
			before := takeDeskSnapshot(t, s)
			if len(before.Rows.Tasks) != 3 || len(before.Rows.Comments) != 1 || len(before.Rows.Projects) != 2 {
				t.Fatalf("desk %+v", before.Rows)
			}
			tc.run(t, s)
			if tc.want != nil {
				tc.want(&before)
			}
			checkDeskKept(t, s, before, tc.name)
			// and it can still be read and written
			if ts, err := s.DeskTasks(ctx, readmodel.TaskFilter{}); err != nil || len(ts) != 3 {
				t.Fatalf("desk tasks %d %v", len(ts), err)
			}
			if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "後から"}, desk.ByTUI, testNow.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A store written before the desk (the 26 migrations before it) gets the desk tables and keeps its cache and its unsent changes.
func TestDeskMigrationKeepsCacheAndOutbox(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "残るタスク"}}))
	must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "未送信の変更"}, testNow))
	desk27 := len(migrations) - 1
	for desk27 > 0 && !strings.Contains(migrations[desk27], "CREATE TABLE desk_tasks") {
		desk27--
	}
	if desk27 != 26 {
		t.Fatalf("the desk tables are made by migration %d, want 27", desk27+1)
	}
	rollbackTo(t, st.db, desk27)
	var n int
	must(t, st.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name LIKE 'desk%'").Scan(&n))
	if n != 0 {
		t.Fatalf("%d desk tables left after the rollback", n)
	}
	st.Close()

	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	for _, table := range []string{"desk_projects", "desk_sections", "desk_tasks", "desk_comments", "desk_activity", "desk_meta"} {
		must(t, st.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n))
		if n != 1 {
			t.Errorf("table %s missing", table)
		}
	}
	// no foreign key at all on the desk tables
	must(t, st.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND m.name LIKE 'desk%'`).Scan(&n))
	if n != 0 {
		t.Errorf("%d foreign keys on the desk tables", n)
	}
	if d, err := st.GetTask(ctx, "t1"); err != nil || d.Name != "未送信の変更" {
		t.Fatalf("task %+v %v", d, err)
	}
	if ops, _ := st.PendingOps(ctx); len(ops) != 1 {
		t.Fatalf("queued change lost: %+v", ops)
	}
	if r, err := st.DeskRev(ctx); err != nil || r != 0 {
		t.Fatalf("rev %d %v", r, err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "移行の後"}, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
}
