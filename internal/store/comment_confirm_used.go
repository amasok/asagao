package store

import (
	"context"
	"database/sql"

	"github.com/amasok/asagao/internal/readmodel"
)

// useConfirm records, in the transaction tx of the write it allows, that token (a comment's
// confirm token) is used: a token recorded before is refused (readmodel.ErrCommentChanged),
// so that one token writes once (Issue #194). "" is no token: nothing is recorded.
func useConfirm(ctx context.Context, tx *sql.Tx, token, at string) error {
	if token == "" {
		return nil
	}
	r, err := tx.ExecContext(ctx, `INSERT INTO comment_confirms_used(token, used_at) VALUES(?, ?)
		ON CONFLICT(token) DO NOTHING`, token, at)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return readmodel.ErrCommentChanged
	}
	return nil
}
