package app

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/readmodel"
)

// CardFieldsState says what CardFieldChoices found for a project (#259, design-fields.md
// 7.2): its fields, or why there are none to choose.
type CardFieldsState int

const (
	// CardFieldsListed: the choices are the project's fields (maybe none).
	CardFieldsListed CardFieldsState = iota
	// CardFieldsNone: the project has no fields to choose (a local project, or one with
	// none).
	CardFieldsNone
	// CardFieldsPlan: Asana refused the project's field settings (402: a free plan).
	CardFieldsPlan
	// CardFieldsNotFetched: the project's fields are not fetched yet (a sync fetches them).
	CardFieldsNotFetched
)

// CardFieldChoices are the fields project's board cards can show, in the project's order
// (TUI's 「カードの表示」, design-fields.md 7.2): an Asana project's custom fields (Default
// those shown when none are chosen: important single / multi select ones), a GitHub
// Project's fields but its due date (shown on the card already), none of a local project.
func (q Query) CardFieldChoices(ctx context.Context, project string) ([]readmodel.CardFieldChoice, CardFieldsState, error) {
	switch {
	case isDesk(project):
		return nil, CardFieldsNone, nil
	case isGitHubID(project):
		p, err := q.githubProjectRow(ctx, project)
		if errors.Is(err, readmodel.ErrNotFound) {
			return nil, CardFieldsNotFetched, nil
		}
		if err != nil {
			return nil, CardFieldsListed, err
		}
		due := DueField(p.Fields)
		var out []readmodel.CardFieldChoice
		for _, f := range p.Fields {
			if f.ID != "" && f.ID != due {
				out = append(out, readmodel.CardFieldChoice{ID: f.ID, Name: f.Name, Type: f.Type})
			}
		}
		if len(out) == 0 {
			return nil, CardFieldsNone, nil
		}
		return out, CardFieldsListed, nil
	}
	fields, err := q.ProjectCustomFields(ctx, project)
	if err != nil {
		return nil, CardFieldsListed, err
	}
	if len(fields) == 0 {
		refused, err := q.ProjectCustomFieldsRefused(ctx, project)
		if err != nil {
			return nil, CardFieldsListed, err
		}
		if refused {
			return nil, CardFieldsPlan, nil
		}
		if fs, ok := q.QueryStore.(fieldsFetchedStore); ok {
			at, err := fs.ProjectCustomFieldsFetchedAt(ctx, project)
			if err != nil {
				return nil, CardFieldsListed, err
			}
			if at != "" { // fetched: the project has none
				return nil, CardFieldsNone, nil
			}
		}
		return nil, CardFieldsNotFetched, nil
	}
	out := make([]readmodel.CardFieldChoice, 0, len(fields))
	for _, f := range fields {
		out = append(out, readmodel.CardFieldChoice{ID: f.GID, Name: f.Name, Type: f.Type,
			Default: CardFieldDefault(f)})
	}
	return out, CardFieldsListed, nil
}

// fieldsFetchedStore tells when a project's custom field settings were last fetched (""
// never; *store.Store). A store without it cannot tell: none is "not fetched".
type fieldsFetchedStore interface {
	ProjectCustomFieldsFetchedAt(ctx context.Context, projectGID string) (string, error)
}

// CardFieldDefault reports whether a board card shows field f of an Asana task when no
// fields are chosen: an important single / multi select field (as the list's marks).
func CardFieldDefault(f readmodel.CustomFieldView) bool {
	return f.Important && (f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum)
}
