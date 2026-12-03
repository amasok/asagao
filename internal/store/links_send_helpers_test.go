package store

import (
	"context"
	"testing"
)

// setSent makes the 'sent' row of desk row g (to Asana) state, as dst since since (also
// its sent_at), as the send functions leave it: a test's shortcut to a send's state.
func setSent(t *testing.T, s *Store, g, state, dst, since string) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, sent_at)
		VALUES('sent', 'desk', ?1, 'asana', ?2, ?3, ?4, ?4)
		ON CONFLICT(src_place, src_id) WHERE kind = 'sent'
		DO UPDATE SET dst_id = excluded.dst_id, state = excluded.state, since = excluded.since, sent_at = excluded.sent_at`,
		g, dst, state, since)
	must(t, err)
}
