package store

import (
	"context"
	"database/sql"
)

// The send records of thread comments (Issue #151 段 4; item_links' SQL stays in links*.go,
// ADR 0012, the desk tables' in desk*.go).

// deskDepDone is the condition that the desk row alias, a dependency, is done (Issue #296,
// desk-assignee design.md 3.3): completed here, or sent to Asana and completed in the cache
// (a task the cache does not have is not done). desk_deps.go uses it.
func deskDepDone(alias string) string {
	return "(" + alias + ".completed = 1 OR EXISTS (SELECT 1 FROM item_links sl JOIN tasks a ON a.gid = sl.dst_id WHERE " +
		sentOf(alias) + " AND sl.dst_place = 'asana' AND sl.state = 'done' AND a.completed = 1))"
}

// maybeInAsanaOf is the condition that the desk row alias was sent to Asana and may be
// there (maybe).
func maybeInAsanaOf(alias string) string {
	return "EXISTS (SELECT 1 FROM item_links sl WHERE " + sentOf(alias) + " AND sl.state = 'maybe' AND sl.dst_place = 'asana')"
}

// sentStoriesTx returns what was sent to Asana for sure (done): the Asana gids of tasks and
// comments, which never share a gid, so a story among them is taken.
func sentStoriesTx(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT dst_id FROM item_links WHERE kind = 'sent' AND dst_place = 'asana' AND state = 'done'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var used []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		used = append(used, g)
	}
	return used, rows.Err()
}

// storyTakenTx tells whether something was sent to Asana as story (done).
func storyTakenTx(ctx context.Context, tx *sql.Tx, story string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item_links WHERE kind = 'sent' AND dst_place = 'asana'
		AND dst_id = ? AND state = 'done'`, story).Scan(&n)
	return n > 0, err
}
