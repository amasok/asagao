package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

func detailsNode(threads, reviews string) string {
	return strings.TrimSuffix(prJSON, "}") + `,"reviewBodies":{"nodes":[` + reviews + `]},"threadDetails":{"nodes":[` + threads + `]}}`
}

func TestPullDetails(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("PullDetails", `{`+head0+`,"node":`+detailsNode(
		`{"isResolved":false,"isOutdated":true,"path":"internal/pay/api.go","line":42,"comments":{"nodes":[
		  {"author":{"login":"bob"},"authorAssociation":"MEMBER","body":"ここはタイムアウトを","createdAt":"2026-12-01T09:19:00Z"},
		  {"author":null,"body":"ghost","createdAt":"2026-12-01T09:40:00Z"},null]}},
		 {"isResolved":true,"isOutdated":false,"path":"a.go","line":null,"comments":{"nodes":[]}},null`,
		`{"author":{"login":"bob"},"authorAssociation":"MEMBER","state":"CHANGES_REQUESTED","submittedAt":"2026-12-01T09:20:00Z","body":"直してください"},
		 {"author":{"login":"x"},"state":"PENDING","body":"draft"}`)+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.PullDetails(context.Background(), "PR_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Pull.ID != "PR_1" || got.Viewer.ID != "U_1" || got.Rate.Remaining != 4000 {
		t.Fatalf("got %+v", got)
	}
	d := got.Details
	if len(d.Threads) != 2 || d.Omitted != 0 || len(d.Reviews) != 1 {
		t.Fatalf("details %+v", d)
	}
	th := d.Threads[0]
	if th.Path != "internal/pay/api.go" || th.Line != 42 || th.Resolved || !th.Outdated || len(th.Comments) != 2 ||
		th.Comments[0].Author != "bob" || th.Comments[0].AuthorAssociation != "MEMBER" || th.Comments[1].Author != "" {
		t.Errorf("thread %+v", th)
	}
	if d.Threads[1].Line != 0 || !d.Threads[1].Resolved {
		t.Errorf("thread %+v", d.Threads[1])
	}
	if r := d.Reviews[0]; r.Author != "bob" || r.State != "changes_requested" || r.Body != "直してください" {
		t.Errorf("review %+v", r)
	}
	q := f.Queries()[0]
	if q.Variables["id"] != "PR_1" || strings.Contains(q.Query, "PR_1") {
		t.Errorf("the id is not a variable: %v", q.Variables)
	}
}

func TestPullDetailsNotFound(t *testing.T) {
	f := fakegithub.New(t)
	f.Answer("PullDetails", `{`+head0+`,"node":null}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.PullDetails(context.Background(), "PR_1")
	if !errors.Is(err, model.ErrPullNotFound) || got.Viewer.ID != "U_1" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := c.PullDetails(context.Background(), "bad id"); !errors.Is(err, model.ErrPullNotFound) || len(f.Queries()) != 1 {
		t.Errorf("a malformed id was asked: %v", err)
	}
}

// A comment is cut at 16 KiB, never inside a character, saying so; a pull request's details
// stay within 256 KiB, the newest threads kept, the left-out ones counted.
func TestPullDetailsBounds(t *testing.T) {
	long := strings.Repeat("あ", 20<<10)
	var threads []string
	for i := range 40 {
		threads = append(threads, fmt.Sprintf(`{"isResolved":false,"path":"f%d.go","line":%d,"comments":{"nodes":[{"author":{"login":"bob"},"body":%q}]}}`, i, i+1, long))
	}
	f := fakegithub.New(t)
	f.Answer("PullDetails", `{`+head0+`,"node":`+detailsNode(strings.Join(threads, ","), "")+`}`)
	c := newClient(t, f.URL+"/graphql", f.Client())
	got, err := c.PullDetails(context.Background(), "PR_1")
	if err != nil {
		t.Fatal(err)
	}
	d := got.Details
	b := d.Threads[0].Comments[0].Body
	if len(b) > maxCommentBody || !strings.HasSuffix(b, cutMark()) || !utf8.ValidString(b) {
		t.Errorf("comment of %d bytes, valid %v", len(b), utf8.ValidString(b))
	}
	j, _ := json.Marshal(d)
	if len(j) > maxDetails+8<<10 || d.Omitted == 0 || d.Omitted+len(d.Threads) != 40 {
		t.Errorf("%d bytes, %d kept, %d omitted", len(j), len(d.Threads), d.Omitted)
	}
	if last := d.Threads[len(d.Threads)-1]; last.Path != "f39.go" {
		t.Errorf("the newest thread was not kept: %s", last.Path)
	}
}
