// Package fakeasana is a fake Asana REST API for the tests (Issue #111): a fakehttp server
// with the helpers that Asana's answers need (the {"data": ...} envelope, the error form,
// the account of /users/me). The tests point an asana.Client at it:
//
//	fake := fakeasana.New(t)
//	fake.Me("u1", "Me")
//	fake.Data("GET /workspaces", `[{"gid":"w1","name":"WS"}]`)
//	api := asana.NewClient(fake.Client())
//	api.BaseURL = fake.URL
//
// It knows nothing of the code under test (it does not import internal/asana): the
// answers are JSON as Asana writes it, so a test also catches a client that reads them
// wrongly. Only tests import it (archtest checks this).
package fakeasana

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/amasok/asagao/internal/testsupport/fakehttp"
)

// Server is a fake Asana API. Its requests are recorded (Requests, Paths, Count), and a
// request without a route fails the test.
type Server struct {
	*fakehttp.Server
}

// New starts a fake Asana with no routes; it is closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	return &Server{fakehttp.New(t)}
}

// Data answers the requests that pattern (an http.ServeMux pattern, such as
// "GET /tasks/{gid}") matches with {"data": data}. data is JSON as Asana sends it.
func (s *Server) Data(pattern, data string) {
	s.Handle(pattern, func(w http.ResponseWriter, _ *http.Request) { WriteData(w, data) })
}

// DataFunc answers the requests that pattern matches with {"data": f(r)}.
func (s *Server) DataFunc(pattern string, f func(r *http.Request) string) {
	s.Handle(pattern, func(w http.ResponseWriter, r *http.Request) { WriteData(w, f(r)) })
}

// Error answers the requests that pattern matches with status and Asana's error form.
func (s *Server) Error(pattern string, status int, message string) {
	s.Handle(pattern, func(w http.ResponseWriter, _ *http.Request) { WriteError(w, status, message) })
}

// Me answers GET /users/me (the account that the token belongs to, which Push and the
// sign-in check first) with the user gid named name.
func (s *Server) Me(gid, name string) {
	s.Data("GET /users/me", fmt.Sprintf(`{"gid":%s,"name":%s}`, Quote(gid), Quote(name)))
}

// WriteData writes {"data": data} with status 200. data is JSON.
func WriteData(w http.ResponseWriter, data string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"data":`+data+`}`)
}

// WriteError writes Asana's error form, {"errors":[{"message": message}]}, with status.
func WriteError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"errors":[{"message":`+Quote(message)+`}]}`)
}

// Quote is s as a JSON string. (%q writes Go escapes such as \x1b, which are not JSON; the
// tests that send control characters need the JSON form.)
func Quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Body decodes the "data" object of a request body, as the client sends it for a POST or a
// PUT ({"data": {...}}). It is nil when the body is not that form.
func Body(r *http.Request) map[string]any {
	var b struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		return nil
	}
	return b.Data
}
