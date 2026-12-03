package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testMarker = "<!-- asagao:send:abcdefghijklmnopqrstuv -->"

// A draft's title and body go in the variables (never the query); GitHub's Date is kept.
func TestCreateDraft(t *testing.T) {
	var got struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Header().Set("Date", "Thu, 03 Dec 2026 09:00:00 GMT")
		io.WriteString(w, `{"data":{"addProjectV2DraftIssue":{"projectItem":{"id":"PVTI_9"}}}}`)
	})
	m, err := c.CreateDraft(context.Background(), "PVT_1", `"}) { x }`, "body\n"+testMarker)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "PVTI_9" || !m.Date.Equal(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("made %+v", m)
	}
	if strings.Contains(got.Query, "x }") || strings.Contains(got.Query, "PVT_1") {
		t.Errorf("query %s", got.Query)
	}
}

// A create GitHub answered null for, with an error, was refused; nothing is sent for ids
// not of their form.
func TestCreateRefused(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"createIssue":null},"errors":[{"type":"FORBIDDEN","path":["createIssue"],"message":"no"}]}`)
	})
	_, err := c.CreateIssue(context.Background(), "R_1", "t", "b")
	if ErrorType(err) != "FORBIDDEN" {
		t.Errorf("err %v", err)
	}
	asked := false
	c = serve(t, func(w http.ResponseWriter, r *http.Request) { asked = true })
	if _, err := c.CreateDraft(context.Background(), "PVT 1", "t", "b"); err == nil || asked {
		t.Errorf("a bad project id: %v, sent %v", err, asked)
	}
	if _, err := c.FindIssues(context.Background(), "a b/c", "me", testMarker, ""); err == nil || asked {
		t.Errorf("a bad repo: %v, sent %v", err, asked)
	}
}

// A create answered with an error of no type (GitHub's timeout while executing) may have
// been made: not a refusal. One of a type, or a 4xx, is.
func TestCreateUntypedErrorNotRefused(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		refused bool
	}{
		{200, `{"data":null,"errors":[{"message":"Something went wrong while executing your query. This may be the result of a timeout"}]}`, false},
		{200, `{"data":{"addProjectV2DraftIssue":null},"errors":[{"message":"Something went wrong"}]}`, false},
		{200, `{"data":null,"errors":[{"type":"NOT_FOUND","message":"no project"}]}`, true},
		{422, `{"message":"Validation Failed"}`, true},
	} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		})
		_, err := c.CreateDraft(context.Background(), "PVT_1", "t", "b")
		var e *APIError
		if !errors.As(err, &e) || e.Answered() != tc.refused {
			t.Errorf("%d %s: %v", tc.status, tc.body, err)
		}
	}
}

// Only the viewer's drafts ending with the marker are found; the oldest seen and the cursor
// back are given.
func TestFindDrafts(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"node":{"items":{"pageInfo":{"hasPreviousPage":true,"startCursor":"c1"},"nodes":[
			{"id":"PVTI_a","type":"DRAFT_ISSUE","content":{"body":"x\n`+testMarker+`\n","createdAt":"2026-12-03T08:00:00Z","creator":{"id":"U_me"}}},
			{"id":"PVTI_b","type":"DRAFT_ISSUE","content":{"body":"`+testMarker+`","createdAt":"2026-12-03T07:00:00Z","creator":{"id":"U_other"}}},
			{"id":"PVTI_c","type":"DRAFT_ISSUE","content":{"body":"`+testMarker+` and more","createdAt":"2026-12-03T08:30:00Z","creator":{"id":"U_me"}}},
			{"id":"PVTI_d","type":"ISSUE","content":{"body":"`+testMarker+`","createdAt":"2026-12-03T06:00:00Z","creator":{"id":"U_me"}}},
			null]}}}}`)
	})
	p, err := c.FindDrafts(context.Background(), "PVT_1", "U_me", testMarker, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Found) != 1 || p.Found[0].ID != "PVTI_a" || !p.More || p.Cursor != "c1" || p.Seen != 5 ||
		!p.Oldest.Equal(time.Date(2026, 12, 3, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("page %+v", p)
	}
}

// Issues: those ending with the marker, with their numbers.
func TestFindIssues(t *testing.T) {
	var vars map[string]any
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var got struct {
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		vars = got.Variables
		io.WriteString(w, `{"data":{"repository":{"issues":{"pageInfo":{"hasNextPage":false,"endCursor":"e"},"nodes":[
			{"id":"I_1","number":7,"body":"`+testMarker+`","createdAt":"2026-12-03T08:00:00Z"},
			{"id":"I_2","number":6,"body":"none","createdAt":"2026-12-03T07:00:00Z"}]}}}}`)
	})
	p, err := c.FindIssues(context.Background(), "amasok/asagao", "me", testMarker, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Found) != 1 || p.Found[0].Number != 7 || p.More {
		t.Errorf("page %+v", p)
	}
	if vars["o"] != "amasok" || vars["n"] != "asagao" || vars["login"] != "me" {
		t.Errorf("variables %v", vars)
	}
}
