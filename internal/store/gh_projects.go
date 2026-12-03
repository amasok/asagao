package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub Projects (v2) and their items (gh_projects, gh_project_items; Issue #105, design
// 4 章). Written here only (archtest), in SaveGitHub's transaction for a sync.

// saveGitHubProjectsTx writes what a sync fetched of the projects, at at (the sync's
// fetched_at): the projects no longer in the settings go with their items; a project
// GitHub did not give keeps its rows and says why; a round of items fetched is written,
// and when it ended, the items it did not see go.
func saveGitHubProjectsTx(ctx context.Context, tx *sql.Tx, w *readmodel.GitHubProjectsSave, at string) error {
	specs := make([]any, 0, len(w.Specs))
	marks := make([]string, 0, len(w.Specs))
	for _, s := range w.Specs {
		specs = append(specs, s)
		marks = append(marks, "?")
	}
	notIn := "spec NOT IN (" + strings.Join(marks, ", ") + ")"
	if len(specs) == 0 {
		notIn = "1"
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM gh_project_items WHERE project_id IN
		(SELECT id FROM gh_projects WHERE id <> '' AND `+notIn+`)`, specs...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM gh_projects WHERE "+notIn, specs...); err != nil {
		return err
	}
	if w.ForgetPasses {
		if _, err := tx.ExecContext(ctx, "UPDATE gh_projects SET pass = '', pass_mark = '', cursor = '', complete_at = ''"); err != nil {
			return err
		}
	}
	for _, p := range w.Projects {
		if err := saveGitHubProjectTx(ctx, tx, p, at); err != nil {
			return err
		}
	}
	return nil
}

func saveGitHubProjectTx(ctx context.Context, tx *sql.Tx, w readmodel.GitHubProjectWrite, at string) error {
	if w.Missing != "" {
		_, err := tx.ExecContext(ctx, `INSERT INTO gh_projects(spec, missing, fetched_at) VALUES(?, ?, ?)
			ON CONFLICT(spec) DO UPDATE SET missing = excluded.missing, fetched_at = excluded.fetched_at`, w.Spec, w.Missing, at)
		return err
	}
	if w.Project == nil {
		return nil
	}
	p := w.Project
	id := ghID(p.ID)
	var old string
	err := tx.QueryRowContext(ctx, "SELECT id FROM gh_projects WHERE spec = ?", w.Spec).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if old != "" && old != id {
		// Another project under the same owner and number (deleted and made again): the old
		// one's items go, and its round starts again.
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_project_items WHERE project_id = ?", old); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE gh_projects SET pass = '', pass_mark = '', cursor = '', complete_at = '', hidden = 0
			WHERE spec = ?`, w.Spec); err != nil {
			return err
		}
	}
	fields, err := json.Marshal(p.Fields)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gh_projects(spec, id, owner, owner_kind, number, title, closed, fields, missing, updated_at, fetched_at, can_update)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)
		ON CONFLICT(spec) DO UPDATE SET id = excluded.id, owner = excluded.owner, owner_kind = excluded.owner_kind,
			number = excluded.number, title = excluded.title, closed = excluded.closed, fields = excluded.fields,
			missing = '', updated_at = excluded.updated_at, fetched_at = excluded.fetched_at, can_update = excluded.can_update`,
		w.Spec, id, p.Owner, p.OwnerKind, p.Number, p.Title, p.Closed, string(fields), stamp(p.UpdatedAt), at, p.CanUpdate); err != nil {
		return err
	}
	if !w.Round {
		return nil
	}
	keep, err := githubQueuedValuesTx(ctx, tx, at)
	if err != nil {
		return err
	}
	for _, it := range w.Items {
		keep.over(&it.Item)
		if err := saveGitHubItemTx(ctx, tx, id, w.Pass, it, at); err != nil {
			return err
		}
	}
	hidden := "hidden + ?"
	if w.NewPass {
		hidden = "?"
	}
	cursor := w.Cursor
	if w.Complete {
		cursor = ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE gh_projects SET pass = ?, pass_mark = ?, cursor = ?, hidden = `+hidden+` WHERE spec = ?`,
		w.Pass, w.PassMark, cursor, w.Hidden, w.Spec); err != nil {
		return err
	}
	if w.Complete {
		// Not the placeholders of items being made (Issue #106 段 3): GitHub has none of them yet.
		// Nor the items a send made lately: GitHub may not list them yet.
		made, err := githubMadeLatelyTx(ctx, tx, at)
		if err != nil {
			return err
		}
		args := []any{id, w.Pass}
		notMade := ""
		if len(made) > 0 {
			notMade = " AND id NOT IN (?" + strings.Repeat(", ?", len(made)-1) + ")"
			args = append(args, made...)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_project_items WHERE project_id = ? AND pass <> ? AND id NOT LIKE 'gh:new:%'"+notMade,
			args...); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE gh_projects SET complete_at = ? WHERE spec = ?", at, w.Spec); err != nil {
			return err
		}
	}
	return nil
}

// githubMadeLatelyTx is the items ("gh:…") a send made less than GitHubSentKeep before at
// (gh_state's made:<item>). Older records (and unreadable ones) are forgotten.
func githubMadeLatelyTx(ctx context.Context, tx *sql.Tx, at string) ([]any, error) {
	now, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT key, value FROM gh_state WHERE key LIKE ? ESCAPE '\\'",
		escapeLike(keyGitHubMade)+"%")
	if err != nil {
		return nil, err
	}
	var made []any
	var expired []string
	for rows.Next() {
		var key, when string
		if err := rows.Scan(&key, &when); err != nil {
			rows.Close()
			return nil, err
		}
		t, terr := time.Parse(time.RFC3339Nano, when)
		if terr != nil || now.Sub(t) >= GitHubSentKeep || t.After(now.Add(GitHubSentKeep)) {
			expired = append(expired, key)
			continue
		}
		made = append(made, strings.TrimPrefix(key, keyGitHubMade))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, key := range expired {
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", key); err != nil {
			return nil, err
		}
	}
	return made, nil
}

// saveGitHubItemTx writes an item of project (its id, "gh:…"): its details (body,
// comments, linked pull requests) stay as they were.
func saveGitHubItemTx(ctx context.Context, tx *sql.Tx, project, pass string, w readmodel.GitHubItemWrite, at string) error {
	it := w.Item
	assignees, err := json.Marshal(emptyIfNil(it.Assignees))
	if err != nil {
		return err
	}
	labels, err := json.Marshal(emptyIfNil(it.Labels))
	if err != nil {
		return err
	}
	values := it.Values
	if values == nil {
		values = map[string]ghmodel.FieldValue{}
	}
	vals, err := json.Marshal(values)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gh_project_items(id, project_id, position, type, content_id, repo, number, title,
			state, state_reason, author, author_association, assignees, labels, field_values, updated_at, content_updated_at, pass, fetched_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET project_id = excluded.project_id, position = excluded.position, type = excluded.type,
			content_id = excluded.content_id, repo = excluded.repo, number = excluded.number, title = excluded.title,
			state = excluded.state, state_reason = excluded.state_reason, author = excluded.author,
			author_association = excluded.author_association, assignees = excluded.assignees, labels = excluded.labels,
			field_values = excluded.field_values, updated_at = excluded.updated_at,
			content_updated_at = excluded.content_updated_at, pass = excluded.pass, fetched_at = excluded.fetched_at`,
		ghID(it.ID), project, w.Position, it.Type, contentID(it.ContentID), it.Repo, it.Number, it.Title, it.State, it.StateReason,
		it.Author, it.AuthorAssociation, string(assignees), string(labels), string(vals),
		stamp(it.UpdatedAt), stamp(it.ContentUpdatedAt), pass, at)
	return err
}

// contentID is an item's content id as kept ("gh:…"); "" when it has none, so that no two
// items without one share their details.
func contentID(id string) string {
	if id == "" || id == "gh:" {
		return ""
	}
	return ghID(id)
}

func emptyIfNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// GitHubProjectsState is the round of items of every project kept, by spec.
func (s *Store) GitHubProjectsState(ctx context.Context) (map[string]readmodel.GitHubProjectState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.spec, p.id, p.pass, p.pass_mark, p.cursor, p.complete_at,
		(SELECT count(*) FROM gh_project_items i WHERE p.id <> '' AND i.project_id = p.id AND i.pass = p.pass AND p.pass <> '')
		FROM gh_projects p`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]readmodel.GitHubProjectState{}
	for rows.Next() {
		var st readmodel.GitHubProjectState
		if err := rows.Scan(&st.Spec, &st.ID, &st.Pass, &st.PassMark, &st.Cursor, &st.CompleteAt, &st.Seen); err != nil {
			return nil, err
		}
		out[st.Spec] = st
	}
	return out, rows.Err()
}

// GitHubProjectItemIDs are the ids ("gh:…") of the items kept of project spec, in their
// order in the project.
func (s *Store) GitHubProjectItemIDs(ctx context.Context, spec string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id FROM gh_project_items i JOIN gh_projects p ON p.id = i.project_id
		WHERE p.spec = ? AND p.id <> '' ORDER BY i.position, i.id`, spec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// GitHubItemDetailsFetchedAt says whether item id ("gh:…" or without) is kept, and when its
// details were last fetched (zero: never).
func (s *Store) GitHubItemDetailsFetchedAt(ctx context.Context, id string) (bool, time.Time, error) {
	var at string
	err := s.db.QueryRowContext(ctx, "SELECT details_fetched_at FROM gh_project_items WHERE id = ?", ghID(id)).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	t, _ := time.Parse(time.RFC3339Nano, at)
	return true, t, nil
}

// SaveGitHubItemDetails writes item id's details at generation gen (else
// readmodel.ErrGitHubGeneration, nothing written), to it and to the other items of the same
// content (an issue in two projects).
func (s *Store) SaveGitHubItemDetails(ctx context.Context, gen int64, id string, d ghmodel.ItemDetails, now time.Time) error {
	if d.Comments == nil {
		d.Comments = []ghmodel.Comment{}
	}
	if d.LinkedPulls == nil {
		d.LinkedPulls = []ghmodel.LinkedPull{}
	}
	comments, err := json.Marshal(struct {
		Comments []ghmodel.Comment `json:"comments"`
		Total    int               `json:"total"`
		Omitted  int               `json:"omitted"`
	}{d.Comments, d.CommentsTotal, d.Omitted})
	if err != nil {
		return err
	}
	pulls, err := json.Marshal(d.LinkedPulls)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkGitHubGenerationTx(ctx, tx, gen); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE gh_project_items SET body = ?, comments = ?, linked_pulls = ?, details_fetched_at = ?
			WHERE id = ? OR (content_id <> '' AND content_id = (SELECT content_id FROM gh_project_items WHERE id = ?))`,
			d.Body, string(comments), string(pulls), now.UTC().Format(time.RFC3339Nano), ghID(id), ghID(id))
		return err
	})
}
