package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// rawServer answers every request with body (a whole GraphQL answer).
func rawServer(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return newClient(t, srv.URL, srv.Client())
}

const projectJSON = `{"id":"PVT_1","number":1,"title":"asagao\nロードマップ\u001b[31m","closed":false,"updatedAt":"2026-12-02T09:00:00Z",
 "owner":{"__typename":"User","login":"Amasok"},
 "fields":{"nodes":[
  {"id":"F_title","name":"Title","dataType":"TITLE"},
  {"id":"F_status","name":"Status","dataType":"SINGLE_SELECT","options":[{"id":"o1","name":"Todo","color":"BLUE"},{"id":"bad id","name":"x"},{"id":"o2","name":"Done","color":"NEON"}]},
  {"id":"F_it","name":"Iteration","dataType":"ITERATION","configuration":{"iterations":[{"id":"i1","title":"It 3","startDate":"2026-12-01","duration":14}],
    "completedIterations":[{"id":"i0","title":"It 2","startDate":"2026-11-17","duration":14},{"id":"i9","title":"bad","startDate":"12/01","duration":14}]}},
  {"id":"F_due","name":"Due","dataType":"DATE"},
  {"id":"F_x","name":"Unknown","dataType":"SOMETHING_NEW"},
  {}
 ]}}`

// The projects are asked in one query, owner and number as variables; each one is
// checked and mapped; the fields of types asagao does not keep are left out.
func TestProjects(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("Projects", `{`+head0+`,"p0":{"projectV2":`+projectJSON+`},"p1":{"projectV2":null},"p2":null}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.Projects(context.Background(), []string{"amasok/1", "org/2", "gone/3", "bad spec"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != 1 || got.Viewer.ID != "U_1" || got.Rate.Remaining != 4000 {
		t.Fatalf("answer = %+v", got)
	}
	p := got.Projects[0]
	if p.ID != "PVT_1" || p.Spec != "amasok/1" || p.Owner != "Amasok" || p.OwnerKind != model.OwnerUser || p.Title != "asagao ロードマップ[31m" {
		t.Errorf("project = %+v", p)
	}
	if len(p.Fields) != 3 || p.Fields[0].Name != "Status" || len(p.Fields[0].Options) != 2 || p.Fields[0].Options[0].Color != "BLUE" ||
		p.Fields[0].Options[1].Color != "" || len(p.Fields[1].Iterations) != 2 || !p.Fields[1].Iterations[1].Completed || p.Fields[2].Type != model.FieldDate {
		t.Errorf("fields = %+v", p.Fields)
	}
	for _, s := range []string{"org/2", "gone/3", "bad spec"} {
		if got.Missing[s] != model.MissingNotFound {
			t.Errorf("missing %s = %q", s, got.Missing[s])
		}
	}
	q := f.Queries()[0]
	if q.Variables["o0"] != "amasok" || q.Variables["n0"] != float64(1) || q.Variables["o2"] != "gone" || len(q.Variables) != 6 {
		t.Errorf("variables = %v", q.Variables)
	}
	if strings.Contains(q.Query, "amasok") || strings.Contains(q.Query, "gone") || strings.Contains(q.Query, "mutation") {
		t.Error("a value is in the query document, or a mutation")
	}
}

// A project whose owner or number is not the one asked is not taken for it.
func TestProjectsNotTheOneAsked(t *testing.T) {
	c := rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+strings.Replace(projectJSON, `"login":"Amasok"`, `"login":"eve"`, 1)+`}}}`)
	got, err := c.Projects(context.Background(), []string{"amasok/1"})
	if err != nil || len(got.Projects) != 0 || got.Missing["amasok/1"] != model.MissingNotFound {
		t.Errorf("got %+v, %v", got, err)
	}
}

// Why a project is missing: SSO, scope, or not found, read from the errors of its alias;
// a whole query refused for the scope makes every one missing for it, without an error.
func TestProjectsMissingReasons(t *testing.T) {
	c := rawServer(t, `{"data":{`+head0+`,"p0":null,"p1":null},"errors":[
	  {"type":"FORBIDDEN","path":["p0","projectV2"],"message":"Resource protected by organization SAML enforcement."},
	  {"type":"NOT_FOUND","path":["p1","projectV2"],"message":"Could not resolve"}]}`)
	got, err := c.Projects(context.Background(), []string{"org/1", "amasok/2"})
	if err != nil || got.Missing["org/1"] != model.MissingSSO || got.Missing["amasok/2"] != model.MissingNotFound {
		t.Errorf("got %+v, %v", got.Missing, err)
	}

	c = rawServer(t, `{"errors":[{"type":"INSUFFICIENT_SCOPES","message":"Your token has not been granted the required scopes"}]}`)
	got, err = c.Projects(context.Background(), []string{"org/1", "amasok/2"})
	if err != nil || got.Missing["org/1"] != model.MissingScope || got.Missing["amasok/2"] != model.MissingScope {
		t.Errorf("a query refused for the scope: %+v, %v", got.Missing, err)
	}

	c = rawServer(t, `{"data":{`+head0+`,"p0":null},"errors":[{"type":"INSUFFICIENT_SCOPES","path":["p0","projectV2"],"message":"scopes"}]}`)
	got, err = c.Projects(context.Background(), []string{"org/1"})
	if err != nil || got.Missing["org/1"] != model.MissingScope {
		t.Errorf("a project refused for the scope: %+v, %v", got.Missing, err)
	}
}

// An answer without data keeps the type and path of its first error.
func TestAPIErrorKeepsType(t *testing.T) {
	c := rawServer(t, `{"errors":[{"type":"FORBIDDEN","path":["node"],"message":"no"}]}`)
	_, err := c.Query(context.Background(), "query X { x }", nil)
	var a *APIError
	if !errors.As(err, &a) || a.Type != "FORBIDDEN" || len(a.Path) != 1 || a.Path[0] != "node" {
		t.Errorf("err = %#v", err)
	}
}

const itemsHead = `{"data":{` + head0 + `,"node":{"items":{"pageInfo":{"hasNextPage":true,"endCursor":"Y3"},"nodes":[`

// A page of items: each kind mapped; REDACTED and null contents counted hidden, archived
// ones skipped, malformed ones dropped; the values checked for their form.
func TestProjectItems(t *testing.T) {
	c := rawServer(t, itemsHead+`
	 {"id":"PVTI_1","type":"ISSUE","isArchived":false,"updatedAt":"2026-12-02T09:00:00Z",
	  "fieldValues":{"nodes":[{"optionId":"o1","field":{"id":"F_status"}},{"text":"asagao","field":{"id":"F_title"}},
	    {"date":"2026-12-10","field":{"id":"F_due"}},{"date":"10/12","field":{"id":"F_bad"}},{"number":3,"field":{"id":"F_n"}},
	    {"iterationId":"i1","field":{"id":"F_it"}},{},{"text":"メモ\n\u001b[2J","field":{"id":"F_memo"}}]},
	  "content":{"id":"I_1","number":142,"title":"Projects","issueState":"CLOSED","stateReason":"NOT_PLANNED","updatedAt":"2026-12-02T08:00:00Z",
	    "authorAssociation":"OWNER","repository":{"nameWithOwner":"amasok/asagao"},"author":{"login":"amasok"},
	    "assignees":{"nodes":[{"login":"amasok"},{"login":"bad login!"}]},"labels":{"nodes":[{"name":"enhancement","color":"A2EEEF"},{"name":"x","color":"red"}]}}},
	 {"id":"PVTI_2","type":"PULL_REQUEST","isArchived":false,"fieldValues":{"nodes":[]},
	  "content":{"id":"PR_2","number":131,"title":"pr","pullState":"OPEN","isDraft":true,"repository":{"nameWithOwner":"amasok/asagao"},"author":null,"assignees":{"nodes":[]},"labels":{"nodes":[]}}},
	 {"id":"PVTI_3","type":"DRAFT_ISSUE","isArchived":false,"fieldValues":{"nodes":[]},
	  "content":{"id":"DI_3","title":"下書き","creator":{"login":"bob"},"assignees":{"nodes":[{"login":"bob"}]}}},
	 {"id":"PVTI_4","type":"REDACTED","isArchived":false,"content":null},
	 {"id":"PVTI_5","type":"ISSUE","isArchived":false,"content":null},
	 {"id":"PVTI_6","type":"ISSUE","isArchived":true,"content":{"id":"I_6","number":1,"repository":{"nameWithOwner":"a/b"}}},
	 {"id":"PVTI_7","type":"ISSUE","isArchived":false,"content":{"id":"I_7","number":1,"repository":{"nameWithOwner":"not a repo"}}},
	 null
	]}}}}`)
	p, err := c.ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 3 || p.Hidden != 3 || p.Dropped != 1 || !p.HasNext || p.EndCursor != "Y3" {
		t.Fatalf("page = %+v", p)
	}
	is := p.Items[0]
	if is.Type != model.ItemIssue || is.State != "closed" || is.StateReason != "not_planned" || is.Repo != "amasok/asagao" ||
		is.Number != 142 || is.AuthorAssociation != "OWNER" || len(is.Assignees) != 1 || len(is.Labels) != 2 ||
		is.Labels[0].Color != "a2eeef" || is.Labels[1].Color != "" {
		t.Errorf("issue = %+v", is)
	}
	v := is.Values
	if v["F_status"].Option != "o1" || v["F_due"].Date != "2026-12-10" || *v["F_n"].Number != 3 || v["F_it"].Iteration != "i1" ||
		v["F_memo"].Text != "メモ [2J" || len(v) != 6 { // F_title's text is kept here; the provider drops it (no such field kept)
		t.Errorf("values = %+v", v)
	}
	if _, ok := v["F_bad"]; ok {
		t.Error("a malformed date was kept")
	}
	if pr := p.Items[1]; pr.Type != model.ItemPull || pr.State != model.StateDraft || pr.Author != "" {
		t.Errorf("pull = %+v", pr)
	}
	if d := p.Items[2]; d.Type != model.ItemDraft || d.Author != "bob" || d.Repo != "" || len(d.Assignees) != 1 {
		t.Errorf("draft = %+v", d)
	}
}

// Items of a page are asked with the project, the size and the cursor as variables; the
// asked values out of their form are not sent.
func TestProjectItemsAsks(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("ProjectItems", `{`+head0+`,"node":{"items":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	if _, err := c.ProjectItems(context.Background(), "PVT_1", "Y3", 50); err != nil {
		t.Fatal(err)
	}
	q := f.Queries()[0]
	if q.Variables["id"] != "PVT_1" || q.Variables["first"] != float64(50) || q.Variables["after"] != "Y3" {
		t.Errorf("variables = %v", q.Variables)
	}
	for _, bad := range []struct {
		id    string
		first int
	}{{"bad id", 10}, {"PVT_1", 0}, {"PVT_1", 101}} {
		if _, err := c.ProjectItems(context.Background(), bad.id, "", bad.first); err == nil {
			t.Errorf("%+v asked", bad)
		}
	}
	if len(f.Queries()) != 1 {
		t.Errorf("queries = %d", len(f.Queries()))
	}
}

// A project gone between the definitions and the items is an error saying so.
func TestProjectItemsGone(t *testing.T) {
	c := rawServer(t, `{"data":{`+head0+`,"node":null},"errors":[{"type":"NOT_FOUND","path":["node"],"message":"Could not resolve"}]}`)
	_, err := c.ProjectItems(context.Background(), "PVT_1", "", 100)
	var a *APIError
	if !errors.As(err, &a) || a.Type != "NOT_FOUND" {
		t.Errorf("err = %v", err)
	}
}

// An item's details: the body and comments cut to their bounds (the newest comments kept
// within 256 KiB), the pull requests closing it checked.
func TestProjectItemDetails(t *testing.T) {
	long := strings.Repeat("a", 20<<10)
	var comments []string
	for range 30 {
		comments = append(comments, `{"author":{"login":"bob"},"authorAssociation":"NONE","body":"`+long+`","createdAt":"2026-12-02T09:00:00Z"}`)
	}
	comments[29] = `{"author":{"login":"carol"},"authorAssociation":"MEMBER","body":"newest","createdAt":"2026-12-02T10:00:00Z"}`
	body := strings.Repeat("本", 30<<10)
	c := rawServer(t, `{"data":{`+head0+`,"node":{"id":"PVTI_1","content":{"body":"`+body+`",
	 "comments":{"totalCount":45,"nodes":[`+strings.Join(comments, ",")+`]},
	 "closedByPullRequestsReferences":{"nodes":[{"id":"PR_1","number":131,"title":"pr","state":"OPEN","isDraft":true,"repository":{"nameWithOwner":"amasok/asagao"}},
	   {"id":"PR_2","number":1,"title":"x","state":"MERGED","repository":{"nameWithOwner":"bad repo"}}]}}}}}`)
	got, err := c.ProjectItemDetails(context.Background(), "PVTI_1")
	if err != nil {
		t.Fatal(err)
	}
	d := got.Details
	if len(d.Body) > 64<<10 || !strings.HasSuffix(d.Body, cutMark()) {
		t.Errorf("body of %d bytes", len(d.Body))
	}
	size := len(d.Body)
	for _, c := range d.Comments {
		size += len(c.Body)
		if len(c.Body) > 16<<10 {
			t.Errorf("a comment of %d bytes", len(c.Body))
		}
	}
	if size > 256<<10 || len(d.Comments) == 0 || d.Comments[len(d.Comments)-1].Body != "newest" || d.CommentsTotal != 45 ||
		d.Omitted != 45-len(d.Comments) {
		t.Errorf("%d comments, %d bytes, omitted %d", len(d.Comments), size, d.Omitted)
	}
	if len(d.LinkedPulls) != 1 || d.LinkedPulls[0].State != model.StateDraft {
		t.Errorf("linked = %+v", d.LinkedPulls)
	}

	c = rawServer(t, `{"data":{`+head0+`,"node":null}}`)
	if _, err := c.ProjectItemDetails(context.Background(), "PVTI_1"); !errors.Is(err, model.ErrItemNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := c.ProjectItemDetails(context.Background(), "bad id"); !errors.Is(err, model.ErrItemNotFound) {
		t.Errorf("bad id: %v", err)
	}
}

// The projects' query is made of numbered aliases only.
func TestProjectsQueryForm(t *testing.T) {
	q := projectsQuery(3)
	for _, want := range []string{"$o2: String!", "$n2: Int!", "p2: repositoryOwner(login: $o2)", "projectV2(number: $n2)", "fragment Project on ProjectV2"} {
		if !strings.Contains(q, want) {
			t.Errorf("query lacks %q:\n%s", want, q)
		}
	}
	if strings.Contains(q, "p3:") {
		t.Error("one alias too many")
	}
}
