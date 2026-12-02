package store

import (
	"context"
)

// RecentDiscards returns the last limit dropped changes, notified or not, newest first,
// so that what the user wrote can still be found after the one-time notice.
func (s *Store) RecentDiscards(ctx context.Context, limit int) ([]Discard, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+discardColumns+` FROM discarded_changes ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	return scanDiscards(rows)
}
