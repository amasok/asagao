package store

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Logins (BumpGitHubGeneration) from several handles of the same file at once never lose
// a bump: the generation ends at the number of bumps, and each bump got its own number.
func TestAttackConcurrentBumpsKeepEveryGeneration(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	st2, err := Open(ctx, st.Path())
	must(t, err)
	defer st2.Close()
	const n = 12
	var wg sync.WaitGroup
	seen := make(chan int64, 2*n)
	errs := make(chan error, 2*n)
	for _, s := range []*Store{st, st2} {
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				g, err := s.BumpGitHubGeneration(ctx)
				if err != nil {
					errs <- err
					return
				}
				seen <- g
			}()
		}
	}
	wg.Wait()
	close(seen)
	close(errs)
	for err := range errs {
		t.Errorf("bump: %v", err)
	}
	got := map[int64]bool{}
	for g := range seen {
		if got[g] {
			t.Errorf("generation %d was given twice", g)
		}
		got[g] = true
	}
	if g, _ := st.GitHubGeneration(ctx); g != int64(len(got)) {
		t.Errorf("generation = %d after %d successful bumps", g, len(got))
	}
}

// Resets and bumps at once: no error but the lock's, and the generation only goes up.
func TestAttackConcurrentResetAndBump(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.db.ExecContext(ctx, `INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`)
	must(t, err)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := st.ResetGitHub(ctx); err != nil {
				t.Errorf("reset: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := st.BumpGitHubGeneration(ctx); err != nil {
				t.Errorf("bump: %v", err)
			}
		}()
	}
	wg.Wait()
	if g, _ := st.GitHubGeneration(ctx); g != 8 {
		t.Errorf("generation = %d, want 8", g)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls"); n != 0 {
		t.Errorf("%d pull requests left", n)
	}
}

// The generation row missing (or empty) reads as 0 and the next bump is 1; a value that
// is not a number is an error, not a silent restart from 0 (a running provider would then
// pass its own generation check again).
func TestAttackGenerationDamaged(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.db.ExecContext(ctx, "DELETE FROM gh_state WHERE key = 'generation'")
	must(t, err)
	if g, err := st.GitHubGeneration(ctx); err != nil || g != 0 {
		t.Fatalf("missing row: %d, %v", g, err)
	}
	if g, err := st.BumpGitHubGeneration(ctx); err != nil || g != 1 {
		t.Fatalf("bump from a missing row: %d, %v", g, err)
	}
	_, err = st.db.ExecContext(ctx, "UPDATE gh_state SET value = 'abc' WHERE key = 'generation'")
	must(t, err)
	if g, err := st.BumpGitHubGeneration(ctx); err == nil {
		t.Errorf("bump of a damaged generation succeeded: %d", g)
	}
	if err := st.ResetGitHub(ctx); err == nil {
		t.Error("reset over a damaged generation succeeded (it would restart the count)")
	}
	if n := count(t, st, "SELECT count(*) FROM gh_state WHERE value = 'abc'"); n != 1 {
		t.Error("the damaged value was overwritten")
	}
}

// A reset that fails half-way (here: the generation is damaged, so the last step fails)
// deletes nothing: the pull requests and text links are still there.
func TestAttackResetIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	for _, q := range []string{
		`INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`,
		`INSERT INTO gh_state(key, value) VALUES('viewer_id', 'U_1')`,
		`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text')`,
		`UPDATE gh_state SET value = 'abc' WHERE key = 'generation'`,
	} {
		_, err := st.db.ExecContext(ctx, q)
		must(t, err)
	}
	if err := st.ResetGitHub(ctx); err == nil {
		t.Skip("the reset did not fail on a damaged generation; see TestAttackGenerationDamaged")
	}
	for _, q := range []string{"SELECT count(*) FROM gh_pulls", "SELECT count(*) FROM item_links", "SELECT count(*) FROM gh_state WHERE key = 'viewer_id'"} {
		if n := count(t, st, q); n != 1 {
			t.Errorf("%s = %d after a failed reset", q, n)
		}
	}
}

// The reset takes only GitHub's own lock: a running Asana push (its lock held) does not
// block it, and the GitHub lock does not block Asana's push lock.
func TestAttackResetIgnoresAsanaPushLock(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	unlock, err := lockMigrate(ctx, st.path+".push.lock", 0)
	must(t, err)
	defer unlock()
	done := make(chan error, 1)
	go func() { done <- st.ResetGitHub(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ResetGitHub waited for Asana's push lock")
	}
}

// Links made by hand survive, whichever way their src is written: only github-sourced
// text links go. A text link whose src is Asana's (a later kind) is not GitHub's to delete.
func TestAttackResetOnlyDeletesGitHubTextLinks(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin) VALUES
		('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'text'),
		('ref', 'github', 'gh:PR_1', 'asana', 't1', 'active', 'manual'),
		('ref', 'asana', 't2', 'asana', 't1', 'active', 'text'),
		('ref', 'desk', 'desk:x', 'asana', 't1', 'active', 'text')`)
	must(t, err)
	must(t, st.ResetGitHub(ctx))
	if n := count(t, st, "SELECT count(*) FROM item_links"); n != 3 {
		t.Errorf("%d links left, want 3 (manual, asana-sourced, desk-sourced)", n)
	}
}
