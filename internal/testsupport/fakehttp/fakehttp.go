// Package fakehttp is the base of the fake services that the tests talk to instead of the
// real ones (fakeasana for Asana's REST API, fakegithub for GitHub's GraphQL API, Issue
// #111): an httptest server that records every request and answers from the routes a test
// sets. A request that no route matches fails the test, so a fake never answers something
// the test did not decide.
//
// Only tests import it (archtest checks this). It uses the standard library and the other
// test support packages only.
package fakehttp

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"
)

// Request is one request the server received, as it came.
type Request struct {
	Method string
	Path   string
	URL    string // the request's URL as sent: path and raw query, escapes kept
	Query  url.Values
	Header http.Header
	Body   []byte
}

// String is "METHOD path", the form the tests compare.
func (r Request) String() string { return r.Method + " " + r.Path }

// Server is a fake HTTP service. Its URL is where the client under test is pointed; it is
// closed when the test ends.
type Server struct {
	URL string

	t   testing.TB
	srv *httptest.Server
	mux *http.ServeMux

	mu   sync.Mutex
	reqs []Request
	wrap []func(http.Handler) http.Handler
}

// New starts a server with no routes. Add them with Handle before the code under test
// sends its first request (routes may also be added later, from the test's goroutine).
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{t: t, mux: http.NewServeMux()}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// Client is an *http.Client that reaches the server.
func (s *Server) Client() *http.Client { return s.srv.Client() }

// Close stops the server before the test ends (a test of what happens when the service
// goes away). It is closed at the end of the test anyway.
func (s *Server) Close() { s.srv.Close() }

// Handle answers the requests that pattern matches with h. pattern is an http.ServeMux
// pattern: "GET /tasks/{gid}", "/users/me" (any method), "POST /graphql". Each pattern may
// be set once (ServeMux panics on a second registration of the same one).
func (s *Server) Handle(pattern string, h http.HandlerFunc) { s.mux.HandleFunc(pattern, h) }

// Wrap puts mw around the routes, for what a test does to every answer (a Date header, a
// path answered differently for a while). The request is recorded before mw sees it, and
// the routing that mw calls still fails the test on a request without a route. The last
// Wrap is the outermost. mw is called for each request.
func (s *Server) Wrap(mw func(next http.Handler) http.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrap = append(s.wrap, mw)
}

// Requests are the requests received so far, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

// Paths are the requests received so far as "METHOD path", in order.
func (s *Server) Paths() []string {
	reqs := s.Requests()
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.String()
	}
	return out
}

// Count is the number of requests received so far whose "METHOD path" is key.
func (s *Server) Count(key string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.String() == key {
			n++
		}
	}
	return n
}

// serve records r and passes it to the wrappers and its route.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Errorf("fakehttp: reading the body of %s %s: %v", r.Method, r.URL.Path, err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	s.reqs = append(s.reqs, Request{Method: r.Method, Path: r.URL.Path, URL: r.URL.String(), Query: r.URL.Query(), Header: r.Header.Clone(), Body: body})
	wrap := slices.Clone(s.wrap)
	s.mu.Unlock()
	var h http.Handler = http.HandlerFunc(s.route)
	for _, mw := range wrap { // outside the lock: mw may ask the server (Requests)
		h = mw(h)
	}
	h.ServeHTTP(w, r)
}

// route passes r to its route. A request without one fails the test and is answered 404.
func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	if _, pattern := s.mux.Handler(r); pattern == "" {
		s.t.Errorf("fakehttp: unexpected request %s %s", r.Method, r.URL)
		http.Error(w, fmt.Sprintf("no route for %s %s", r.Method, r.URL.Path), http.StatusNotFound)
		return
	}
	s.mux.ServeHTTP(w, r)
}
