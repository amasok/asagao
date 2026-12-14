package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/amasok/asagao/internal/github/model"
)

// Writing to GitHub's projects (Issue #106, design 3・5・6 章): the fields of items. The
// documents are fixed; every id and value goes in the variables (none is written into a
// document), and every id is checked to be a node id before anything is sent.

// MaxItemValues is the most items asked for in one ItemValues.
const MaxItemValues = 50

// MaxFieldSets is the most fields set in one SetFields (one request, one alias each).
const MaxFieldSets = 10

const itemValuesQuery = `query ItemValues($ids: [ID!]!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  nodes(ids: $ids) { ... on ProjectV2Item { id isArchived project { id }
    fieldValues(first: 50) { nodes {
      ... on ProjectV2ItemFieldSingleSelectValue { optionId field { ... on ProjectV2FieldCommon { id } } }
      ... on ProjectV2ItemFieldIterationValue { iterationId field { ... on ProjectV2FieldCommon { id } } }
      ... on ProjectV2ItemFieldDateValue { date field { ... on ProjectV2FieldCommon { id } } }
      ... on ProjectV2ItemFieldNumberValue { number field { ... on ProjectV2FieldCommon { id } } }
      ... on ProjectV2ItemFieldTextValue { text field { ... on ProjectV2FieldCommon { id } } }
    } } } }
}`

// ItemValues reads the values of items ids (node ids, without "gh:"; at most
// MaxItemValues) as GitHub holds them now. An id GitHub gives nothing for is in Missing.
func (c *Client) ItemValues(ctx context.Context, ids []string) (model.ItemValuesAnswer, error) {
	if len(ids) == 0 || len(ids) > MaxItemValues {
		return model.ItemValuesAnswer{}, &APIError{Status: http.StatusOK, Message: "between 1 and 50 items are asked"}
	}
	for _, id := range ids {
		if !ValidNodeID(id) {
			return model.ItemValuesAnswer{}, &APIError{Status: http.StatusOK, Message: "an item asked is not of its form"}
		}
	}
	r, err := c.Query(ctx, itemValuesQuery, map[string]any{"ids": ids})
	if err != nil {
		return model.ItemValuesAnswer{}, err
	}
	var d struct {
		head
		Nodes []*struct {
			ID         string `json:"id"`
			IsArchived bool   `json:"isArchived"`
			Project    *struct {
				ID string `json:"id"`
			} `json:"project"`
			FieldValues rawFieldValues `json:"fieldValues"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || len(d.Nodes) != len(ids) {
		return model.ItemValuesAnswer{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := model.ItemValuesAnswer{Items: map[string]model.ItemValues{}, Viewer: d.viewer(), Rate: r.Rate}
	for i, n := range d.Nodes {
		// nodes answers in the order asked: an id of another item, or of no item, is missing.
		if n == nil || n.ID != ids[i] || n.Project == nil || !ValidNodeID(n.Project.ID) {
			out.Missing = append(out.Missing, ids[i])
			continue
		}
		out.Items[n.ID] = model.ItemValues{ID: n.ID, Project: n.Project.ID, Archived: n.IsArchived, Values: n.FieldValues.values()}
	}
	return out, nil
}

// setFieldsMutation is the mutation of n fields: alias s<i> sets field $f<i> of item $i<i>
// of project $p<i> to $v<i>, alias c<i> clears it. Only the numbers i are written into it.
func setFieldsMutation(clear []bool) string {
	var params, body strings.Builder
	for i, c := range clear {
		fmt.Fprintf(&params, "$p%d: ID!, $i%d: ID!, $f%d: ID!", i, i, i)
		if c {
			fmt.Fprintf(&body, "  c%d: clearProjectV2ItemFieldValue(input: {projectId: $p%d, itemId: $i%d, fieldId: $f%d}) { projectV2Item { id } }\n", i, i, i, i)
		} else {
			fmt.Fprintf(&params, ", $v%d: ProjectV2FieldValue!", i)
			fmt.Fprintf(&body, "  s%d: updateProjectV2ItemFieldValue(input: {projectId: $p%d, itemId: $i%d, fieldId: $f%d, value: $v%d}) { projectV2Item { id } }\n", i, i, i, i, i)
		}
		if i < len(clear)-1 {
			params.WriteString(", ")
		}
	}
	return "mutation SetFields(" + params.String() + ") {\n" + body.String() + "}"
}

// mutationValue is the ProjectV2FieldValue input of value v of a field of type typ.
func mutationValue(typ string, v any) (map[string]any, bool) {
	switch x := v.(type) {
	case string:
		switch typ {
		case model.FieldSingleSelect:
			return map[string]any{"singleSelectOptionId": x}, ValidNodeID(x)
		case model.FieldIteration:
			return map[string]any{"iterationId": x}, ValidNodeID(x)
		case model.FieldDate:
			return map[string]any{"date": x}, validDate(x)
		case model.FieldText:
			return map[string]any{"text": x}, len(x) <= maxTextValue
		}
	case float64:
		if typ == model.FieldNumber && !math.IsNaN(x) && !math.IsInf(x, 0) {
			return map[string]any{"number": x}, true
		}
	}
	return nil, false
}

// SetFields sets (or clears: a nil Value) the fields sets (1 to MaxFieldSets) in one
// request. Each set's own error is in errs (nil: done), from the GraphQL errors whose path
// is its alias; err is the request's (nothing may have been done, or all of it: the
// caller reads the values again before sending again).
func (c *Client) SetFields(ctx context.Context, sets []model.FieldSet) (errs []error, err error) {
	if len(sets) == 0 || len(sets) > MaxFieldSets {
		return nil, &APIError{Status: http.StatusOK, Message: "between 1 and 10 fields are set"}
	}
	clear := make([]bool, len(sets))
	vars := map[string]any{}
	for i, s := range sets {
		if !ValidNodeID(s.Project) || !ValidNodeID(s.Item) || !ValidNodeID(s.Field) {
			return nil, &APIError{Status: http.StatusOK, Message: "an id to set is not of its form"}
		}
		vars[fmt.Sprintf("p%d", i)], vars[fmt.Sprintf("i%d", i)], vars[fmt.Sprintf("f%d", i)] = s.Project, s.Item, s.Field
		if s.Value == nil {
			clear[i] = true
			continue
		}
		v, ok := mutationValue(s.Type, s.Value)
		if !ok {
			return nil, &APIError{Status: http.StatusOK, Message: "a value to set is not of its field's type"}
		}
		vars[fmt.Sprintf("v%d", i)] = v
	}
	r, err := c.Query(ctx, setFieldsMutation(clear), vars)
	if err != nil {
		return nil, err
	}
	var d map[string]*struct {
		Item *struct {
			ID string `json:"id"`
		} `json:"projectV2Item"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return nil, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	errs = make([]error, len(sets))
	for i := range sets {
		alias := fmt.Sprintf("s%d", i)
		if clear[i] {
			alias = fmt.Sprintf("c%d", i)
		}
		for _, e := range r.Errors {
			if len(e.Path) > 0 && e.Path[0] == alias {
				errs[i] = &APIError{Status: http.StatusOK, Message: e.Message, Type: e.Type, Path: e.Path}
				break
			}
		}
		if errs[i] == nil && (d[alias] == nil || d[alias].Item == nil) {
			errs[i] = &APIError{Status: http.StatusOK, Message: "GitHub did not say the field was set"}
		}
	}
	return errs, nil
}

// SecondaryLimit reports whether e is GitHub's secondary rate limit without a time to wait
// (a 403 saying so, or any 429: too many requests is a limit whatever its text; one with
// Retry-After is a *RateLimitedError). The request waits, it is not refused (Issue #246:
// an approval's entry stays approved).
func (e *APIError) SecondaryLimit() bool {
	return e.Status == http.StatusTooManyRequests ||
		e.Status == http.StatusForbidden && strings.Contains(strings.ToLower(e.Message), "secondary rate limit")
}

// GraphQLType is e's GraphQL error type (INSUFFICIENT_SCOPES, FORBIDDEN, NOT_FOUND, …), ""
// for none.
func (e *APIError) GraphQLType() string { return e.Type }

// GraphQLMessage is GitHub's message of e (cut to its bound by the client).
func (e *APIError) GraphQLMessage() string { return e.Message }

// Answered reports whether GitHub answered the request with a refusal of what was asked
// (GraphQL errors without data, or a 4xx): sending it again gets the same answer. An
// answer cut off, not of its form, or a 5xx is not one (it may not say what was done).
func (e *APIError) Answered() bool { return e.Refused }

// IsSecondaryLimit is (*APIError).SecondaryLimit of err.
func IsSecondaryLimit(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.SecondaryLimit()
}

// ErrorType is (*APIError).GraphQLType of err ("" for another error).
func ErrorType(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Type
	}
	return ""
}
