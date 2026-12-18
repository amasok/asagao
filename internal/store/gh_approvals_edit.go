package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/termsafe"
)

// The GitHub tables read and written when a person changes an approval's GitHub entry
// (Issue #294 stage 4b, design-fields.md 3 章; the SQL on gh_* stays in gh*.go).

// gitHubReposQuery lists the repositories GitHub's cache knows (lower case), for a
// person to choose one.
const gitHubReposQuery = `SELECT DISTINCT lower(repo), lower(repo) FROM (SELECT repo FROM gh_pulls UNION SELECT repo FROM gh_project_items)
	WHERE repo <> '' ORDER BY 1`

// checkGitHubLoginTx refuses to change GitHub's entry op queued for another account than
// the one logged in now (design-fields.md 3 章: its login changed since).
func checkGitHubLoginTx(ctx context.Context, tx *sql.Tx, op Op) error {
	if op.Place != outbox.PlaceGitHub {
		return nil
	}
	var now string
	err := tx.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = 'viewer_id'").Scan(&now)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if v := outbox.GitHubViewer(op); now == "" || v != "" && v != now {
		return editErr(tEditGitHubLogin)
	}
	return nil
}

// checkGitHubRepoTx checks repository repo ("owner/name"): GitHub's cache has it.
func checkGitHubRepoTx(ctx context.Context, tx *sql.Tx, repo string) error {
	if !outbox.ValidGitHubRepo(repo) {
		return editErr(tEditNoRepo, repo)
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT repo FROM gh_pulls UNION SELECT repo FROM gh_project_items)
		WHERE lower(repo) = lower(?)`, repo).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return editErr(tEditNoRepo, repo)
	}
	return nil
}

// githubFieldDefTx is field of GitHub's project as the cache defines it (false: none).
func githubFieldDefTx(ctx context.Context, q dbQuerier, projectID, field string) (ghmodel.ProjectField, bool, error) {
	var raw string
	err := q.QueryRowContext(ctx, "SELECT fields FROM gh_projects WHERE id = ? AND id <> '' LIMIT 1", projectID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ghmodel.ProjectField{}, false, nil
	}
	if err != nil {
		return ghmodel.ProjectField{}, false, err
	}
	var fields []ghmodel.ProjectField
	if err := termsafe.Unmarshal([]byte(raw), &fields); err != nil {
		return ghmodel.ProjectField{}, false, err
	}
	for _, f := range fields {
		if f.ID == field {
			return f, true, nil
		}
	}
	return ghmodel.ProjectField{}, false, nil
}

// GitHubFieldDef is field of GitHub's project projectID as the cache defines it
// (ErrNotFound: none), to read a value a person writes for it.
func (s *Store) GitHubFieldDef(ctx context.Context, projectID, field string) (ghmodel.ProjectField, error) {
	f, ok, err := githubFieldDefTx(ctx, s.db, projectID, field)
	if err == nil && !ok {
		err = ErrNotFound
	}
	return f, err
}

// setGitHubItemTitleTx shows the title and repository of the item a send makes (item, its
// local id) as its entry now has them.
func setGitHubItemTitleTx(ctx context.Context, tx *sql.Tx, item, title, repo string) error {
	_, err := tx.ExecContext(ctx, "UPDATE gh_project_items SET title = ?, repo = ? WHERE id = ?", title, repo, item)
	return err
}
