// Package fakegithub is a fake GitHub GraphQL API for the tests (Issue #111). It is the
// shell that #104 fills in: a fakehttp server that records each GraphQL request (POST
// /graphql) and answers it with the data a test set for its operation.
//
//	fake := fakegithub.New(t)
//	fake.Answer("Viewer", `{"viewer":{"login":"me"}}`)
//	// point the GitHub client at fake.URL + "/graphql", with fake.Client()
//	q := fake.Queries() // what was asked, with the variables
//
// An operation without an answer fails the test and is answered with GraphQL's error form.
// Only tests import it (archtest checks this).
package fakegithub

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/testsupport/fakehttp"
)

// Query is one GraphQL request the server received.
type Query struct {
	Operation string         // the operation's name (operationName, or the name in the query)
	Query     string         // the query document
	Variables map[string]any // the variables, as JSON decodes them
}

// Server is a fake GitHub GraphQL API, at URL + "/graphql".
type Server struct {
	*fakehttp.Server

	t       testing.TB
	mu      sync.Mutex
	answers map[string]answer
	funcs   map[string]func(Query) answer
	queries []Query
}

type answer struct {
	data   string // JSON of "data"
	errors string // JSON of "errors" (a GraphQL error), when set
	status int
}

// New starts a fake GitHub with no answers; it is closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{Server: fakehttp.New(t), t: t, answers: map[string]answer{}, funcs: map[string]func(Query) answer{}}
	s.Handle("POST /graphql", s.graphql)
	return s
}

// Answer answers the operation named op with {"data": data}. data is JSON. op "" answers
// an operation without a name.
func (s *Server) Answer(op, data string) { s.set(op, answer{data: data, status: http.StatusOK}) }

// Fail answers the operation named op with status and a GraphQL error carrying message.
func (s *Server) Fail(op string, status int, message string) {
	b, _ := json.Marshal(message)
	s.set(op, answer{errors: `[{"message":` + string(b) + `}]`, status: status})
}

func (s *Server) set(op string, a answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[op] = a
}

// Clear takes away the answer Answer or Fail set for op (one ServeItems answers comes back).
func (s *Server) Clear(op string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.answers, op)
}

// Queries are the GraphQL requests received so far, in order.
func (s *Server) Queries() []Query {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

// opName finds the name of the first operation in a query document: "query Name(...)",
// "mutation Name {", after comments or fragments. An operation without a name ("{ viewer }",
// "query { ... }") is "": a test answers it with Answer("", ...).
var opName = regexp.MustCompile(`(?m)^\s*(?:query|mutation|subscription)\s+([_A-Za-z][_0-9A-Za-z]*)`)

func (s *Server) graphql(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query         string         `json:"query"`
		OperationName string         `json:"operationName"`
		Variables     map[string]any `json:"variables"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		s.t.Errorf("fakegithub: a GraphQL request that is not JSON: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	op := req.OperationName
	if op == "" {
		if m := opName.FindStringSubmatch(req.Query); m != nil {
			op = m[1]
		}
	}
	s.mu.Lock()
	q := Query{Operation: op, Query: req.Query, Variables: req.Variables}
	s.queries = append(s.queries, q)
	a, ok := s.answers[op]
	fn, isFunc := s.funcs[op]
	s.mu.Unlock()
	if isFunc && !ok { // an answer set by Answer or Fail wins (a failure put in)
		a, ok = fn(q), true
	}
	w.Header().Set("Content-Type", "application/json")
	if !ok {
		s.t.Errorf("fakegithub: no answer for the operation %q", op)
		w.WriteHeader(http.StatusOK) // GraphQL reports errors in the body
		_, _ = io.WriteString(w, `{"errors":[{"message":"fakegithub: no answer for this operation"}]}`)
		return
	}
	w.WriteHeader(a.status)
	if a.errors != "" && a.data != "" { // partly done (an alias of a mutation refused)
		_, _ = io.WriteString(w, `{"data":`+a.data+`,"errors":`+a.errors+`}`)
		return
	}
	if a.errors != "" {
		_, _ = io.WriteString(w, `{"errors":`+a.errors+`}`)
		return
	}
	_, _ = io.WriteString(w, `{"data":`+a.data+`}`)
}
