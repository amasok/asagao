package fakehttp

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// recorder is a testing.TB that keeps the failures a fake reports, so that a test can check
// that the fake fails the test it serves.
type recorder struct {
	testing.TB
	mu     sync.Mutex
	errors []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorder) failures() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.errors)
}

func get(t *testing.T, s *Server, method, path, body string) (int, string) {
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

func TestRecordsRequestsAndAnswersFromRoutes(t *testing.T) {
	s := New(t)
	var seen string
	s.Handle("PUT /tasks/{gid}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // the route still reads the body the server recorded
		seen = r.PathValue("gid") + " " + string(b)
		fmt.Fprint(w, "ok")
	})
	if code, body := get(t, s, http.MethodPut, "/tasks/t1?opt_fields=name", `{"data":{}}`); code != 200 || body != "ok" {
		t.Fatalf("answer = %d %q", code, body)
	}
	if seen != `t1 {"data":{}}` {
		t.Errorf("the route saw %q", seen)
	}
	reqs := s.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", reqs)
	}
	r := reqs[0]
	if r.String() != "PUT /tasks/t1" || r.URL != "/tasks/t1?opt_fields=name" || r.Query.Get("opt_fields") != "name" || string(r.Body) != `{"data":{}}` {
		t.Errorf("recorded %+v", r)
	}
	if got := s.Paths(); !slices.Equal(got, []string{"PUT /tasks/t1"}) {
		t.Errorf("Paths = %v", got)
	}
	if s.Count("PUT /tasks/t1") != 1 || s.Count("GET /tasks/t1") != 0 {
		t.Errorf("Count is wrong")
	}
}

func TestRequestWithoutRouteFailsTheTest(t *testing.T) {
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/projects"},   // no route at all
		{http.MethodDelete, "/tasks/1"}, // a route for the path, but not the method
	} {
		rec := &recorder{TB: t}
		s := New(rec)
		s.Handle("GET /tasks/{gid}", func(w http.ResponseWriter, r *http.Request) {})
		code, _ := get(t, s, c.method, c.path, "")
		if code != http.StatusNotFound {
			t.Errorf("%s %s: status %d, want 404", c.method, c.path, code)
		}
		if f := rec.failures(); len(f) != 1 || !strings.Contains(f[0], "unexpected request "+c.method+" "+c.path) {
			t.Errorf("%s %s: failures = %q", c.method, c.path, f)
		}
		if got := s.Paths(); !slices.Equal(got, []string{c.method + " " + c.path}) {
			t.Errorf("%s %s: the unexpected request is not recorded: %v", c.method, c.path, got)
		}
	}
}

func TestWrapRunsAroundTheRoutes(t *testing.T) {
	rec := &recorder{TB: t}
	s := New(rec)
	s.Handle("GET /a", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "a") })
	order := []string{}
	for _, name := range []string{"inner", "outer"} {
		s.Wrap(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				w.Header().Set("X-"+name, "1")
				if r.URL.Path == "/short" {
					fmt.Fprint(w, "short")
					return
				}
				next.ServeHTTP(w, r)
			})
		})
	}
	if code, body := get(t, s, http.MethodGet, "/a", ""); code != 200 || body != "a" {
		t.Errorf("GET /a = %d %q", code, body)
	}
	if !slices.Equal(order, []string{"outer", "inner"}) {
		t.Errorf("order = %v, want the last Wrap outermost", order)
	}
	if code, body := get(t, s, http.MethodGet, "/short", ""); code != 200 || body != "short" {
		t.Errorf("GET /short = %d %q", code, body)
	}
	if f := rec.failures(); len(f) != 0 {
		t.Errorf("a request a wrapper answered failed the test: %q", f)
	}
	s.Wrap(func(next http.Handler) http.Handler {
		_ = s.Requests() // a wrapper may ask the server while it is put together
		return next
	})
	get(t, s, http.MethodGet, "/b", "") // passed on to the routes: no route
	if f := rec.failures(); len(f) != 1 || !strings.Contains(f[0], "unexpected request GET /b") {
		t.Errorf("failures = %q", f)
	}
	if got := s.Paths(); !slices.Equal(got, []string{"GET /a", "GET /short", "GET /b"}) {
		t.Errorf("Paths = %v", got)
	}
}
