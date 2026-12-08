package sync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"testing"
	"time"
)

// expiringAsana is failingAsana whose events can answer 412 for one project's token, as
// Asana does once a token is about 24 hours old.
type expiringAsana struct {
	*failingAsana
	mu      gosync.Mutex
	expired map[string]string // project gid -> the new token the 412 gives
}

func (f *expiringAsana) expire(project, fresh string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expired[project] = fresh
}

func (f *expiringAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	fresh, ok := f.expired[q.Get("resource")]
	f.mu.Unlock()
	if r.URL.Path == "/events" && ok && q.Get("sync") != fresh {
		f.lazyAsana.mu.Lock()
		f.lazyAsana.log = append(f.lazyAsana.log, "412 GET /events resource="+q.Get("resource")+" sync="+q.Get("sync"))
		f.lazyAsana.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		fmt.Fprintf(w, `{"errors":[{"message":"Sync token invalid or too old"}],"sync":%q}`, fresh)
		return
	}
	f.failingAsana.ServeHTTP(w, r)
}

// #225: a project skipped (#222) keeps its events token while the other projects go on.
// When that token has expired by the time Asana answers for the project again, the 412
// fetches the project in full at once: modified_since from the last sync would miss what
// changed while it was skipped (until the next full sync, up to 24 hours later). Only that
// project is fetched again, its new token is saved, and unsent local changes still win.
func TestExpiredTokenOfSkippedProjectRefetchesItInFull(t *testing.T) {
	e, failing := setupFailing(t)
	fake := &expiringAsana{failingAsana: failing, expired: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	e.api.BaseURL = srv.URL
	ctx := context.Background()

	e.run(t) // full: every project fetched, tokens T-p1, T-p2, T-p3
	if e.token(t, "p2") != "T-p2" {
		t.Fatalf("setup: p2 token %q", e.token(t, "p2"))
	}
	// An unsent local edit of a p2 task, kept queued.
	e.s.PullOnly = true
	if err := e.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "local edit"}, e.now); err != nil {
		t.Fatal(err)
	}

	// p2 is refused for a while: every poll skips it and keeps its token.
	failing.setFail("p2", http.StatusForbidden)
	for range 3 {
		e.now = e.now.Add(time.Hour)
		res := e.run(t)
		if !res.Poll || res.Full || len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" {
			t.Fatalf("setup: expected a poll skipping p2: %+v", res)
		}
		if e.token(t, "p2") != "T-p2" {
			t.Fatalf("skipped p2's token moved to %q", e.token(t, "p2"))
		}
	}

	// Asana answers for p2 again, but its token has expired meanwhile. The next sync is
	// neither a poll nor a full sync.
	failing.setFail("p2", 0)
	fake.expire("p2", "T-p2-new")
	e.now = e.now.Add(5 * time.Minute)
	e.fake.reset()
	res := e.run(t)
	if res.Poll || res.Full || len(res.Skipped) != 0 || res.Fallbacks != 1 {
		t.Fatalf("result %+v: want an events sync with one fallback (p2)", res)
	}
	var p2 []string
	for _, q := range taskQueries(e.fake.requests()) {
		if strings.Contains(q, "project=p1") || strings.Contains(q, "project=p3") {
			t.Errorf("a project whose events work is fetched: %s", q)
		}
		if strings.Contains(q, "project=p2") {
			p2 = append(p2, q)
		}
	}
	if len(p2) == 0 {
		t.Fatalf("p2 not fetched after its 412: %v", e.fake.requests())
	}
	for _, q := range p2 {
		if strings.Contains(q, "modified_since=") {
			t.Errorf("p2 fetched with modified_since after an expired token: %s (changes while it was skipped are missed)", q)
		}
	}
	if got := e.token(t, "p2"); got != "T-p2-new" {
		t.Errorf("p2 token %q, want the new one from the 412", got)
	}
	for _, p := range []string{"p1", "p3"} {
		if got := e.token(t, p); got != "T-"+p {
			t.Errorf("%s token %q, want T-%s", p, got, p)
		}
	}
	d, err := e.st.GetTask(ctx, "b1")
	if err != nil || d.Name != "local edit" {
		t.Errorf("b1 = %q (%v): the unsent local edit must win over the refetch", d.Name, err)
	}

	// Back to events: the next sync reads p2's events from the new token.
	e.now = e.now.Add(5 * time.Minute)
	e.fake.reset()
	if res := e.run(t); res.Fallbacks != 0 || len(touches(taskQueries(e.fake.requests()), "p2")) != 0 {
		t.Errorf("p2 still refetched: %+v %v", res, e.fake.requests())
	}
}
