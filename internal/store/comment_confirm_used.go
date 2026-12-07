package store

import (
	"context"
	"database/sql"

	"github.com/amasok/asagao/internal/readmodel"
)

// CommentConfirmsUsed is how many confirm tokens target (the task of an add, the comment
// of an edit or delete) used (Issue #194): a comment's dry run makes it part of its token,
// so that after a write the next dry run gives a new token, even when the comments are
// back to what they were.
func (s *Store) CommentConfirmsUsed(ctx context.Context, target string) (int, error) {
	return confirmsUsed(ctx, s.db, target)
}

func confirmsUsed(ctx context.Context, q dbQuerier, target string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM comment_confirms_used WHERE target = ?", target).Scan(&n)
	return n, err
}

// useConfirm records, in the transaction tx of the write it allows, that token (a comment's
// confirm token) is used on target. It is refused (readmodel.ErrCommentChanged) when
// target used another number of tokens than used (another write with a token came
// between the dry run and this one) or the token was recorded before, so that one token
// writes once (Issue #194). "" is no token: nothing is checked nor recorded.
func useConfirm(ctx context.Context, tx *sql.Tx, token, target string, used int, at string) error {
	if token == "" {
		return nil
	}
	n, err := confirmsUsed(ctx, tx, target)
	if err != nil {
		return err
	}
	if n != used {
		return readmodel.ErrCommentChanged
	}
	r, err := tx.ExecContext(ctx, `INSERT INTO comment_confirms_used(token, target, used_at) VALUES(?, ?, ?)
		ON CONFLICT(token) DO NOTHING`, token, target, at)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return readmodel.ErrCommentChanged
	}
	return nil
}
