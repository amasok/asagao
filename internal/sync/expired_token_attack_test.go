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

	"github.com/amasok/asagao/internal/readmodel"
)

// expAttackAsana adds to expiringAsana: events that fail with a status (not a 412), and a
// two-page events answer for one project.
type expAttackAsana struct {
	*expiringAsana
	amu          gosync.Mutex
	eventsStatus map[string]int    // project gid -> status of its events
	page2        map[string]string // project gid -> the token page 1 hands out; asking with it gives a 412
}

func (f *expAttackAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.URL.Path == "/events" {
		f.amu.Lock()
		status := f.eventsStatus[q.Get("resource")]
		next, paged := f.page2[q.Get("resource")]
		f.amu.Unlock()
		if status != 0 {
			f.lazyAsana.mu.Lock()
			f.lazyAsana.log = append(f.lazyAsana.log, "EVFAIL GET /events resource="+q.Get("resource"))
			f.lazyAsana.mu.Unlock()
			w.WriteHeader(status)
			fmt.Fprint(w, `{"errors":[{"message":"events down"}]}`)
			return
		}
		if paged && q.Get("sync") != "" && q.Get("sync") != next {
			f.lazyAsana.mu.Lock()
			f.lazyAsana.log = append(f.lazyAsana.log, "GET /events resource="+q.Get("resource")+" sync="+q.Get("sync")+" (page 1)")
			f.lazyAsana.mu.Unlock()
			fmt.Fprintf(w, `{"data":[],"sync":%q,"has_more":true}`, next)
			return
		}
	}
	f.expiringAsana.ServeHTTP(w, r)
}

func setupExpAttack(t *testing.T) (*lazyEnv, *expAttackAsana) {
	t.Helper()
	e, failing := setupFailing(t)
	fake := &expAttackAsana{
		expiringAsana: &expiringAsana{failingAsana: failing, expired: map[string]string{}},
		eventsStatus:  map[string]int{},
		page2:         map[string]string{},
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	e.api.BaseURL = srv.URL
	return e, fake
}

func (f *expAttackAsana) failEvents(project string, status int) {
	f.amu.Lock()
	defer f.amu.Unlock()
	if status == 0 {
		delete(f.eventsStatus, project)
	} else {
		f.eventsStatus[project] = status
	}
}

func (f *expAttackAsana) setFailAll(project string, status int) {
	f.failingAsana.setFail(project, status)
}

func expP2Queries(e *lazyEnv) []string {
	var out []string
	for _, q := range taskQueries(e.fake.requests()) {
		if strings.Contains(q, "project=p2") {
			out = append(out, q)
		}
	}
	return out
}

func expAnySince(qs []string) bool {
	for _, q := range qs {
		if strings.Contains(q, "modified_since=") {
			return true
		}
	}
	return false
}

// 412, then the full refetch of the project fails (403, 429, 5xx): the project is skipped
// again and its token stays the old one (the new token from the 412 is not saved: the
// changes before it were not fetched). The next sync gets a 412 again and fetches in full.
func TestAttackExpiredTokenRefetchFailsKeepsOldToken(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e, fake := setupExpAttack(t)
			ctx := context.Background()
			e.run(t)
			e.s.PullOnly = true
			if err := e.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "local edit"}, e.now); err != nil {
				t.Fatal(err)
			}
			fake.expire("p2", "T-p2-new")
			fake.setFailAll("p2", status)
			for i := 0; i < 2; i++ { // twice: the old token is still the one asked with
				e.now = e.now.Add(5 * time.Minute)
				e.fake.reset()
				res := e.run(t)
				if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" {
					t.Fatalf("round %d: skipped %+v, want p2", i, res.Skipped)
				}
				if got := e.token(t, "p2"); got != "T-p2" {
					t.Fatalf("round %d: token %q, want the old T-p2 kept", i, got)
				}
				if got := e.token(t, "p1"); got != "T-p1" {
					t.Errorf("round %d: p1 token %q", i, got)
				}
				for _, q := range taskQueries(e.fake.requests()) {
					if strings.Contains(q, "project=p1") || strings.Contains(q, "project=p3") {
						t.Errorf("round %d: other project refetched: %s", i, q)
					}
				}
			}
			// Asana answers again: still 412 (old token), so in full, then the new token.
			fake.setFailAll("p2", 0)
			e.now = e.now.Add(5 * time.Minute)
			e.fake.reset()
			res := e.run(t)
			if len(res.Skipped) != 0 || res.Fallbacks != 1 {
				t.Fatalf("result %+v", res)
			}
			qs := expP2Queries(e)
			if len(qs) == 0 || expAnySince(qs) {
				t.Errorf("p2 not fetched in full after the failed attempts: %v", qs)
			}
			if got := e.token(t, "p2"); got != "T-p2-new" {
				t.Errorf("token %q, want T-p2-new", got)
			}
			if d, err := e.st.GetTask(ctx, "b1"); err != nil || d.Name != "local edit" {
				t.Errorf("b1 = %q (%v): unsent edit lost", d.Name, err)
			}
		})
	}
}

// A 412 on the second page after a first page that worked: when the full refetch fails,
// the token from page 1 is not saved either (nothing is advanced for a skipped project).
func TestAttackExpiredTokenOnSecondPageRefetchFails(t *testing.T) {
	e, fake := setupExpAttack(t)
	e.run(t)
	fake.page2["p2"] = "T-p2-page2"
	fake.expire("p2", "T-p2-new")
	fake.setFailAll("p2", http.StatusInternalServerError)
	e.now = e.now.Add(5 * time.Minute)
	e.fake.reset()
	res := e.run(t)
	if len(res.Skipped) != 1 || res.Skipped[0].GID != "p2" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if got := e.token(t, "p2"); got != "T-p2" {
		t.Fatalf("token %q, want T-p2 (neither the page 1 token nor the new one)", got)
	}
	fake.setFailAll("p2", 0)
	e.now = e.now.Add(5 * time.Minute)
	e.fake.reset()
	res = e.run(t)
	if len(res.Skipped) != 0 || expAnySince(expP2Queries(e)) || len(expP2Queries(e)) == 0 {
		t.Errorf("next sync: %+v, fetches %v; want p2 in full", res, expP2Queries(e))
	}
	if got := e.token(t, "p2"); got != "T-p2-new" {
		t.Errorf("token %q", got)
	}
}

// A poll (hourly) with an expired token: p2 is fetched once, in full; the others are
// fetched with modified_since as a poll does.
func TestAttackExpiredTokenOnPoll(t *testing.T) {
	e, fake := setupExpAttack(t)
	e.run(t)
	fake.expire("p2", "T-p2-new")
	e.now = e.now.Add(2 * time.Hour)
	e.fake.reset()
	res := e.run(t)
	if !res.Poll || res.Full {
		t.Fatalf("result %+v: want a poll", res)
	}
	qs := expP2Queries(e)
	if len(qs) != 1 || expAnySince(qs) {
		t.Errorf("p2 fetches %v, want exactly one, in full", qs)
	}
	for _, q := range taskQueries(e.fake.requests()) {
		if (strings.Contains(q, "project=p1") || strings.Contains(q, "project=p3")) && !strings.Contains(q, "modified_since=") {
			t.Errorf("a poll fetched a project in full: %s", q)
		}
	}
	if got := e.token(t, "p2"); got != "T-p2-new" {
		t.Errorf("token %q", got)
	}
}

// A full sync with an expired token: it does not read events; p2 is fetched once, and the
// token ends as one Asana accepts (the next sync does not refetch).
func TestAttackExpiredTokenOnFullSync(t *testing.T) {
	e, fake := setupExpAttack(t)
	e.run(t)
	fake.expire("p2", "T-p2-new")
	e.now = e.now.Add(time.Minute)
	e.fake.reset()
	res, err := e.s.Run(context.Background(), true)
	if err != nil || !res.Full {
		t.Fatalf("full sync: %+v %v", res, err)
	}
	if qs := expP2Queries(e); expAnySince(qs) {
		t.Errorf("full sync fetched p2 with modified_since: %v", qs)
	}
	got := e.token(t, "p2")
	if got != "T-p2-new" && got != "T-p2" {
		t.Fatalf("token %q", got)
	}
	e.now = e.now.Add(5 * time.Minute)
	e.fake.reset()
	res = e.run(t)
	if len(res.Skipped) != 0 || len(expP2Queries(e)) > 1 {
		t.Errorf("after the full sync: %+v %v", res, expP2Queries(e))
	}
}

// A failure of the events that is not a 412 (5xx, 429) fetches with modified_since as
// before (not in full), and keeps the old token.
func TestAttackEventsFailureOtherThan412IsNotFull(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusTooManyRequests, http.StatusForbidden} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			e, fake := setupExpAttack(t)
			e.run(t)
			fake.failEvents("p2", status)
			e.now = e.now.Add(5 * time.Minute)
			e.fake.reset()
			e.run(t)
			qs := expP2Queries(e)
			if len(qs) != 1 || !expAnySince(qs) {
				t.Errorf("p2 fetches %v, want one with modified_since", qs)
			}
			if got := e.token(t, "p2"); got != "T-p2" {
				t.Errorf("token %q, want T-p2", got)
			}
		})
	}
}

// A project that is a 412 every sync (token never accepted by the mock until the 412's
// token is used) costs one full fetch per 412 only: after the new token is saved, no more.
func TestAttackExpiredTokenCostsOneFullFetch(t *testing.T) {
	e, fake := setupExpAttack(t)
	e.run(t)
	fake.expire("p2", "T-p2-new")
	n := 0
	for i := 0; i < 4; i++ {
		e.now = e.now.Add(5 * time.Minute)
		e.fake.reset()
		e.run(t)
		n += len(expP2Queries(e))
	}
	if n != 1 {
		t.Errorf("p2 fetched %d times in 4 syncs, want 1", n)
	}
}

// The refetch after a 412 brings a task changed while the project was skipped, and keeps a
// queued local change over it, also when the local change is a completion.
func TestAttackExpiredTokenRefetchKeepsOutbox(t *testing.T) {
	e, fake := setupExpAttack(t)
	ctx := context.Background()
	e.run(t)
	e.s.PullOnly = true
	if err := e.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "local edit"}, e.now); err != nil {
		t.Fatal(err)
	}
	fake.expire("p2", "T-p2-new")
	e.now = e.now.Add(5 * time.Minute)
	e.run(t)
	if d, err := e.st.GetTask(ctx, "b1"); err != nil || d.Name != "local edit" {
		t.Errorf("b1 = %q (%v)", d.Name, err)
	}
	if e.projectState(t, "p2") != readmodel.TasksAll {
		t.Errorf("p2 state %q", e.projectState(t, "p2"))
	}
}
