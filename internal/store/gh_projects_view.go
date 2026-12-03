package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The Projects (v2) and their items as the reads show them (Issue #105, design 5 章): only
// those of the specs asked for (the settings as the reading process last read them), so a
// project taken out of the settings is not shown before the next sync removes it.

// specsIn is "(?, ?, …)" for specs, with their values ("(”)" for none).
func specsIn(specs []string) (string, []any) {
	if len(specs) == 0 {
		return "('')", nil
	}
	args := make([]any, len(specs))
	for i, s := range specs {
		args[i] = s
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?, ", len(specs)), ", ") + ")", args
}

// GitHubProjectRows are the projects kept among specs ("owner/number" as kept), in the
// order of specs, with their counts of items.
func (s *Store) GitHubProjectRows(ctx context.Context, specs []string) ([]readmodel.GitHubProjectRow, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	in, args := specsIn(specs)
	rows, err := s.db.QueryContext(ctx, `SELECT p.spec, p.id, p.owner, p.owner_kind, p.number, p.title, p.closed, p.fields,
		p.hidden, p.missing, p.updated_at, p.complete_at, p.fetched_at, p.can_update,
		(SELECT count(*) FROM gh_project_items i WHERE p.id <> '' AND i.project_id = p.id),
		(SELECT count(*) FROM gh_project_items i WHERE p.id <> '' AND i.project_id = p.id AND i.state NOT IN ('closed', 'merged'))
		FROM gh_projects p WHERE p.spec IN `+in, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySpec := map[string]readmodel.GitHubProjectRow{}
	for rows.Next() {
		var p readmodel.GitHubProjectRow
		var fields string
		if err := rows.Scan(&p.Spec, &p.ID, &p.Owner, &p.OwnerKind, &p.Number, &p.Title, &p.Closed, &fields,
			&p.Hidden, &p.Missing, &p.UpdatedAt, &p.CompleteAt, &p.FetchedAt, &p.CanUpdate, &p.Items, &p.OpenItems); err != nil {
			return nil, err
		}
		_ = termsafe.Unmarshal([]byte(fields), &p.Fields)
		p.Title = oneLine(p.Title)
		for i := range p.Fields {
			f := &p.Fields[i]
			f.Name = oneLine(f.Name)
			for j := range f.Options {
				f.Options[j].Name = oneLine(f.Options[j].Name)
			}
			for j := range f.Iterations {
				f.Iterations[j].Title = oneLine(f.Iterations[j].Title)
			}
		}
		bySpec[p.Spec] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]readmodel.GitHubProjectRow, 0, len(bySpec))
	for _, sp := range specs {
		if p, ok := bySpec[sp]; ok {
			out = append(out, p)
			delete(bySpec, sp)
		}
	}
	return out, nil
}

// oneLine is s with its line breaks and tabs as spaces: the titles, names and values of
// GitHub's Projects are shown on one line (a title with a line break would make a line of
// its own in a list, that looks like asagao's). The termsafe driver keeps them.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\t\v\f  \u0085") {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '\t', '\v', '\f', ' ', ' ', '\u0085':
			return ' '
		}
		return r
	}, s)
}

const itemColumns = `i.id, i.project_id, i.position, i.type, i.content_id, i.repo, i.number, i.title, i.state, i.state_reason,
	i.author, i.author_association, i.assignees, i.labels, i.field_values, i.updated_at, i.content_updated_at, i.fetched_at`

func scanItem(row scanner, r *readmodel.GitHubItemRow, extra ...any) error {
	var assignees, labels, values, updated, contentUpdated string
	it := &r.Item
	dest := append([]any{&r.ID, &r.ProjectID, &r.Position, &it.Type, &it.ContentID, &it.Repo, &it.Number, &it.Title,
		&it.State, &it.StateReason, &it.Author, &it.AuthorAssociation, &assignees, &labels, &values, &updated,
		&contentUpdated, &r.FetchedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	it.ID = strings.TrimPrefix(r.ID, "gh:")
	it.ContentID = strings.TrimPrefix(it.ContentID, "gh:")
	_ = termsafe.Unmarshal([]byte(assignees), &it.Assignees)
	_ = termsafe.Unmarshal([]byte(labels), &it.Labels)
	_ = termsafe.Unmarshal([]byte(values), &it.Values)
	it.Title = oneLine(it.Title)
	for i := range it.Labels {
		it.Labels[i].Name = oneLine(it.Labels[i].Name)
	}
	for k, v := range it.Values {
		v.Text = oneLine(v.Text)
		it.Values[k] = v
	}
	it.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	it.ContentUpdatedAt, _ = time.Parse(time.RFC3339, contentUpdated)
	return nil
}

// GitHubItemRows are the items kept of the projects of specs (without their details), the
// projects in the order of specs, each project's items in its order.
func (s *Store) GitHubItemRows(ctx context.Context, specs []string) ([]readmodel.GitHubItemRow, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	in, args := specsIn(specs)
	rows, err := s.db.QueryContext(ctx, `SELECT `+itemColumns+`, p.spec FROM gh_project_items i
		JOIN gh_projects p ON p.id = i.project_id AND p.id <> ''
		WHERE p.spec IN `+in+` ORDER BY i.position, i.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySpec := map[string][]readmodel.GitHubItemRow{}
	for rows.Next() {
		var r readmodel.GitHubItemRow
		var spec string
		if err := scanItem(rows, &r, &spec); err != nil {
			return nil, err
		}
		bySpec[spec] = append(bySpec[spec], r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []readmodel.GitHubItemRow
	for _, sp := range specs {
		out = append(out, bySpec[sp]...)
		delete(bySpec, sp)
	}
	return out, nil
}

// storedComments is gh_project_items.comments as kept.
type storedComments struct {
	Comments []ghmodel.Comment `json:"comments"`
	Total    int               `json:"total"`
	Omitted  int               `json:"omitted"`
}

// GitHubItemRow is item id ("gh:PVTI_…") of a project of specs, with its details:
// readmodel.ErrNotFound when it is not kept, or its project is not among specs.
func (s *Store) GitHubItemRow(ctx context.Context, specs []string, id string) (readmodel.GitHubItemRow, error) {
	var r readmodel.GitHubItemRow
	if len(specs) == 0 {
		return r, readmodel.ErrNotFound
	}
	in, args := specsIn(specs)
	var body, comments, pulls string
	row := s.db.QueryRowContext(ctx, `SELECT `+itemColumns+`, i.body, i.comments, i.linked_pulls, i.details_fetched_at
		FROM gh_project_items i JOIN gh_projects p ON p.id = i.project_id AND p.id <> ''
		WHERE i.id = ? AND p.spec IN `+in, append([]any{ghID(id)}, args...)...)
	if err := scanItem(row, &r, &body, &comments, &pulls, &r.DetailsFetchedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return r, readmodel.ErrNotFound
		}
		return r, err
	}
	if r.DetailsFetchedAt != "" {
		d := &ghmodel.ItemDetails{Body: body, Comments: []ghmodel.Comment{}, LinkedPulls: []ghmodel.LinkedPull{}}
		var sc storedComments
		if comments != "" && termsafe.Unmarshal([]byte(comments), &sc) == nil {
			if sc.Comments != nil {
				d.Comments = sc.Comments
			}
			d.CommentsTotal, d.Omitted = sc.Total, sc.Omitted
		}
		if pulls != "" {
			_ = termsafe.Unmarshal([]byte(pulls), &d.LinkedPulls)
			if d.LinkedPulls == nil {
				d.LinkedPulls = []ghmodel.LinkedPull{}
			}
		}
		r.Details = d
	}
	return r, nil
}

// GitHubViewerLogin is the login of the token's account as the last sync saw it ("" none).
func (s *Store) GitHubViewerLogin(ctx context.Context) (string, error) { return s.viewerLogin(ctx) }
