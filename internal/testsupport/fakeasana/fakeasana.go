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
	"strings"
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

// MeByToken answers GET /users/me for each token of users (bearer token -> user gid) with
// that user (named "User <gid>", mail "<gid>@example.com"), and any other token with 401, as
// Asana does for a token it does not know.
func (s *Server) MeByToken(users map[string]string) {
	s.Handle("GET /users/me", func(w http.ResponseWriter, r *http.Request) {
		gid, ok := users[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			WriteError(w, http.StatusUnauthorized, "Not Authorized")
			return
		}
		WriteData(w, fmt.Sprintf(`{"gid":%s,"name":%s,"email":%s}`, Quote(gid), Quote("User "+gid), Quote(gid+"@example.com")))
	})
}

// EventsExpired answers /events as Asana does for a sync token it no longer knows (or none):
// 412 with a fresh token, so the caller starts from a full read.
func (s *Server) EventsExpired(token string) {
	s.Handle("/events", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = io.WriteString(w, `{"errors":[{"message":"Sync token invalid"}],"sync":`+Quote(token)+`}`)
	})
}

// NotFound answers every request that no other route matches with Asana's 404 instead of
// failing the test, for a test that lets the code under test ask for what it does not
// serve (an optional detail, a list it may skip).
func (s *Server) NotFound() { s.Error("/", http.StatusNotFound, "not here") }

// StartOnRefusedMessage is the message of the 402 that the real Asana answers on a plan
// without start dates (measured on a free workspace, #178).
const StartOnRefusedMessage = "Setting start_on is not available"

// RefuseStartOn answers, as a plan without start dates does, a request whose body data
// sets or clears start_on with 402 and reports true; any other request is left to the
// caller (false). A handler of a task or a project write calls it first.
func RefuseStartOn(w http.ResponseWriter, data map[string]any) bool {
	if _, ok := data["start_on"]; !ok {
		return false
	}
	WriteError(w, http.StatusPaymentRequired, StartOnRefusedMessage)
	return true
}

// WriteData writes {"data": data} with status 200. data is JSON.
func WriteData(w http.ResponseWriter, data string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"data":`+data+`}`)
}

// WriteValue writes {"data": v} with status, v encoded as JSON (a test that keeps its
// state as Go values: maps, slices).
func WriteValue(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(map[string]any{"data": v})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "fakeasana: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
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
