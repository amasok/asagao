package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// noControl reports a control or format character (ESC, C1, bidi, NUL) left in s.
func noControl(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if unicode.IsControl(r) || r == '‮' || r == '⁦' || r == '​' && false {
			t.Errorf("%s keeps the control character %U in %q", what, r, s)
			return
		}
	}
}

func projectWith(title, fieldName, optName, iterTitle string) string {
	return fmt.Sprintf(`{"id":"PVT_1","number":1,"title":%q,"closed":false,"updatedAt":"2026-12-02T09:00:00Z",
 "owner":{"__typename":"User","login":"amasok"},
 "fields":{"nodes":[
  {"id":"F_s","name":%q,"dataType":"SINGLE_SELECT","options":[{"id":"o1","name":%q,"color":"BLUE"}]},
  {"id":"F_i","name":"It","dataType":"ITERATION","configuration":{"iterations":[{"id":"i1","title":%q,"startDate":"2026-12-01","duration":14}]}}]}}`,
		jstr(title), jstr(fieldName), jstr(optName), jstr(iterTitle))
}

// jstr is a string as JSON for %q (Go's own %q escapes, \x1b among them, are not JSON).
type jstr string

func (j jstr) Format(f fmt.State, _ rune) {
	b, _ := json.Marshal(string(j))
	f.Write(b)
}

// Control characters of GitHub's strings (ESC sequences, C1 controls, NUL, a bidi override)
// do not reach the project's title, field, option or iteration names.
func TestAttackProjectStringsAreTerminalSafe(t *testing.T) {
	evil := "a\x1b[2J\x1b]0;pwn\x07b\u009b31m\x00c‮d\r\ne\tf"
	c := rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+projectWith(evil, evil, evil, evil)+`}}}`)
	got, err := c.Projects(context.Background(), []string{"amasok/1"})
	if err != nil || len(got.Projects) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	p := got.Projects[0]
	noControl(t, "title", p.Title)
	noControl(t, "field name", p.Fields[0].Name)
	noControl(t, "option name", p.Fields[0].Options[0].Name)
	noControl(t, "iteration title", p.Fields[1].Iterations[0].Title)
	if strings.ContainsAny(p.Title, "\n\r\t") {
		t.Errorf("title is not one line: %q", p.Title)
	}
}

// Huge strings and lists are cut: the title at 256 characters, names at 100, 50 fields, 50
// options, 100 iterations.
func TestAttackProjectBounds(t *testing.T) {
	long := jstr(strings.Repeat("あ", 2000))
	var fields, opts, its []string
	for i := range 80 {
		fields = append(fields, fmt.Sprintf(`{"id":"F_%d","name":%q,"dataType":"TEXT"}`, i, long))
	}
	for i := range 80 {
		opts = append(opts, fmt.Sprintf(`{"id":"o%d","name":%q,"color":"RED"}`, i, long))
	}
	for i := range 150 {
		its = append(its, fmt.Sprintf(`{"id":"i%d","title":%q,"startDate":"2026-12-01","duration":7}`, i, long))
	}
	body := fmt.Sprintf(`{"id":"PVT_1","number":1,"title":%q,"updatedAt":"2026-12-02T09:00:00Z","owner":{"__typename":"User","login":"amasok"},
	 "fields":{"nodes":[%s,{"id":"F_s","name":"s","dataType":"SINGLE_SELECT","options":[%s]},{"id":"F_i","name":"i","dataType":"ITERATION","configuration":{"iterations":[%s]}}]}}`,
		long, strings.Join(fields, ","), strings.Join(opts, ","), strings.Join(its, ","))
	c := rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+body+`}}}`)
	got, err := c.Projects(context.Background(), []string{"amasok/1"})
	if err != nil || len(got.Projects) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	p := got.Projects[0]
	if n := utf8.RuneCountInString(p.Title); n != 256 {
		t.Errorf("title of %d characters", n)
	}
	if len(p.Fields) != 50 {
		t.Fatalf("%d fields", len(p.Fields))
	}
	for _, f := range p.Fields {
		if utf8.RuneCountInString(f.Name) > 100 {
			t.Errorf("a field name of %d characters", utf8.RuneCountInString(f.Name))
		}
	}
	// the single select and the iteration fields were beyond the 50: put them first.
	body = fmt.Sprintf(`{"id":"PVT_1","number":1,"title":"t","updatedAt":"2026-12-02T09:00:00Z","owner":{"__typename":"User","login":"amasok"},
	 "fields":{"nodes":[{"id":"F_s","name":"s","dataType":"SINGLE_SELECT","options":[%s]},{"id":"F_i","name":"i","dataType":"ITERATION","configuration":{"iterations":[%s]}}]}}`,
		strings.Join(opts, ","), strings.Join(its, ","))
	c = rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+body+`}}}`)
	got, _ = c.Projects(context.Background(), []string{"amasok/1"})
	p = got.Projects[0]
	if len(p.Fields[0].Options) != 50 || len(p.Fields[1].Iterations) != 100 {
		t.Errorf("%d options, %d iterations", len(p.Fields[0].Options), len(p.Fields[1].Iterations))
	}
	if n := utf8.RuneCountInString(p.Fields[0].Options[0].Name); n != 100 {
		t.Errorf("option name of %d characters", n)
	}
}

// A project whose id is not of the node form (a space, a newline, a quote, too long) is
// not accepted, and neither is one of another number or owner.
func TestAttackProjectIdentityIsChecked(t *testing.T) {
	for name, mod := range map[string]func(string) string{
		"id with a space":   func(s string) string { return strings.Replace(s, `"PVT_1"`, `"PVT 1"`, 1) },
		"id with a newline": func(s string) string { return strings.Replace(s, `"PVT_1"`, `"PVT_1\n"`, 1) },
		"id with a quote":   func(s string) string { return strings.Replace(s, `"PVT_1"`, `"PVT_1\"'"`, 1) },
		"id too long":       func(s string) string { return strings.Replace(s, `"PVT_1"`, `"`+strings.Repeat("A", 101)+`"`, 1) },
		"empty id":          func(s string) string { return strings.Replace(s, `"PVT_1"`, `""`, 1) },
		"another number":    func(s string) string { return strings.Replace(s, `"number":1`, `"number":2`, 1) },
		"another owner":     func(s string) string { return strings.Replace(s, `"login":"amasok"`, `"login":"mallory"`, 1) },
		"owner with spaces": func(s string) string { return strings.Replace(s, `"login":"amasok"`, `"login":"ama sok"`, 1) },
		"owner null": func(s string) string {
			return strings.Replace(s, `"owner":{"__typename":"User","login":"amasok"}`, `"owner":null`, 1)
		},
	} {
		c := rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+mod(projectWith("t", "n", "o", "i"))+`}}}`)
		got, err := c.Projects(context.Background(), []string{"amasok/1"})
		if err != nil || len(got.Projects) != 0 || got.Missing["amasok/1"] == "" {
			t.Errorf("%s: accepted: %+v, %v", name, got.Projects, err)
		}
	}
	// the owner's case may differ
	c := rawServer(t, `{"data":{`+head0+`,"p0":{"projectV2":`+strings.Replace(projectWith("t", "n", "o", "i"), `"login":"amasok"`, `"login":"AMASOK"`, 1)+`}}}`)
	if got, _ := c.Projects(context.Background(), []string{"amasok/1"}); len(got.Projects) != 1 {
		t.Error("the owner's case was refused")
	}
}

// The specs asked for: more than the most, out-of-form ones, huge numbers and owners are
// answered as missing, without a request when none is valid; at most 10 are asked.
func TestAttackProjectsSpecsAsked(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("Projects", `{`+head0+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	for _, s := range [][]string{
		{"amasok/1000000000"}, {"amasok/0"}, {"amasok/-1"}, {"a\"b/1"}, {"amasok/1\n"}, {"amasok/+1"}, {""}, {"/"}, {"a/b/1"},
		{strings.Repeat("a", 40) + "/1"}, {"ama\x00sok/1"}, {"amasok/１"},
	} {
		got, err := c.Projects(context.Background(), s)
		if err != nil || got.Missing[s[0]] != model.MissingNotFound {
			t.Errorf("%q: %+v %v", s, got, err)
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("%d requests for specs not of their form", n)
	}
	var many []string
	for i := 1; i <= 15; i++ {
		many = append(many, fmt.Sprintf("o/%d", i))
	}
	got, err := c.Projects(context.Background(), many)
	if err != nil {
		t.Fatal(err)
	}
	q := f.Queries()[0]
	if len(q.Variables) != 20 || strings.Count(q.Query, "repositoryOwner") != 10 {
		t.Errorf("asked %d variables, %d aliases", len(q.Variables), strings.Count(q.Query, "repositoryOwner"))
	}
	for _, s := range many {
		if got.Missing[s] == "" {
			t.Errorf("%s is neither a project nor missing", s)
		}
	}
}

// The failures of the projects' request: a refused token, the rate limit and a 5xx are
// errors, not a missing project; garbage in data is an error, not a panic.
func TestAttackProjectsFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		check  func(error) bool
	}{
		"401":       {401, `{"message":"Bad credentials"}`, func(e error) bool { return errors.Is(e, model.ErrUnauthorized) }},
		"429":       {429, `{"message":"slow down"}`, func(e error) bool { return e != nil }}, // (Retry-After is set below)
		"502":       {502, `<html>bad gateway</html>`, func(e error) bool { var a *APIError; return errors.As(e, &a) && a.Status == 502 }},
		"not json":  {200, `<html>`, func(e error) bool { return e != nil }},
		"data null": {200, `{"data":null}`, func(e error) bool { return e != nil }},
		"data list": {200, `{"data":[1,2]}`, func(e error) bool { return e != nil }},
		"no data":   {200, `{}`, func(e error) bool { return e != nil }},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.status == 429 {
				w.Header().Set("Retry-After", "60")
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		c := newClient(t, srv.URL, srv.Client())
		_, err := c.Projects(context.Background(), []string{"amasok/1"})
		if !tc.check(err) {
			t.Errorf("%s: err = %v", name, err)
		}
		srv.Close()
	}
	// Garbage inside the aliases: a list for a project, a string for fields: missing, no panic.
	for _, body := range []string{
		`{"data":{` + head0 + `,"p0":[1]}}`,
		`{"data":{` + head0 + `,"p0":{"projectV2":"x"}}}`,
		`{"data":{` + head0 + `,"p0":{"projectV2":{"id":"PVT_1","number":"1"}}}}`,
		`{"data":{` + head0 + `,"p0":{"projectV2":{"id":"PVT_1","number":1,"owner":{"login":"amasok"},"fields":{"nodes":[null,1,{"id":"F","dataType":"SINGLE_SELECT","options":[null]}]}}}}}`,
	} {
		c := rawServer(t, body)
		got, err := c.Projects(context.Background(), []string{"amasok/1"})
		if err == nil && len(got.Projects)+len(got.Missing) == 0 {
			t.Errorf("neither a project nor missing: %s", body)
		}
	}
}

// INSUFFICIENT_SCOPES on a page of items or details is the error, typed; a project with
// SSO says so for that one only.
func TestAttackScopeAndSSOReasons(t *testing.T) {
	c := rawServer(t, `{"data":{`+head0+`,"p0":null,"p1":null,"p2":null},"errors":[
	  {"type":"FORBIDDEN","path":["p0","projectV2"],"message":"Resource protected by organization SAML enforcement. You must grant your token access."},
	  {"type":"FORBIDDEN","path":["p1","projectV2"],"message":"nope"},
	  {"type":"INSUFFICIENT_SCOPES","path":["p2","projectV2"],"message":"scopes"}]}`)
	got, err := c.Projects(context.Background(), []string{"o/1", "o/2", "o/3"})
	if err != nil || got.Missing["o/1"] != model.MissingSSO || got.Missing["o/2"] != model.MissingNotFound || got.Missing["o/3"] != model.MissingScope {
		t.Errorf("%+v, %v", got.Missing, err)
	}
	// An error without a path applies to every project: the scope one wins over a SAML one.
	c = rawServer(t, `{"data":{`+head0+`,"p0":null},"errors":[{"type":"FORBIDDEN","message":"SAML"},{"type":"INSUFFICIENT_SCOPES","message":"s"}]}`)
	got, _ = c.Projects(context.Background(), []string{"o/1"})
	if got.Missing["o/1"] != model.MissingScope {
		t.Errorf("reason = %q", got.Missing["o/1"])
	}
	c = rawServer(t, `{"data":{`+head0+`,"node":null},"errors":[{"type":"INSUFFICIENT_SCOPES","path":["node"],"message":"scope"}]}`)
	_, err = c.ProjectItems(context.Background(), "PVT_1", "", 100)
	var a *APIError
	if !errors.As(err, &a) || a.Type != "INSUFFICIENT_SCOPES" {
		t.Errorf("items: %v", err)
	}
}

func itemJSON(content, values string) string {
	return `{"data":{` + head0 + `,"node":{"items":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	 {"id":"PVTI_1","type":"ISSUE","isArchived":false,"updatedAt":"2026-12-02T09:00:00Z","fieldValues":{"nodes":[` + values + `]},"content":` + content + `}]}}}}`
}

const goodContent = `{"id":"I_1","number":1,"title":"t","issueState":"OPEN","repository":{"nameWithOwner":"a/b"},"assignees":{"nodes":[]},"labels":{"nodes":[]}}`

// A title, labels, text values and logins with control characters or huge sizes are cut
// or dropped.
func TestAttackItemStrings(t *testing.T) {
	evil := "x\x1b[2J\x07\u009b\x00‮y\n\tz"
	var labels, assignees, values []string
	for i := range 40 {
		labels = append(labels, fmt.Sprintf(`{"name":%q,"color":"ZZZZZZ"}`, jstr(evil+strings.Repeat("l", 500))))
		assignees = append(assignees, fmt.Sprintf(`{"login":"user%d"}`, i))
	}
	for i := range 80 {
		values = append(values, fmt.Sprintf(`{"text":%q,"field":{"id":"F_%d"}}`, jstr(evil+strings.Repeat("あ", 5000)), i))
	}
	content := fmt.Sprintf(`{"id":"I_1","number":1,"title":%q,"issueState":"OPEN","repository":{"nameWithOwner":"a/b"},
	  "assignees":{"nodes":[%s]},"labels":{"nodes":[%s]}}`, jstr(evil+strings.Repeat("t", 100000)), strings.Join(assignees, ","), strings.Join(labels, ","))
	c := rawServer(t, itemJSON(content, strings.Join(values, ",")))
	p, err := c.ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	it := p.Items[0]
	noControl(t, "title", it.Title)
	if utf8.RuneCountInString(it.Title) > maxTitle {
		t.Errorf("title of %d characters", utf8.RuneCountInString(it.Title))
	}
	if len(it.Labels) != 20 || len(it.Assignees) != 10 || len(it.Values) != 50 {
		t.Errorf("%d labels, %d assignees, %d values", len(it.Labels), len(it.Assignees), len(it.Values))
	}
	for _, l := range it.Labels {
		noControl(t, "label", l.Name)
		if utf8.RuneCountInString(l.Name) > 100 || l.Color != "" {
			t.Errorf("label %q (%d characters) color %q", l.Name[:10], utf8.RuneCountInString(l.Name), l.Color)
		}
	}
	for id, v := range it.Values {
		noControl(t, "value "+id, v.Text)
		if len(v.Text) > 1<<10 || !utf8.ValidString(v.Text) {
			t.Errorf("value %s: %d bytes, valid %v", id, len(v.Text), utf8.ValidString(v.Text))
		}
	}
}

// An item of the wrong shape for its type, or with ids/numbers out of their form, is
// dropped (not saved).
func TestAttackItemShapeIsChecked(t *testing.T) {
	for name, content := range map[string]string{
		"issue without a repository": `{"id":"I_1","number":1,"title":"t","issueState":"OPEN"}`,
		"repository with a space":    `{"id":"I_1","number":1,"title":"t","repository":{"nameWithOwner":"a b/c"}}`,
		"repository with ..":         `{"id":"I_1","number":1,"title":"t","repository":{"nameWithOwner":"../x"}}`,
		"number zero":                `{"id":"I_1","number":0,"title":"t","repository":{"nameWithOwner":"a/b"}}`,
		"number negative":            `{"id":"I_1","number":-5,"title":"t","repository":{"nameWithOwner":"a/b"}}`,
		"number too big":             `{"id":"I_1","number":4294967296,"title":"t","repository":{"nameWithOwner":"a/b"}}`,
		"content id with a space":    `{"id":"I 1","number":1,"title":"t","repository":{"nameWithOwner":"a/b"}}`,
		"content id empty":           `{"id":"","number":1,"title":"t","repository":{"nameWithOwner":"a/b"}}`,
	} {
		c := rawServer(t, itemJSON(content, ""))
		p, err := c.ProjectItems(context.Background(), "PVT_1", "", 100)
		if err != nil || len(p.Items) != 0 || p.Dropped != 1 {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	// An item id out of the form.
	body := strings.Replace(itemJSON(goodContent, ""), `"id":"PVTI_1"`, `"id":"PVTI 1\n"`, 1)
	p, err := rawServer(t, body).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || len(p.Items) != 0 || p.Dropped != 1 {
		t.Errorf("a bad item id: %+v, %v", p, err)
	}
	// An unknown type.
	body = strings.Replace(itemJSON(goodContent, ""), `"type":"ISSUE"`, `"type":"SOMETHING"`, 1)
	p, _ = rawServer(t, body).ProjectItems(context.Background(), "PVT_1", "", 100)
	if len(p.Items) != 0 {
		t.Errorf("an unknown type was kept: %+v", p.Items)
	}
}

// Values of a field out of their form are not written: ids out of the form, a bad date, a
// number that is not finite or has a different type.
func TestAttackItemValuesChecked(t *testing.T) {
	values := `{"optionId":"bad id","field":{"id":"F_a"}},{"optionId":"o1","field":{"id":"bad field"}},
	  {"date":"2026-02-30","field":{"id":"F_b"}},{"date":"2026-12-01T00:00:00Z","field":{"id":"F_c"}},
	  {"iterationId":"","field":{"id":"F_d"}},{"text":"ok","field":null},{"number":2,"field":{"id":"F_e"}}`
	p, err := rawServer(t, itemJSON(goodContent, values)).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if v := p.Items[0].Values; len(v) != 1 || v["F_e"].Number == nil {
		t.Errorf("values = %+v", v)
	}
}

// A hostile cursor (huge) ends nothing silently: the page does not claim a next one it
// cannot name... and a "hasNextPage" without a cursor is the end.
func TestAttackItemCursors(t *testing.T) {
	body := func(has, cursor string) string {
		return `{"data":{` + head0 + `,"node":{"items":{"pageInfo":{"hasNextPage":` + has + `,"endCursor":` + cursor + `},"nodes":[]}}}}`
	}
	// A next page without a cursor cannot be asked: an error, not the end of the items.
	if _, err := rawServer(t, body("true", `null`)).ProjectItems(context.Background(), "PVT_1", "", 100); err == nil {
		t.Error("hasNext without a cursor was taken as the end of the items")
	}
	p, err := rawServer(t, body("false", `null`)).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || p.HasNext {
		t.Errorf("the last page: %+v %v", p, err)
	}
	p, err = rawServer(t, body("true", `"`+strings.Repeat("a", 1024)+`"`)).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || !p.HasNext || len(p.EndCursor) != 1024 {
		t.Errorf("a cursor at the bound: %+v %v", p.HasNext, err)
	}
	// Over the bound: the next request would be refused, so this must not look like a
	// completed round (the unseen items would then be deleted).
	_, err = rawServer(t, body("true", `"`+strings.Repeat("a", 1025)+`"`)).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err == nil {
		t.Error("a cursor too long for the next request was taken as the end of the items")
	}
	// A cursor longer than the bound asked for is refused before a request.
	f := fakegithub.New(t)
	f.Answer("ProjectItems", body("false", `null`))
	c := newClient(t, f.URL+"/graphql", f.Client())
	if _, err := c.ProjectItems(context.Background(), "PVT_1", strings.Repeat("a", 1025), 100); err == nil || len(f.Queries()) != 0 {
		t.Errorf("a long cursor was sent: %v", err)
	}
}

// A number field's value that GitHub sends out of range (1e999) must not fail the whole
// page (and so the round, for good).
func TestAttackItemNumberOutOfRange(t *testing.T) {
	values := `{"number":1e999,"field":{"id":"F_e"}},{"text":"ok","field":{"id":"F_t"}}`
	p, err := rawServer(t, itemJSON(goodContent, values)).ProjectItems(context.Background(), "PVT_1", "", 100)
	if err != nil || len(p.Items) != 1 {
		t.Errorf("one huge number lost the page: %+v, %v", p, err)
	}
}

// Details: control characters in the body, comments and linked titles are removed or are
// left to the store (the body is stored as text, so the check is on what is returned);
// bounds hold for a lot of comments and long bodies; a node of another id is not taken.
func TestAttackItemDetails(t *testing.T) {
	evil := "x\x1b[2J\u009b\x00y"
	var comments []string
	for range 100 {
		comments = append(comments, fmt.Sprintf(`{"author":{"login":"bad login!"},"authorAssociation":"EVIL","body":%q,"createdAt":"2026-12-02T09:00:00Z"}`, jstr(evil+strings.Repeat("c", 30000))))
	}
	body := jstr(strings.Repeat("😀", 100000))
	c := rawServer(t, `{"data":{`+head0+`,"node":{"id":"PVTI_1","content":{"body":`+fmt.Sprintf("%q", body)+`,
	 "comments":{"totalCount":-5,"nodes":[`+strings.Join(comments, ",")+`]},
	 "closedByPullRequestsReferences":{"nodes":[{"id":"PR_1","number":1,"title":"t\u001b[2J","state":"WEIRD","repository":{"nameWithOwner":"a/b"}}]}}}}}`)
	got, err := c.ProjectItemDetails(context.Background(), "PVTI_1")
	if err != nil {
		t.Fatal(err)
	}
	d := got.Details
	if len(d.Body) > 64<<10 || !utf8.ValidString(d.Body) {
		t.Errorf("body %d bytes valid %v", len(d.Body), utf8.ValidString(d.Body))
	}
	if len(d.Comments) > 30 || d.CommentsTotal < 0 || d.Omitted < 0 {
		t.Errorf("%d comments, total %d, omitted %d", len(d.Comments), d.CommentsTotal, d.Omitted)
	}
	size := len(d.Body)
	for _, cm := range d.Comments {
		size += len(cm.Body)
		if cm.Author != "" || cm.AuthorAssociation != "" || !utf8.ValidString(cm.Body) {
			t.Errorf("comment %q %q valid %v", cm.Author, cm.AuthorAssociation, utf8.ValidString(cm.Body))
		}
	}
	if size > 256<<10 {
		t.Errorf("%d bytes of body and comments", size)
	}
	if len(d.LinkedPulls) != 1 {
		t.Fatalf("linked %+v", d.LinkedPulls)
	}
	noControl(t, "linked title", d.LinkedPulls[0].Title)
	if d.LinkedPulls[0].State != "" {
		t.Errorf("state %q", d.LinkedPulls[0].State)
	}
	// An answer for another node than asked is not taken for it.
	c = rawServer(t, `{"data":{`+head0+`,"node":{"id":"PVTI_OTHER","content":{"body":"secret"}}}}`)
	if _, err := c.ProjectItemDetails(context.Background(), "PVTI_1"); !errors.Is(err, model.ErrItemNotFound) {
		t.Errorf("another node taken: %v", err)
	}
}
