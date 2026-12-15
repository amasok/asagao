package store

import "context"

// The parts of the links (links.go) that read a desk table, kept in a desk*.go file as the
// desk tables are named only there, while item_links is named only in links*.go
// (archtest TestDeskTablesStayInTheStore and TestGitHubTablesStayInTheirFiles).

// deskLinkShown is the condition that link alias, if to a desk task, is to one on the desk
// and not sent (it may be being sent).
func deskLinkShown(alias string) string {
	return "(" + alias + ".dst_place <> 'desk' OR EXISTS (SELECT 1 FROM desk_tasks dt WHERE dt.gid = " + alias +
		".dst_id AND " + deskNotDone("dt") + "))"
}

// deskTaskOnDeskTx reports whether desk task g is on the desk.
func deskTaskOnDeskTx(ctx context.Context, q dbQuerier, g string) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM desk_tasks WHERE gid = ?", g).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// deskTasksInTx returns the gids of in ("(?,?,…)" with its args) that are desk tasks on the
// desk.
func deskTasksInTx(ctx context.Context, q dbQuerier, in string, args []any) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT gid FROM desk_tasks WHERE gid IN "+in, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
