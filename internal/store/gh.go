package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub's cache (Issue #104, design 5 章): the gh_* tables are written here only (and the
// links in links*.go), never by the Asana sync nor by Asana's reset.

// githubLockWait is how long ResetGitHub waits for a GitHub sync of another process to end.
const githubLockWait = 10 * time.Second

// ErrGitHubBusy is GitHub's cache held by another process's sync (readmodel's): for longer
// than ResetGitHub waits (nothing was deleted), or now (TryLockGitHub).
var ErrGitHubBusy = readmodel.ErrGitHubBusy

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

// LoginGitHub records a GitHub login (`auth login --provider github`): the generation moves
// on, as BumpGitHubGeneration, and the login's mark is set.
func (s *Store) LoginGitHub(ctx context.Context) (int64, error) {
	var g int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if g, err = bumpGitHubGenerationTx(ctx, tx); err != nil {
			return err
		}
		return setGitHubStateTx(ctx, tx, map[string]string{keyLoggedIn: "1"})
	})
	return g, err
}

// GitHubLoggedIn reports whether a GitHub login was recorded (LoginGitHub) and not logged
// out since.
func (s *Store) GitHubLoggedIn(ctx context.Context) (bool, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = ?", keyLoggedIn).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && v != "", err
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
	_, err := s.LogoutGitHub(ctx)
	return err
}

// LogoutGitHub is ResetGitHub, saying how many of GitHub's changes not sent it moved to
// the dropped changes (for the logout to tell the user, Issue #139).
func (s *Store) LogoutGitHub(ctx context.Context) (dropped int, err error) {
	unlock, err := lockMigrate(ctx, s.githubLockPath(), githubLockWait) // a lock file, waited for
	if errors.Is(err, errMigrateLockTimeout) {
		return 0, ErrGitHubBusy
	}
	if err != nil {
		return 0, err
	}
	defer unlock()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		_, dropped, err = s.resetGitHubTx(ctx, tx, false, time.Now())
		return err
	})
	if err != nil {
		return 0, err
	}
	return dropped, nil
}

// keyLoggedIn marks a GitHub login saved by `auth login --provider github`: without it (and
// without [github] token = "gh"), the token store is not even opened at a sync, so nothing
// changes for who does not use GitHub. A logout (ResetGitHub) deletes it.
const keyLoggedIn = "logged_in"

// resetGitHubTx is ResetGitHub's transaction, for a caller holding the lock; it returns the
// new generation and how many changes not sent it dropped. keepLogin keeps the login's mark
// (another account behind the same login). GitHub's changes not sent go to the dropped
// changes (Issue #106): the items they were for go with the cache.
func (s *Store) resetGitHubTx(ctx context.Context, tx *sql.Tx, keepLogin bool, now time.Time) (gen int64, dropped int, err error) {
	reason := readmodel.DiscardReasonGitHubLoggedOut
	if keepLogin {
		reason = readmodel.DiscardReasonGitHubAccountChanged
	}
	if dropped, err = s.discardGitHubOpsTx(ctx, tx, reason, now); err != nil {
		return 0, 0, err
	}
	for _, t := range []string{"gh_pulls", "gh_projects", "gh_project_items"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t); err != nil {
			return 0, 0, err
		}
	}
	keep := "'generation'"
	if keepLogin {
		keep += ", '" + keyLoggedIn + "'"
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key NOT IN ("+keep+")"); err != nil {
		return 0, 0, err
	}
	if err := deleteGitHubTextLinksTx(ctx, tx); err != nil {
		return 0, 0, err
	}
	gen, err = bumpGitHubGenerationTx(ctx, tx)
	return gen, dropped, err
}

// TryLockGitHub takes the lock of GitHub's sync without waiting: ErrGitHubBusy when another
// process holds it. Released by unlock, or when the process exits.
func (s *Store) TryLockGitHub() (unlock func(), err error) {
	f, err := os.OpenFile(s.githubLockPath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLockFile(f); err != nil {
		f.Close()
		if errors.Is(err, ErrPushBusy) { // tryLockFile's "held by another"
			return nil, ErrGitHubBusy
		}
		return nil, err
	}
	return func() {
		_ = unlockFile(f)
		f.Close()
	}, nil
}

// GitHubState is the GitHub provider's state, every key (the marks, the viewer, the pause).
func (s *Store) GitHubState(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM gh_state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// GitHubStatus is GitHub's state for sync_status: nil when GitHub was never synced since
// the cache was last emptied (not in use). The Projects (v2) and their items are counted
// among specs only (the settings as the reading process last read them, Issue #105).
func (s *Store) GitHubStatus(ctx context.Context, specs []string) (*readmodel.ProviderStatus, error) {
	st, err := s.GitHubState(ctx)
	if err != nil || st["fetched_at"] == "" {
		return nil, err
	}
	out := &readmodel.ProviderStatus{Place: "github", LastSync: st["fetched_at"], Error: st["last_error"], PausedUntil: st["paused_until"]}
	out.RateRemaining, _ = strconv.Atoi(st["rate_remaining"])
	in, args := specsIn(specs)
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM gh_pulls),
		(SELECT count(*) FROM gh_projects WHERE id <> '' AND spec IN `+in+`),
		(SELECT count(*) FROM gh_project_items WHERE project_id IN (SELECT id FROM gh_projects WHERE id <> '' AND spec IN `+in+`))`,
		append(args, args...)...).
		Scan(&out.Pulls, &out.Projects, &out.Items); err != nil {
		return nil, err
	}
	return out, nil
}

// SetGitHubState sets keys of the GitHub provider's state ("" deletes one), at generation
// gen (else readmodel.ErrGitHubGeneration, nothing written). The generation is not a key it
// sets.
func (s *Store) SetGitHubState(ctx context.Context, gen int64, kv map[string]string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkGitHubGenerationTx(ctx, tx, gen); err != nil {
			return err
		}
		return setGitHubStateTx(ctx, tx, kv)
	})
}

func checkGitHubGenerationTx(ctx context.Context, tx *sql.Tx, gen int64) error {
	g, err := githubGenerationTx(ctx, tx)
	if err != nil {
		return err
	}
	if g != gen {
		return readmodel.ErrGitHubGeneration
	}
	return nil
}

func setGitHubStateTx(ctx context.Context, tx *sql.Tx, kv map[string]string) error {
	for k, v := range kv {
		if k == "generation" {
			continue
		}
		var err error
		if v == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", k)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
