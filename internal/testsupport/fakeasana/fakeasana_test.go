package fakeasana

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func do(t *testing.T, s *Server, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAnswersInAsanasForm(t *testing.T) {
	s := New(t)
	s.Me("u1", "Me \x1b")
	s.Data("GET /workspaces", `[{"gid":"w1"}]`)
	s.DataFunc("GET /tasks/{gid}", func(r *http.Request) string { return `{"gid":` + Quote(r.PathValue("gid")) + `}` })
	s.Error("POST /tasks", http.StatusForbidden, `no "access"`)
	var gotBody map[string]any
	s.Handle("PUT /tasks/{gid}", func(w http.ResponseWriter, r *http.Request) {
		gotBody = Body(r)
		WriteData(w, `{}`)
	})

	for _, c := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/users/me", "", 200, `{"data":{"gid":"u1","name":"Me \u001b"}}`},
		{"GET", "/workspaces", "", 200, `{"data":[{"gid":"w1"}]}`},
		{"GET", "/tasks/t9", "", 200, `{"data":{"gid":"t9"}}`},
		{"POST", "/tasks", "", 403, `{"errors":[{"message":"no \"access\""}]}`},
		{"PUT", "/tasks/t9", `{"data":{"name":"x","completed":true}}`, 200, `{"data":{}}`},
	} {
		code, body := do(t, s, c.method, c.path, c.body)
		if code != c.code || body != c.want {
			t.Errorf("%s %s = %d %s, want %d %s", c.method, c.path, code, body, c.code, c.want)
		}
		if !json.Valid([]byte(body)) {
			t.Errorf("%s %s: the answer is not JSON: %s", c.method, c.path, body)
		}
	}
	if gotBody["name"] != "x" || gotBody["completed"] != true {
		t.Errorf("Body = %v", gotBody)
	}
	if n := len(s.Requests()); n != 5 {
		t.Errorf("recorded %d requests, want 5", n)
	}
}

func TestBodyOfAnotherFormIsNil(t *testing.T) {
	for _, b := range []string{"", "[1]", "not json"} {
		r, _ := http.NewRequest("POST", "/", strings.NewReader(b))
		if got := Body(r); got != nil {
			t.Errorf("Body(%q) = %v, want nil", b, got)
		}
	}
}
