package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
)

func openGH(t *testing.T) *Store {
	t.Helper()
	return openNew(t, filepath.Join(t.TempDir(), "store.db"))
}

func count(t *testing.T, st *Store, q string) int {
	t.Helper()
	var n int
	must(t, st.db.QueryRowContext(context.Background(), q).Scan(&n))
	return n
}

// Migration 28 makes the GitHub tables, the generation at 0; a store of 27 migrations gets
// them and keeps what it had.
func TestMigration28(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if !hasMigration(28, "CREATE TABLE gh_pulls") {
		t.Fatal("migration 28 does not make gh_pulls")
	}
	if g, err := st.GitHubGeneration(ctx); err != nil || g != 0 {
		t.Fatalf("generation = %d, %v", g, err)
	}
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "残る"}}))
	rollbackTo(t, st.db, 27)
	if n := count(t, st, "SELECT count(*) FROM sqlite_master WHERE name LIKE 'gh_%' OR name LIKE 'item_links%'"); n != 0 {
		t.Fatalf("%d GitHub tables left after the rollback", n)
	}
	path := st.Path()
	must(t, st.Close())
	st2, err := Open(ctx, path)
	must(t, err)
	defer st2.Close()
	if n := count(t, st2, "SELECT count(*) FROM tasks WHERE gid = 't1'"); n != 1 {
		t.Fatal("the cache was lost by migration 28")
	}
	if g, err := st2.GitHubGeneration(ctx); err != nil || g != 0 {
		t.Fatalf("generation after the migration = %d, %v", g, err)
	}
	// the unique index of the 'ref' links
	ins := `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text')`
	_, err = st2.db.ExecContext(ctx, ins)
	must(t, err)
	if _, err := st2.db.ExecContext(ctx, ins); err == nil {
		t.Error("the same ref link was added twice")
	}
}

func hasMigration(n int, part string) bool {
	return len(migrations) >= n && strings.Contains(migrations[n-1], part)
}

// ResetGitHub deletes the pull requests, the state but the generation, and the links read
// from the text; it keeps the links made by hand, Asana's cache and the desk, and moves the
// generation on. A login only moves the generation.
func TestResetGitHub(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "Asana のタスク"}}))
	_, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, "tui", testNow)
	must(t, err)
	deskRev, err := st.DeskRev(ctx)
	must(t, err)
	for _, q := range []string{
		`INSERT INTO gh_pulls(id, repo, number, title) VALUES('gh:PR_1', 'o/r', 1, 't')`,
		`INSERT INTO gh_state(key, value) VALUES('viewer_id', 'U_1'), ('paused_until', 'x')`,
		`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES
			('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text'),
			('ref', 'github', 'gh:PR_2', 'asana', 't1', 'active', 'manual'),
			('ref', 'github', 'gh:PR_3', 'asana', 't1', 'removed', 'manual')`,
	} {
		_, err := st.db.ExecContext(ctx, q)
		must(t, err)
	}
	if g, err := st.BumpGitHubGeneration(ctx); err != nil || g != 1 {
		t.Fatalf("login bump = %d, %v", g, err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls"); n != 1 {
		t.Fatal("a login deleted the cache")
	}
	must(t, st.ResetGitHub(ctx))
	if g, _ := st.GitHubGeneration(ctx); g != 2 {
		t.Errorf("generation after the reset = %d, want 2", g)
	}
	for q, want := range map[string]int{
		"SELECT count(*) FROM gh_pulls":                           0,
		"SELECT count(*) FROM gh_state":                           1, // the generation
		"SELECT count(*) FROM item_links WHERE origin = 'text'":   0,
		"SELECT count(*) FROM item_links WHERE origin = 'manual'": 2,
		"SELECT count(*) FROM tasks WHERE gid = 't1'":             1,
		"SELECT count(*) FROM desk_projects":                      1,
	} {
		if n := count(t, st, q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
	if rev, _ := st.DeskRev(ctx); rev != deskRev {
		t.Errorf("the desk changed: %d -> %d", deskRev, rev)
	}
}

// Asana's reset leaves GitHub's cache and the links alone.
func TestAsanaResetKeepsGitHub(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	for _, q := range []string{
		`INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`,
		`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text')`,
	} {
		_, err := st.db.ExecContext(ctx, q)
		must(t, err)
	}
	_, err := st.Reset(ctx, true, testNow)
	must(t, err)
	if count(t, st, "SELECT count(*) FROM gh_pulls") != 1 || count(t, st, "SELECT count(*) FROM item_links") != 1 {
		t.Error("Asana's reset deleted GitHub's cache")
	}
}

// ResetGitHub waits for the lock of GitHub's sync and gives up after its wait, deleting
// nothing.
func TestResetGitHubWaitsForTheSync(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.db.ExecContext(ctx, `INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`)
	must(t, err)
	hold, err := lockMigrate(ctx, st.githubLockPath(), 0)
	must(t, err)
	ended, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := st.ResetGitHub(onWait(ended, inLockMigrate, cancel)); !errors.Is(err, context.Canceled) {
		t.Errorf("ResetGitHub while the sync holds the lock = %v", err)
	}
	if count(t, st, "SELECT count(*) FROM gh_pulls") != 1 {
		t.Fatal("deleted while the sync held the lock")
	}
	waited := false
	must(t, st.ResetGitHub(onWait(ctx, inLockMigrate, func() {
		waited = true
		if count(t, st, "SELECT count(*) FROM gh_pulls") != 1 {
			t.Error("deleted while it waited for the lock")
		}
		hold()
	})))
	if !waited {
		t.Error("it did not wait for the lock")
	}
	if count(t, st, "SELECT count(*) FROM gh_pulls") != 0 {
		t.Error("not deleted once the lock was free")
	}
}
