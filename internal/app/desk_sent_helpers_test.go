package app_test

// sentLink is the send of a desk row (item_links' 'sent' row, to Asana) as a test sets it.
type sentLink struct {
	state, dst, since, target, values, returned string
}

// setSent makes the send of desk row g l (what later stages do, such as marking a task
// sent, or maybe in Asana).
func (e *deskEnv) setSent(g string, l sentLink) {
	e.t.Helper()
	e.sql(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target, sent_values, returned_at)
		VALUES('sent', 'desk', ?1, 'asana', ?2, ?3, ?4, ?5, ?6, ?7)
		ON CONFLICT(src_place, src_id) WHERE kind = 'sent'
		DO UPDATE SET dst_id = excluded.dst_id, state = excluded.state, since = excluded.since, target = excluded.target,
			sent_values = excluded.sent_values, returned_at = excluded.returned_at`,
		g, l.dst, l.state, l.since, l.target, l.values, l.returned)
}
