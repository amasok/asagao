package store

import "context"

// OpenCounts are the incomplete tasks cached, for the TUI's sidebar (Issue #326): mine
// (0 before the first sync), and those in each project, by its gid, as the lists of
// ListTasks have them.
func (s *Store) OpenCounts(ctx context.Context) (mine int, inProject map[string]int, err error) {
	me, err := s.SyncedMeGID(ctx)
	if err != nil {
		return 0, nil, err
	}
	if me != "" {
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE assignee_gid = ? AND completed = 0", me).Scan(&mine); err != nil {
			return 0, nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.project_gid, count(*) FROM task_memberships m
		JOIN tasks t ON t.gid = m.task_gid WHERE t.completed = 0 GROUP BY m.project_gid`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	inProject = map[string]int{}
	for rows.Next() {
		var g string
		var n int
		if err := rows.Scan(&g, &n); err != nil {
			return 0, nil, err
		}
		inProject[g] = n
	}
	return mine, inProject, rows.Err()
}
