package store

// The pairs of a pull request and a task (Issue #266, design 4 章): one query makes them,
// and task show's pull requests (TaskPulls), pr show's tasks (GitHubLinkedTasks) and
// `pr links` (PullLinkIndex, gh_view.go: it names gh_pulls) all read it, so that they never
// differ.

// linkPairsSQL is the query of the pairs of a pull request (pull) and a task (task) whose
// links match where (a condition on item_links l, before they are grouped): manual 1 when a
// row linked by hand is active, removed 1 when the pair was removed by hand, actor who did
// it by hand. A pair is shown when removed is 0. A pair to a desk task sent or deleted is
// not there.
func linkPairsSQL(where string) string {
	return `SELECT l.src_id AS pull, l.dst_id AS task,
		MAX(l.origin = 'manual' AND l.state = 'active') AS manual,
		MAX(l.origin = 'manual' AND l.state = 'removed') AS removed,
		COALESCE(MAX(CASE WHEN l.origin = 'manual' THEN l.actor END), '') AS actor
		FROM item_links l
		WHERE l.kind = 'ref' AND l.src_place = 'github' AND l.dst_place IN ('asana', 'desk')
		AND ` + deskLinkShown("l") + ` AND (` + where + `)
		GROUP BY l.src_id, l.dst_id
		HAVING MAX(l.state = 'active') = 1 OR removed = 1`
}
