package store

import (
	"context"
	"strings"

	"github.com/amasok/asagao/internal/readmodel"
)

// TaskNotes reads the description (plain text) of the Asana tasks gids in the cache, and
// when their details were last fetched: the material of a question to an agent about a
// tree or a project (Issue #262) shows the head of each. A gid not in the cache is left out.
func (s *Store) TaskNotes(ctx context.Context, gids []string) (map[string]readmodel.TaskNote, error) {
	return s.notesOf(ctx, gids, `SELECT t.gid, t.notes, COALESCE(d.fetched_at, '')
		FROM tasks t LEFT JOIN task_details d ON d.task_gid = t.gid WHERE t.gid IN `)
}

func (s *Store) notesOf(ctx context.Context, gids []string, query string) (map[string]readmodel.TaskNote, error) {
	out := make(map[string]readmodel.TaskNote, len(gids))
	for len(gids) > 0 {
		n := min(len(gids), relationBatch)
		args := make([]any, n)
		for i, g := range gids[:n] {
			args[i] = g
		}
		gids = gids[n:]
		rows, err := s.db.QueryContext(ctx, query+"("+strings.TrimSuffix(strings.Repeat("?,", n), ",")+")", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var g string
			var note readmodel.TaskNote
			if err := rows.Scan(&g, &note.Notes, &note.DetailsFetchedAt); err != nil {
				rows.Close()
				return nil, err
			}
			out[g] = note
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
