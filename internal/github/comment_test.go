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

// A comment's issue and body go in the variables, never the query.
func TestAddComment(t *testing.T) {
	var got struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		io.WriteString(w, `{"data":{"addComment":{"commentEdge":{"node":{"id":"IC_1"}}}}}`)
	})
	m, err := c.AddComment(context.Background(), "I_1", `"}) { x }`+testMarker)
	if err != nil || m.ID != "IC_1" {
		t.Fatalf("%+v, %v", m, err)
	}
	if strings.Contains(got.Query, "x }") || strings.Contains(got.Query, "I_1") || got.Variables["s"] != "I_1" {
		t.Errorf("query %s, variables %v", got.Query, got.Variables)
	}
}

// An issue locked, or a token without the scope, is a refusal; ids not of their form and an
// empty body ask nothing.
func TestAddCommentRefused(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"addComment":null},"errors":[{"type":"FORBIDDEN","path":["addComment"],"message":"locked"}]}`)
	})
	if _, err := c.AddComment(context.Background(), "I_1", "a"); ErrorType(err) != "FORBIDDEN" {
		t.Errorf("err %v", err)
	}
	asked := false
	c = serve(t, func(w http.ResponseWriter, r *http.Request) { asked = true })
	for _, in := range [][2]string{{"I 1", "a"}, {"", "a"}, {"I_1", ""}, {"I_1", "a\xff"}, {"I_1", strings.Repeat("a", maxSendBody+1)}} {
		if _, err := c.AddComment(context.Background(), in[0], in[1]); err == nil || asked {
			t.Errorf("%q: %v, sent %v", in[0], err, asked)
		}
	}
}

// Comments too large to read are an answer (the look for one fails, not the connection).
func TestFindCommentsTooLarge(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat(" ", MaxResponse+1)) })
	var e *APIError
	if _, err := c.FindComments(context.Background(), "I_1", testMarker, ""); !errors.As(err, &e) || e.Answered() {
		t.Errorf("err %v", err)
	}
}

// Only the viewer's comments that end with the marker are found; the oldest is by their
// update, for the look goes from the last updated.
func TestFindComments(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"node":{"comments":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[
			{"id":"IC_a","body":"x\n\n`+testMarker+`\n","viewerDidAuthor":true,"createdAt":"2026-12-03T08:00:00Z","updatedAt":"2026-12-03T09:00:00Z"},
			{"id":"IC_b","body":"`+testMarker+`","viewerDidAuthor":false,"createdAt":"2026-12-03T07:00:00Z","updatedAt":"2026-12-03T08:30:00Z"},
			{"id":"IC_c","body":"`+testMarker+` and more","viewerDidAuthor":true,"createdAt":"2026-12-03T06:00:00Z","updatedAt":"2026-12-03T08:10:00Z"},
			null]}}}}`)
	})
	p, err := c.FindComments(context.Background(), "I_1", testMarker, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Found) != 1 || p.Found[0].ID != "IC_a" || !p.More || p.Cursor != "c1" || p.Seen != 4 ||
		!p.Oldest.Equal(time.Date(2026, 12, 3, 8, 10, 0, 0, time.UTC)) {
		t.Errorf("page %+v", p)
	}
	c = serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"node":null},"errors":[{"type":"NOT_FOUND","path":["node"],"message":"gone"}]}`)
	})
	if _, err := c.FindComments(context.Background(), "I_1", testMarker, ""); ErrorType(err) != "NOT_FOUND" {
		t.Errorf("an issue gone: %v", err)
	}
}
