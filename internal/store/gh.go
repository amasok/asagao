package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

// GitHub's cache (Issue #104, design 5 章): the gh_* tables are written here only (and the
// links in links*.go), never by the Asana sync nor by Asana's reset.

// githubLockWait is how long ResetGitHub waits for a GitHub sync of another process to end.
const githubLockWait = 10 * time.Second

// ErrGitHubBusy is GitHub's cache held by another process's sync for longer than ResetGitHub
// waits: nothing was deleted.
var ErrGitHubBusy = errors.New("another asagao is syncing GitHub; try again in a moment")

// githubLockPath is the lock file of GitHub's sync, next to the database.
func (s *Store) githubLockPath() string { return s.path + ".sync.github.lock" }

// GitHubGeneration is the generation of GitHub's login: one more at every login and logout
// (and every reset of the cache). A provider that connected at another generation writes
// nothing (design 5 章「動いているプロセス」).
func (s *Store) GitHubGeneration(ctx context.Context) (int64, error) {
	return githubGenerationTx(ctx, s.db)
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func githubGenerationTx(ctx context.Context, q queryRower) (int64, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = 'generation'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || err == nil && v == "" {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

// BumpGitHubGeneration moves the generation one on (a login: the cache stays; a provider
// still running with the token before it writes nothing more) and returns the new one.
func (s *Store) BumpGitHubGeneration(ctx context.Context) (int64, error) {
	var g int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		g, err = bumpGitHubGenerationTx(ctx, tx)
		return err
	})
	return g, err
}

func bumpGitHubGenerationTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	g, err := githubGenerationTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	g++
	_, err = tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES('generation', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(g, 10))
	return g, err
}

// ResetGitHub empties GitHub's cache (a logout, another account): every gh_* row but the
// generation, and the links read from the pull requests' text, in one transaction, and
// moves the generation on. The links made by hand stay (their pull requests are fetched
// again). It first takes the lock of GitHub's sync, waiting for another process's sync
// for at most 10 seconds (then ErrGitHubBusy, nothing deleted). Asana's cache and the
// local-only data are not touched.
func (s *Store) ResetGitHub(ctx context.Context) error {
	unlock, err := lockMigrate(ctx, s.githubLockPath(), githubLockWait) // a lock file, waited for
	if errors.Is(err, errMigrateLockTimeout) {
		return ErrGitHubBusy
	}
	if err != nil {
		return err
	}
	defer unlock()
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_pulls"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key <> 'generation'"); err != nil {
			return err
		}
		if err := deleteGitHubTextLinksTx(ctx, tx); err != nil {
			return err
		}
		_, err := bumpGitHubGenerationTx(ctx, tx)
		return err
	})
}
