package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
)

// Sending desk tasks to GitHub (Issue #106 段 3, design 8 章): a draft made in a project,
// or an issue made in a repository and added to a project, and the looks for what a create
// whose answer was lost made (by the marker its body ends with). As for the fields, the
// documents are fixed and every id and text goes in the variables.

// The bounds of what is sent (outbox's, checked again here: nothing longer leaves).
const (
	maxSendTitle = 256
	maxSendBody  = 65536
	// FindDraftsPage and FindIssuesPage are how many items (issues) one look reads.
	FindDraftsPage = 100
	FindIssuesPage = 50
)

func validText(s string, n int) bool { return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n }

// createErr is err of a create as the sender is to read it: an error of no GraphQL type in
// an answer of 200 (GitHub's timeout while executing: "Something went wrong …") is not a
// refusal, for the create may have been made (looked for by its marker); a 4xx, or an
// error of a type, still is.
func createErr(err error) error {
	var e *APIError
	if errors.As(err, &e) && e.Refused && e.Type == "" && e.Status < 400 {
		c := *e
		c.Refused = false
		return &c
	}
	return err
}

// mutationResult reads the result of mutation name in r: what GitHub answered for it, or
// GitHub's refusal (an *APIError, Refused) when it gave an error for it and no result.
func mutationResult(r Response, name string, v any) error {
	var d map[string]json.RawMessage
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	raw, ok := d[name]
	if !ok || string(raw) == "null" {
		for _, e := range r.Errors {
			if len(e.Path) == 0 || e.Path[0] == name {
				return &APIError{Status: http.StatusOK, Message: e.Message, Type: e.Type, Path: e.Path, Refused: true}
			}
		}
		return &APIError{Status: http.StatusOK, Message: "GitHub did not say it was made"}
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	return nil
}

const createDraftMutation = `mutation CreateDraft($p: ID!, $t: String!, $b: String!) {
  addProjectV2DraftIssue(input: {projectId: $p, title: $t, body: $b}) { projectItem { id } }
}`

// CreateDraft makes a draft titled title with body in project (node ids without "gh:"):
// its project item's id. An error without an answer (a transport's, a 5xx, an answer not
// of its form) may have made it.
func (c *Client) CreateDraft(ctx context.Context, project, title, body string) (model.Made, error) {
	if !ValidNodeID(project) || !validText(title, maxSendTitle) || !validText(body, maxSendBody) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "a draft to make is not of its form"}
	}
	r, err := c.Query(ctx, createDraftMutation, map[string]any{"p": project, "t": title, "b": body})
	if err != nil {
		return model.Made{}, createErr(err)
	}
	var d struct {
		Item *struct {
			ID string `json:"id"`
		} `json:"projectItem"`
	}
	if err := mutationResult(r, "addProjectV2DraftIssue", &d); err != nil {
		return model.Made{}, createErr(err)
	}
	if d.Item == nil || !ValidNodeID(d.Item.ID) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "the item made is not of its form"}
	}
	return model.Made{ID: d.Item.ID, Date: r.Date}, nil
}

const createIssueMutation = `mutation CreateIssue($r: ID!, $t: String!, $b: String!) {
  createIssue(input: {repositoryId: $r, title: $t, body: $b}) { issue { id number } }
}`

// CreateIssue makes an issue titled title with body in repository repo (its node id).
func (c *Client) CreateIssue(ctx context.Context, repo, title, body string) (model.Made, error) {
	if !ValidNodeID(repo) || !validText(title, maxSendTitle) || !validText(body, maxSendBody) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "an issue to make is not of its form"}
	}
	r, err := c.Query(ctx, createIssueMutation, map[string]any{"r": repo, "t": title, "b": body})
	if err != nil {
		return model.Made{}, createErr(err)
	}
	var d struct {
		Issue *struct {
			ID     string `json:"id"`
			Number int    `json:"number"`
		} `json:"issue"`
	}
	if err := mutationResult(r, "createIssue", &d); err != nil {
		return model.Made{}, createErr(err)
	}
	if d.Issue == nil || !ValidNodeID(d.Issue.ID) || d.Issue.Number <= 0 {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "the issue made is not of its form"}
	}
	return model.Made{ID: d.Issue.ID, Number: d.Issue.Number, Date: r.Date}, nil
}

const addToProjectMutation = `mutation AddToProject($p: ID!, $c: ID!) {
  addProjectV2ItemById(input: {projectId: $p, contentId: $c}) { item { id } }
}`

// AddToProject adds content (an issue's node id) to project: the item's id (the same item
// however often it is asked).
func (c *Client) AddToProject(ctx context.Context, project, content string) (model.Made, error) {
	if !ValidNodeID(project) || !ValidNodeID(content) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "an item to add is not of its form"}
	}
	r, err := c.Query(ctx, addToProjectMutation, map[string]any{"p": project, "c": content})
	if err != nil {
		return model.Made{}, err
	}
	var d struct {
		Item *struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	if err := mutationResult(r, "addProjectV2ItemById", &d); err != nil {
		return model.Made{}, err
	}
	if d.Item == nil || !ValidNodeID(d.Item.ID) {
		return model.Made{}, &APIError{Status: http.StatusOK, Message: "the item added is not of its form"}
	}
	return model.Made{ID: d.Item.ID, Date: r.Date}, nil
}

const repoForIssuesQuery = `query RepoForIssues($o: String!, $n: String!) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) { id hasIssuesEnabled }
}`

// RepoForIssues reads repository owner/name's node id, and whether it takes issues. A
// repository GitHub gives nothing for is an *APIError of type NOT_FOUND.
func (c *Client) RepoForIssues(ctx context.Context, repo string) (model.Repo, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !ValidLogin(owner) || name == "" || len(name) > 100 {
		return model.Repo{}, &APIError{Status: http.StatusOK, Message: "the repository is not of its form"}
	}
	r, err := c.Query(ctx, repoForIssuesQuery, map[string]any{"o": owner, "n": name})
	if err != nil {
		return model.Repo{}, err
	}
	var d struct {
		Repo *struct {
			ID     string `json:"id"`
			Issues bool   `json:"hasIssuesEnabled"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.Repo{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repo == nil {
		e := &APIError{Status: http.StatusOK, Message: "the repository was not found", Type: "NOT_FOUND", Refused: true}
		if len(r.Errors) > 0 && r.Errors[0].Type != "" {
			e.Type, e.Message = r.Errors[0].Type, r.Errors[0].Message
		}
		return model.Repo{}, e
	}
	if !ValidNodeID(d.Repo.ID) {
		return model.Repo{}, &APIError{Status: http.StatusOK, Message: "the repository's id is not of its form"}
	}
	return model.Repo{ID: d.Repo.ID, IssuesEnabled: d.Repo.Issues, Date: r.Date}, nil
}

// endsWithMarker reports whether body ends with marker (an exact text: outbox.GitHubMarker).
func endsWithMarker(body, marker string) bool {
	return marker != "" && strings.HasSuffix(strings.TrimRight(body, " \t\r\n"), marker)
}

const findDraftsQuery = `query FindDrafts($p: ID!, $before: String) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  node(id: $p) { ... on ProjectV2 { items(last: 100, before: $before) {
    pageInfo { hasPreviousPage startCursor }
    nodes { id type content { ... on DraftIssue { body createdAt creator { ... on User { id } ... on Bot { id } } } } }
  } } }
}`

// FindDrafts looks at a page of project's items from the end (newest first: new items are
// added last), before cursor before ("" for the end), for drafts made by viewer whose body
// ends with marker.
func (c *Client) FindDrafts(ctx context.Context, project, viewer, marker, before string) (model.FoundPage, error) {
	if !ValidNodeID(project) || !ValidNodeID(viewer) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "a project to look in is not of its form"}
	}
	vars := map[string]any{"p": project, "before": nil}
	if before != "" {
		vars["before"] = before
	}
	r, err := c.Query(ctx, findDraftsQuery, vars)
	if err != nil {
		return model.FoundPage{}, err
	}
	var d struct {
		Node *struct {
			Items *struct {
				PageInfo struct {
					HasPrevious bool   `json:"hasPreviousPage"`
					Start       string `json:"startCursor"`
				} `json:"pageInfo"`
				Nodes []*struct {
					ID      string `json:"id"`
					Type    string `json:"type"`
					Content *struct {
						Body      string    `json:"body"`
						CreatedAt time.Time `json:"createdAt"`
						Creator   *struct {
							ID string `json:"id"`
						} `json:"creator"`
					} `json:"content"`
				} `json:"nodes"`
			} `json:"items"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Node == nil || d.Node.Items == nil {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the project's items are not in the answer"}
	}
	items := d.Node.Items
	out := model.FoundPage{Cursor: items.PageInfo.Start, More: items.PageInfo.HasPrevious, Seen: len(items.Nodes), Date: r.Date}
	if out.More && (out.Cursor == "" || len(out.Cursor) > 1000) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the cursor is not of its form"}
	}
	for _, n := range items.Nodes {
		if n == nil || n.Content == nil || n.Type != "DRAFT_ISSUE" || !ValidNodeID(n.ID) {
			continue
		}
		if out.Oldest.IsZero() || n.Content.CreatedAt.Before(out.Oldest) {
			out.Oldest = n.Content.CreatedAt
		}
		if n.Content.Creator == nil || n.Content.Creator.ID != viewer || !endsWithMarker(n.Content.Body, marker) {
			continue
		}
		out.Found = append(out.Found, model.Found{ID: n.ID, CreatedAt: n.Content.CreatedAt})
	}
	return out, nil
}

const findIssuesQuery = `query FindIssues($o: String!, $n: String!, $login: String!, $after: String) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    issues(first: 50, after: $after, orderBy: {field: CREATED_AT, direction: DESC}, filterBy: {createdBy: $login}) {
      pageInfo { hasNextPage endCursor }
      nodes { id number body createdAt }
    }
  }
}`

// FindIssues looks at a page of the issues login made in repo, newest first, after cursor
// after ("" for the newest), for those whose body ends with marker.
func (c *Client) FindIssues(ctx context.Context, repo, login, marker, after string) (model.FoundPage, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !ValidLogin(owner) || name == "" || len(name) > 100 || !ValidLogin(login) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "a repository to look in is not of its form"}
	}
	vars := map[string]any{"o": owner, "n": name, "login": login, "after": nil}
	if after != "" {
		vars["after"] = after
	}
	r, err := c.Query(ctx, findIssuesQuery, vars)
	if err != nil {
		return model.FoundPage{}, err
	}
	var d struct {
		Repo *struct {
			Issues *struct {
				PageInfo struct {
					HasNext bool   `json:"hasNextPage"`
					End     string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*struct {
					ID        string    `json:"id"`
					Number    int       `json:"number"`
					Body      string    `json:"body"`
					CreatedAt time.Time `json:"createdAt"`
				} `json:"nodes"`
			} `json:"issues"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Repo == nil || d.Repo.Issues == nil {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the repository's issues are not in the answer"}
	}
	is := d.Repo.Issues
	out := model.FoundPage{Cursor: is.PageInfo.End, More: is.PageInfo.HasNext, Seen: len(is.Nodes), Date: r.Date}
	if out.More && (out.Cursor == "" || len(out.Cursor) > 1000) {
		return model.FoundPage{}, &APIError{Status: http.StatusOK, Message: "the cursor is not of its form"}
	}
	for _, n := range is.Nodes {
		if n == nil || !ValidNodeID(n.ID) {
			continue
		}
		if out.Oldest.IsZero() || n.CreatedAt.Before(out.Oldest) {
			out.Oldest = n.CreatedAt
		}
		if endsWithMarker(n.Body, marker) {
			out.Found = append(out.Found, model.Found{ID: n.ID, Number: n.Number, CreatedAt: n.CreatedAt})
		}
	}
	return out, nil
}

// ViewerAt is Viewer with GitHub's time of the answer (zero when it gave none).
func (c *Client) ViewerAt(ctx context.Context) (Viewer, time.Time, error) {
	r, err := c.Query(ctx, viewerQuery, nil)
	if err != nil {
		return Viewer{}, time.Time{}, err
	}
	v, err := viewerOf(r)
	return v, r.Date, err
}
