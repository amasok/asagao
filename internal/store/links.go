package store

import (
	"context"
	"database/sql"
)

// The links across places (item_links, Issue #104, design 5 章) are written here only.
// For now only the 'ref' kind: a GitHub pull request referring to an Asana task, read from
// its text (origin 'text') or made by hand (origin 'manual').

// deleteGitHubTextLinksTx deletes the links read from GitHub's pull requests (they come
// back with the next sync); the links made by hand stay.
func deleteGitHubTextLinksTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM item_links WHERE src_place = 'github' AND origin = 'text'")
	return err
}
