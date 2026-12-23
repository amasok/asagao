package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/amasok/asagao/internal/github/model"
)

// Comments on issues and pull requests (Issue #327, design-327.md 4 章): one made, and the
// look for one whose answer was lost, as send.go does for the drafts and the issues.

const addCommentMutation = `mutation AddComment($s: ID!, $b: String!) {
  addComment(input: {subjectId: $s, body: $b}) { commentEdge { node { id } } }
}`

// AddComment comments body on subject (the node id of an issue or a pull request): the
// comment's id. An error without an answer may have made it (as CreateDraft's).
func (c *Client) AddComment(ctx context.Context, subject, body string) (model.Made, error) {
	if !ValidNodeID(subject) || body == "" || !validText(body, maxSendBody) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "a comment to make is not of its form", Refused: true}
	}
	r, err := c.Query(ctx, addCommentMutation, map[string]any{"s": subject, "b": body})
	if err != nil {
		return model.Made{}, createErr(err)
	}
	var d struct {
		Edge *struct {
			Node *struct {
				ID string `json:"id"`
			} `json:"node"`
		} `json:"commentEdge"`
	}
	if err := mutationResult(r, "addComment", &d); err != nil {
		return model.Made{}, createErr(err)
	}
	if d.Edge == nil || d.Edge.Node == nil || !ValidNodeID(d.Edge.Node.ID) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "the comment made is not of its form"}
	}
	return model.Made{ID: d.Edge.Node.ID, Date: r.Date}, nil
}

const findCommentsQuery = `query FindComments($s: ID!, $after: String) {
  rateLimit { remaining resetAt cost }
  node(id: $s) {
    ... on Issue { comments(first: 50, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) { ...found } }
    ... on PullRequest { comments(first: 50, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) { ...found } }
  }
}
fragment found on IssueCommentConnection {
  pageInfo { hasNextPage endCursor }
  nodes { id body viewerDidAuthor createdAt updatedAt }
}`

// FindComments looks at a page of the comments on subject, the last updated first, after
// cursor after ("" for the newest), for those the viewer wrote whose body ends with marker.
// Oldest is the oldest update on the page: a comment made later is not after it.
func (c *Client) FindComments(ctx context.Context, subject, marker, after string) (model.FoundPage, error) {
	if !ValidNodeID(subject) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "an issue to look in is not of its form"}
	}
	vars := map[string]any{"s": subject, "after": nil}
	if after != "" {
		vars["after"] = after
	}
	r, err := c.Query(ctx, findCommentsQuery, vars)
	if errors.Is(err, ErrTooLarge) { // GitHub answered, though not with what can be read
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the comments are too large to read"}
	}
	if err != nil {
		return model.FoundPage{}, err
	}
	var d struct {
		Node *struct {
			Comments *struct {
				PageInfo struct {
					HasNext bool   `json:"hasNextPage"`
					End     string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*struct {
					ID        string    `json:"id"`
					Body      string    `json:"body"`
					Mine      bool      `json:"viewerDidAuthor"`
					CreatedAt time.Time `json:"createdAt"`
					UpdatedAt time.Time `json:"updatedAt"`
				} `json:"nodes"`
			} `json:"comments"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Node == nil || d.Node.Comments == nil {
		e := &APIError{Status: http.StatusOK, Message: "the comments are not in the answer"}
		if err == nil && len(r.Errors) > 0 {
			e.Type, e.Message = r.Errors[0].Type, r.Errors[0].Message
		}
		return model.FoundPage{}, e
	}
	cs := d.Node.Comments
	out := model.FoundPage{Cursor: cs.PageInfo.End, More: cs.PageInfo.HasNext, Seen: len(cs.Nodes), Date: r.Date}
	if out.More && (out.Cursor == "" || len(out.Cursor) > 1000) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the cursor is not of its form"}
	}
	for _, n := range cs.Nodes {
		if n == nil || !ValidNodeID(n.ID) {
			continue
		}
		if !n.UpdatedAt.IsZero() && (out.Oldest.IsZero() || n.UpdatedAt.Before(out.Oldest)) {
			out.Oldest = n.UpdatedAt
		}
		if n.Mine && endsWithMarker(n.Body, marker) {
			out.Found = append(out.Found, model.Found{ID: n.ID, CreatedAt: n.CreatedAt})
		}
	}
	return out, nil
}
