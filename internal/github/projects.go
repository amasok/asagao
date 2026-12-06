package github

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
)

// GitHub Projects (v2) (Issue #105, design 2 章): the projects of the settings in one query,
// their items a page at a time, and an item's details. As the pull requests' queries, the
// documents are fixed (the projects' query is made from a fixed form with numbered
// aliases only) and every value is a variable.

// The bounds of a project (design 4 章).
const (
	ItemPageSize     = 100 // items in one page (50 and 25 when GitHub fails a heavy page)
	maxProjectTitle  = 256 // characters
	maxFields        = 50
	maxFieldName     = 100 // characters, of a field, an option, an iteration, a label
	maxOptions       = 50
	maxIterations    = 100
	maxAssignees     = 10
	maxLabels        = 20
	maxTextValue     = 1 << 10   // bytes of a text field's value
	maxItemBody      = 64 << 10  // bytes of an item's body
	maxItemComments  = 30        // the newest
	maxLinkedPulls   = 10        // the pull requests closing an issue
	maxItemDetails   = 256 << 10 // bytes of an item's body and comments together
	maxFieldValues   = 50
	maxCursor        = 1024
	maxProjectNumber = 999_999_999
)

const projectFields = `
fragment Project on ProjectV2 {
  id number title closed updatedAt viewerCanUpdate
  owner { __typename ... on User { login } ... on Organization { login } }
  fields(first: 50) { nodes {
    ... on ProjectV2FieldCommon { id name dataType }
    ... on ProjectV2SingleSelectField { options { id name color } }
    ... on ProjectV2IterationField { configuration {
      iterations { id title startDate duration }
      completedIterations { id title startDate duration } } }
  } }
}`

// projectsQuery is the query of n projects (1 to settings.MaxGitHubProjects): alias p<i>
// asks for project $n<i> of owner $o<i>. Only the numbers i are written into it.
func projectsQuery(n int) string {
	var b strings.Builder
	b.WriteString("query Projects(")
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "$o%d: String!, $n%d: Int!", i, i)
	}
	b.WriteString(") {\n  viewer { id login }\n  rateLimit { remaining resetAt cost }\n")
	for i := range n {
		fmt.Fprintf(&b, "  p%d: repositoryOwner(login: $o%d) { ... on ProjectV2Owner { projectV2(number: $n%d) { ...Project } } }\n", i, i, i)
	}
	b.WriteString("}")
	return b.String() + projectFields
}

// Projects asks for the projects specs ("owner/number", checked by the settings; at most
// settings.MaxGitHubProjects). Each one GitHub does not give is in Missing with its reason:
// a token that may not read projects at all (INSUFFICIENT_SCOPES, whether GitHub refuses the
// whole query or each project) makes every one missing for the scope, without an error.
func (c *Client) Projects(ctx context.Context, specs []string) (model.ProjectsAnswer, error) {
	out := model.ProjectsAnswer{Missing: map[string]string{}}
	type asked struct {
		spec   string
		owner  string
		number int
	}
	var ask []asked
	for _, s := range specs {
		owner, num, ok := strings.Cut(s, "/")
		n, err := strconv.Atoi(num)
		if !ok || !settings.ValidGitHubProject(s) || err != nil || n <= 0 || n > maxProjectNumber || len(ask) == settings.MaxGitHubProjects {
			out.Missing[s] = model.MissingNotFound
			continue
		}
		ask = append(ask, asked{spec: s, owner: owner, number: n})
	}
	if len(ask) == 0 {
		return out, nil
	}
	vars := map[string]any{}
	for i, a := range ask {
		vars[fmt.Sprintf("o%d", i)] = a.owner
		vars[fmt.Sprintf("n%d", i)] = a.number
	}
	r, err := c.Query(ctx, projectsQuery(len(ask)), vars)
	if err != nil {
		if e, ok := err.(*APIError); ok && e.Type == "INSUFFICIENT_SCOPES" {
			for _, a := range ask {
				out.Missing[a.spec] = model.MissingScope
			}
			return out, nil
		}
		return model.ProjectsAnswer{}, err
	}
	var d map[string]json.RawMessage
	var h head
	if json.Unmarshal(r.Data, &d) != nil || json.Unmarshal(r.Data, &h) != nil {
		return model.ProjectsAnswer{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out.Viewer, out.Rate = h.viewer(), r.Rate
	for i, a := range ask {
		alias := fmt.Sprintf("p%d", i)
		var o *struct {
			ProjectV2 *rawProject `json:"projectV2"`
		}
		if raw := d[alias]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &o)
		}
		if o != nil && o.ProjectV2 != nil {
			if p, ok := o.ProjectV2.project(a.spec, a.number); ok {
				out.Projects = append(out.Projects, p)
				continue
			}
		}
		out.Missing[a.spec] = missingReason(r.Errors, alias)
	}
	return out, nil
}

// missingReason is why the project of alias was not given, from the errors of the answer.
func missingReason(errs []GraphQLError, alias string) string {
	reason := model.MissingNotFound
	for _, e := range errs {
		if len(e.Path) > 0 && e.Path[0] != alias {
			continue
		}
		switch {
		case e.Type == "INSUFFICIENT_SCOPES":
			return model.MissingScope
		case e.Type == "FORBIDDEN" && strings.Contains(e.Message, "SAML"):
			reason = model.MissingSSO
		}
	}
	return reason
}

type rawProject struct {
	ID        string    `json:"id"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Closed    bool      `json:"closed"`
	UpdatedAt time.Time `json:"updatedAt"`
	CanUpdate bool      `json:"viewerCanUpdate"`
	Owner     *struct {
		Typename string `json:"__typename"`
		Login    string `json:"login"`
	} `json:"owner"`
	Fields struct {
		Nodes []*struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			DataType string `json:"dataType"`
			Options  []*struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Color string `json:"color"`
			} `json:"options"`
			Configuration *struct {
				Iterations          []*rawIteration `json:"iterations"`
				CompletedIterations []*rawIteration `json:"completedIterations"`
			} `json:"configuration"`
		} `json:"nodes"`
	} `json:"fields"`
}

type rawIteration struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	StartDate string `json:"startDate"`
	Duration  int    `json:"duration"`
}

var fieldTypes = map[string]string{"SINGLE_SELECT": model.FieldSingleSelect, "ITERATION": model.FieldIteration,
	"DATE": model.FieldDate, "NUMBER": model.FieldNumber, "TEXT": model.FieldText}

var optionColors = map[string]bool{"GRAY": true, "BLUE": true, "GREEN": true, "YELLOW": true, "ORANGE": true,
	"RED": true, "PINK": true, "PURPLE": true}

// project checks and maps the raw project: false when its id, number or owner is not of
// their form, or not the one asked.
func (r *rawProject) project(spec string, number int) (model.Project, bool) {
	if !ValidNodeID(r.ID) || r.Number != number || r.Owner == nil || !ValidLogin(r.Owner.Login) ||
		!strings.EqualFold(r.Owner.Login, spec[:strings.IndexByte(spec, '/')]) {
		return model.Project{}, false
	}
	kind := model.OwnerUser
	if r.Owner.Typename == "Organization" {
		kind = model.OwnerOrg
	}
	p := model.Project{Spec: spec, ID: r.ID, Owner: r.Owner.Login, OwnerKind: kind, Number: number,
		Title: oneLine(r.Title, maxProjectTitle), Closed: r.Closed, UpdatedAt: r.UpdatedAt, CanUpdate: r.CanUpdate,
		Fields: []model.ProjectField{}}
	for _, n := range r.Fields.Nodes {
		if n == nil || len(p.Fields) == maxFields {
			continue
		}
		typ := fieldTypes[n.DataType]
		name := oneLine(n.Name, maxFieldName)
		if typ == "" || !ValidNodeID(n.ID) || name == "" {
			continue // the fields GitHub provides (title, assignees, …) and the unknown ones
		}
		f := model.ProjectField{ID: n.ID, Name: name, Type: typ}
		switch typ {
		case model.FieldSingleSelect:
			for _, o := range n.Options {
				if o == nil || !ValidNodeID(o.ID) || len(f.Options) == maxOptions {
					continue
				}
				color := ""
				if optionColors[o.Color] {
					color = o.Color
				}
				f.Options = append(f.Options, model.FieldOption{ID: o.ID, Name: oneLine(o.Name, maxFieldName), Color: color})
			}
		case model.FieldIteration:
			if n.Configuration != nil {
				add := func(its []*rawIteration, done bool) {
					for _, it := range its {
						if it == nil || !ValidNodeID(it.ID) || !validDate(it.StartDate) || it.Duration <= 0 || it.Duration > 3650 || len(f.Iterations) == maxIterations {
							continue
						}
						f.Iterations = append(f.Iterations, model.Iteration{ID: it.ID, Title: oneLine(it.Title, maxFieldName), Start: it.StartDate, Days: it.Duration, Completed: done})
					}
				}
				add(n.Configuration.Iterations, false)
				add(n.Configuration.CompletedIterations, true)
			}
		}
		p.Fields = append(p.Fields, f)
	}
	return p, true
}

const projectItemsQuery = `query ProjectItems($id: ID!, $first: Int!, $after: String) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  node(id: $id) { ... on ProjectV2 {
    items(first: $first, after: $after) {
      pageInfo { hasNextPage endCursor }
      nodes {
        id type isArchived updatedAt
        fieldValues(first: 50) { nodes {
          ... on ProjectV2ItemFieldSingleSelectValue { optionId field { ... on ProjectV2FieldCommon { id } } }
          ... on ProjectV2ItemFieldIterationValue { iterationId field { ... on ProjectV2FieldCommon { id } } }
          ... on ProjectV2ItemFieldDateValue { date field { ... on ProjectV2FieldCommon { id } } }
          ... on ProjectV2ItemFieldNumberValue { number field { ... on ProjectV2FieldCommon { id } } }
          ... on ProjectV2ItemFieldTextValue { text field { ... on ProjectV2FieldCommon { id } } }
        } }
        content {
          ... on Issue { id number title issueState: state stateReason updatedAt authorAssociation
            repository { nameWithOwner } author { login }
            assignees(first: 10) { nodes { login } } labels(first: 20) { nodes { name color } } }
          ... on PullRequest { id number title pullState: state isDraft updatedAt authorAssociation
            repository { nameWithOwner } author { login }
            assignees(first: 10) { nodes { login } } labels(first: 20) { nodes { name color } } }
          ... on DraftIssue { id title updatedAt creator { login } assignees(first: 10) { nodes { login } } }
        }
      }
    }
  } }
}`

// ProjectItems is one page of project id's items (a node id, without "gh:"), first of them
// (1-100) after cursor after ("" the first page). A project GitHub does not give is
// model.ErrItemNotFound's kin: an *APIError saying so.
func (c *Client) ProjectItems(ctx context.Context, id, after string, first int) (model.ItemPage, error) {
	if !ValidNodeID(id) || first < 1 || first > ItemPageSize || len(after) > maxCursor {
		return model.ItemPage{}, &APIError{Status: http.StatusOK, Message: "the project or the page asked is not of its form"}
	}
	r, err := c.Query(ctx, projectItemsQuery, map[string]any{"id": id, "first": first, "after": nilIfEmpty(after)})
	if err != nil {
		return model.ItemPage{}, err
	}
	var d struct {
		head
		Node *struct {
			Items *struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*rawItem `json:"nodes"`
			} `json:"items"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.ItemPage{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Node == nil || d.Node.Items == nil {
		msg := "the project was not found (or is not visible to this token)"
		e := &APIError{Status: http.StatusOK, Message: msg, Type: "NOT_FOUND"}
		if len(r.Errors) > 0 {
			e.Message, e.Type = r.Errors[0].Message, r.Errors[0].Type
		}
		return model.ItemPage{}, e
	}
	p := model.ItemPage{Viewer: d.viewer(), Rate: r.Rate}
	for _, n := range d.Node.Items.Nodes {
		if n == nil {
			p.Hidden++
			continue
		}
		if n.IsArchived {
			continue
		}
		it, kept, hidden := n.item()
		switch {
		case hidden:
			p.Hidden++
		case !kept:
			p.Dropped++
		default:
			p.Items = append(p.Items, it)
		}
	}
	info := d.Node.Items.PageInfo
	if info.HasNextPage && (info.EndCursor == "" || len(info.EndCursor) > maxCursor) {
		// The next page cannot be asked; this is not the end of the items (taking it so
		// would delete those not seen).
		return model.ItemPage{}, &APIError{Status: http.StatusOK, Message: "the cursor of the next page is missing or too long"}
	}
	p.HasNext = info.HasNextPage
	if p.HasNext {
		p.EndCursor = info.EndCursor
	}
	return p, nil
}

type rawItem struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	IsArchived  bool           `json:"isArchived"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	FieldValues rawFieldValues `json:"fieldValues"`
	Content     *struct {
		ID                string    `json:"id"`
		Number            int       `json:"number"`
		Title             string    `json:"title"`
		IssueState        string    `json:"issueState"`
		PullState         string    `json:"pullState"`
		IsDraft           bool      `json:"isDraft"`
		StateReason       string    `json:"stateReason"`
		UpdatedAt         time.Time `json:"updatedAt"`
		AuthorAssociation string    `json:"authorAssociation"`
		Repository        *struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
		Author    *login `json:"author"`
		Creator   *login `json:"creator"`
		Assignees struct {
			Nodes []*login `json:"nodes"`
		} `json:"assignees"`
		Labels struct {
			Nodes []*struct {
				Name  string `json:"name"`
				Color string `json:"color"`
			} `json:"nodes"`
		} `json:"labels"`
	} `json:"content"`
}

var itemTypes = map[string]string{"ISSUE": model.ItemIssue, "PULL_REQUEST": model.ItemPull, "DRAFT_ISSUE": model.ItemDraft}

var labelColor = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

// item checks and maps the raw item. hidden: not to be seen with this token (REDACTED, or
// its content null); kept false: not of its form.
func (r *rawItem) item() (it model.ProjectItem, kept, hidden bool) {
	if r.Type == "REDACTED" || r.Content == nil {
		return model.ProjectItem{}, false, true
	}
	typ := itemTypes[r.Type]
	c := r.Content
	if typ == "" || !ValidNodeID(r.ID) || !ValidNodeID(c.ID) {
		return model.ProjectItem{}, false, false
	}
	it = model.ProjectItem{ID: r.ID, Type: typ, ContentID: c.ID, Title: oneLine(c.Title, maxTitle),
		UpdatedAt: r.UpdatedAt, ContentUpdatedAt: c.UpdatedAt, Assignees: []string{}, Labels: []model.Label{}, Values: map[string]model.FieldValue{}}
	switch typ {
	case model.ItemIssue, model.ItemPull:
		if c.Repository == nil || !settings.ValidGitHubRepo(c.Repository.NameWithOwner) || c.Number <= 0 || c.Number > math.MaxInt32 {
			return model.ProjectItem{}, false, false
		}
		it.Repo, it.Number = c.Repository.NameWithOwner, c.Number
		it.Author, it.AuthorAssociation = loginOf(c.Author), association(c.AuthorAssociation)
		if typ == model.ItemIssue {
			it.State = pick(c.IssueState, map[string]string{"OPEN": "open", "CLOSED": "closed"})
			it.StateReason = pick(c.StateReason, map[string]string{"COMPLETED": "completed", "NOT_PLANNED": "not_planned", "DUPLICATE": "duplicate"})
		} else {
			switch c.PullState {
			case "OPEN":
				it.State = model.StateOpen
				if c.IsDraft {
					it.State = model.StateDraft
				}
			case "MERGED":
				it.State = model.StateMerged
			case "CLOSED":
				it.State = model.StateClosed
			}
		}
		for _, l := range c.Labels.Nodes {
			if l == nil || len(it.Labels) == maxLabels {
				continue
			}
			name := oneLine(l.Name, maxFieldName)
			if name == "" {
				continue
			}
			color := ""
			if labelColor.MatchString(l.Color) {
				color = strings.ToLower(l.Color)
			}
			it.Labels = append(it.Labels, model.Label{Name: name, Color: color})
		}
	case model.ItemDraft:
		it.Author = loginOf(c.Creator)
	}
	for _, a := range c.Assignees.Nodes {
		if who := loginOf(a); who != "" && len(it.Assignees) < maxAssignees {
			it.Assignees = append(it.Assignees, who)
		}
	}
	it.Values = r.FieldValues.values()
	return it, true, false
}

// rawFieldValues are an item's fieldValues as asked (the fragments of projectItemsQuery).
type rawFieldValues struct {
	Nodes []*struct {
		OptionID    *string      `json:"optionId"`
		IterationID *string      `json:"iterationId"`
		Date        *string      `json:"date"`
		Number      *json.Number `json:"number"` // read as text: one out of range drops the value, not the page
		Text        *string      `json:"text"`
		Field       *struct {
			ID string `json:"id"`
		} `json:"field"`
	} `json:"nodes"`
}

// values checks and maps the values, by the field's node id.
func (r rawFieldValues) values() map[string]model.FieldValue {
	out := map[string]model.FieldValue{}
	for _, v := range r.Nodes {
		if v == nil || v.Field == nil || !ValidNodeID(v.Field.ID) || len(out) == maxFieldValues {
			continue // a value of no field asagao keeps ({} for one of no type it asked)
		}
		var fv model.FieldValue
		switch {
		case v.OptionID != nil && ValidNodeID(*v.OptionID):
			fv.Option = *v.OptionID
		case v.IterationID != nil && ValidNodeID(*v.IterationID):
			fv.Iteration = *v.IterationID
		case v.Date != nil && validDate(*v.Date):
			fv.Date = *v.Date
		case v.Number != nil:
			n, err := strconv.ParseFloat(v.Number.String(), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				continue
			}
			fv.Number = &n
		case v.Text != nil:
			fv.Text = cutBytes(termsafeLine(*v.Text), maxTextValue)
		default:
			continue
		}
		out[v.Field.ID] = fv
	}
	return out
}

const projectItemDetailsQuery = `query ProjectItemDetails($id: ID!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  node(id: $id) { ... on ProjectV2Item { id content {
    ... on Issue { body
      comments(last: 30) { totalCount nodes { author { login } authorAssociation body createdAt } }
      closedByPullRequestsReferences(first: 10, includeClosedPrs: true) {
        nodes { id number title state isDraft repository { nameWithOwner } } } }
    ... on PullRequest { body
      comments(last: 30) { totalCount nodes { author { login } authorAssociation body createdAt } } }
    ... on DraftIssue { body }
  } } }
}`

// ProjectItemDetails is item id's details (a node id, without "gh:"): its content's body
// and newest comments, and for an issue the pull requests closing it. One GitHub gives
// nothing for (or an id not of its form, asked for nothing) is model.ErrItemNotFound.
func (c *Client) ProjectItemDetails(ctx context.Context, id string) (model.ItemDetailsAnswer, error) {
	if !ValidNodeID(id) {
		return model.ItemDetailsAnswer{}, model.ErrItemNotFound
	}
	r, err := c.Query(ctx, projectItemDetailsQuery, map[string]any{"id": id})
	if err != nil {
		return model.ItemDetailsAnswer{}, err
	}
	var d struct {
		head
		Node *struct {
			ID      string `json:"id"`
			Content *struct {
				Body     string `json:"body"`
				Comments struct {
					TotalCount int `json:"totalCount"`
					Nodes      []*struct {
						Author            *login    `json:"author"`
						AuthorAssociation string    `json:"authorAssociation"`
						Body              string    `json:"body"`
						CreatedAt         time.Time `json:"createdAt"`
					} `json:"nodes"`
				} `json:"comments"`
				ClosedBy struct {
					Nodes []*struct {
						ID         string `json:"id"`
						Number     int    `json:"number"`
						Title      string `json:"title"`
						State      string `json:"state"`
						IsDraft    bool   `json:"isDraft"`
						Repository *struct {
							NameWithOwner string `json:"nameWithOwner"`
						} `json:"repository"`
					} `json:"nodes"`
				} `json:"closedByPullRequestsReferences"`
			} `json:"content"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return model.ItemDetailsAnswer{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := model.ItemDetailsAnswer{Viewer: d.viewer(), Rate: r.Rate}
	if d.Node == nil || d.Node.ID != id || d.Node.Content == nil {
		return out, model.ErrItemNotFound
	}
	ct := d.Node.Content
	det := model.ItemDetails{Body: cutLong(ct.Body, maxItemBody), Comments: []model.Comment{}, LinkedPulls: []model.LinkedPull{}}
	det.CommentsTotal = max(ct.Comments.TotalCount, 0)
	var sizes []int
	size := len(det.Body)
	for _, n := range ct.Comments.Nodes {
		if n == nil || len(det.Comments) == maxItemComments {
			continue
		}
		b := cutText(n.Body)
		det.Comments = append(det.Comments, model.Comment{Author: loginOf(n.Author), AuthorAssociation: association(n.AuthorAssociation), Body: b, CreatedAt: n.CreatedAt})
		sizes = append(sizes, len(b)+64)
		size += len(b) + 64
	}
	// Within the bound, the newest comments (GitHub gives the oldest first) are kept.
	drop := 0
	for size > maxItemDetails && drop < len(det.Comments) {
		size -= sizes[drop]
		drop++
	}
	det.Comments = det.Comments[drop:]
	det.Omitted = max(det.CommentsTotal-len(det.Comments), 0)
	for _, n := range ct.ClosedBy.Nodes {
		if n == nil || n.Repository == nil || !ValidNodeID(n.ID) || !settings.ValidGitHubRepo(n.Repository.NameWithOwner) ||
			n.Number <= 0 || n.Number > math.MaxInt32 || len(det.LinkedPulls) == maxLinkedPulls {
			continue
		}
		st := pick(n.State, map[string]string{"OPEN": model.StateOpen, "MERGED": model.StateMerged, "CLOSED": model.StateClosed})
		if st == model.StateOpen && n.IsDraft {
			st = model.StateDraft
		}
		det.LinkedPulls = append(det.LinkedPulls, model.LinkedPull{ID: n.ID, Repo: n.Repository.NameWithOwner, Number: n.Number, Title: oneLine(n.Title, maxTitle), State: st})
	}
	out.Details = det
	return out, nil
}

// validDate reports whether s is a date YYYY-MM-DD.
func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// oneLine is a name or a title of one line: terminal-safe, its line breaks and tabs made
// spaces, at most n characters.
func oneLine(s string, n int) string { return cutRunes(termsafeLine(s), n) }

func termsafeLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, termsafe.String(s)))
}

// cutLong cuts a body to n bytes, saying so at its end.
func cutLong(s string, n int) string {
	if len(s) <= n {
		return s
	}
	mark := cutMark()
	return cutBytes(s, n-len(mark)) + mark
}
