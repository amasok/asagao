package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on tasks_synced_at and the recorded skipped projects (Issue #339): whatever
// fails in a run of syncs, a project's tasks_synced_at never claims a change that is not
// in the cache.

type fuzzVersion struct {
	n  int
	at time.Time
}

// fuzzAsana has two projects, four tasks (t3 in both) and a subtask of t1. Every change
// appends an event to the logs of its projects; a token is "<project>:<position>".
type fuzzAsana struct {
	mu      stdsync.Mutex
	members map[string][]string // task -> projects
	history map[string][]fuzzVersion
	logs    map[string][]string // project -> task gids changed

	// failures of the sync under way
	evFail, evPageFail, expire map[string]bool
	listFail                   map[string]int
	completedFail              map[string]int
	batchFail                  int
	subFail                    bool
}

func newFuzzAsana(at time.Time) *fuzzAsana {
	f := &fuzzAsana{
		members: map[string][]string{"t1": {"p1"}, "t2": {"p2"}, "t3": {"p1", "p2"}, "t4": {"p1"}, "s1": {"p1"}},
		history: map[string][]fuzzVersion{}, logs: map[string][]string{},
	}
	for gid := range f.members {
		f.history[gid] = []fuzzVersion{{0, at}}
	}
	f.heal()
	return f
}

func (f *fuzzAsana) heal() {
	f.evFail, f.evPageFail, f.expire = map[string]bool{}, map[string]bool{}, map[string]bool{}
	f.listFail, f.completedFail, f.batchFail, f.subFail = map[string]int{}, map[string]int{}, 0, false
}

func (f *fuzzAsana) change(gid string, at time.Time) {
	f.history[gid] = append(f.history[gid], fuzzVersion{len(f.history[gid]), at})
	for _, p := range f.members[gid] {
		f.logs[p] = append(f.logs[p], gid)
	}
}

func (f *fuzzAsana) json(gid string) string {
	h := f.history[gid]
	var ms []string
	if gid != "s1" {
		for _, p := range f.members[gid] {
			ms = append(ms, fmt.Sprintf(`{"project":{"gid":%q}}`, p))
		}
	}
	extra := ""
	if gid == "t1" {
		extra = `,"num_subtasks":1`
	}
	if gid == "s1" {
		extra = `,"parent":{"gid":"t1"}`
	}
	return fmt.Sprintf(`{"gid":%q,"name":"v%d","memberships":[%s]%s}`, gid, h[len(h)-1].n, strings.Join(ms, ","), extra)
}

func fuzzError(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	fmt.Fprint(w, `{"errors":[{"message":"no"}]}`)
}

func (f *fuzzAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	path := r.URL.Path
	switch {
	case path == "/users/me":
		fmt.Fprint(w, `{"data":{"gid":"u1","name":"Me"}}`)
	case path == "/workspaces":
		fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
	case path == "/projects":
		fmt.Fprint(w, `{"data":[{"gid":"p1","name":"P1","members":[{"gid":"u1"}]},{"gid":"p2","name":"P2","members":[{"gid":"u1"}]}]}`)
	case strings.HasSuffix(path, "/custom_field_settings"), strings.HasSuffix(path, "/sections"):
		fmt.Fprint(w, `{"data":[]}`)
	case path == "/tasks" && q.Get("assignee") == "me":
		fmt.Fprint(w, `{"data":[]}`)
	case path == "/tasks" && q.Get("project") != "":
		p := q.Get("project")
		var since time.Time
		if v := q.Get("modified_since"); v != "" {
			since, _ = time.Parse(time.RFC3339, v)
		}
		completedFetch := q.Get("modified_since") != "" && q.Get("modified_since") == q.Get("completed_since")
		if completedFetch && f.completedFail[p] != 0 {
			fuzzError(w, f.completedFail[p])
			return
		}
		if !completedFetch && f.listFail[p] != 0 {
			fuzzError(w, f.listFail[p])
			return
		}
		var out []string
		for _, gid := range []string{"t1", "t2", "t3", "t4"} {
			h := f.history[gid]
			if slices.Contains(f.members[gid], p) && (since.IsZero() || !h[len(h)-1].at.Before(since)) {
				out = append(out, f.json(gid))
			}
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(out, ","))
	case path == "/tasks/t1/subtasks":
		if f.subFail {
			fuzzError(w, 500)
			return
		}
		fmt.Fprintf(w, `{"data":[%s]}`, f.json("s1"))
	case strings.HasSuffix(path, "/subtasks"):
		fmt.Fprint(w, `{"data":[]}`)
	case path == "/events":
		p := q.Get("resource")
		n := len(f.logs[p])
		k, err := strconv.Atoi(strings.TrimPrefix(q.Get("sync"), p+":"))
		if f.evFail[p] {
			fuzzError(w, 503)
			return
		}
		if err != nil || f.expire[p] {
			w.WriteHeader(http.StatusPreconditionFailed)
			fmt.Fprintf(w, `{"errors":[{"message":"old"}],"sync":"%s:%d"}`, p, n)
			return
		}
		if f.evPageFail[p] && k%3 == 2 {
			fuzzError(w, 502)
			return
		}
		var evs []string
		if k < n {
			evs = append(evs, taskEvent(f.logs[p][k], "changed"))
		}
		next := min(k+1, n)
		fmt.Fprint(w, eventsJSON(evs, fmt.Sprintf("%s:%d", p, next), next < n))
	case path == "/batch":
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Data struct {
				Actions []struct {
					RelativePath string `json:"relative_path"`
				} `json:"actions"`
			} `json:"data"`
		}
		_ = json.Unmarshal(b, &req)
		if f.batchFail != 0 {
			fuzzError(w, f.batchFail)
			return
		}
		var out []string
		for _, a := range req.Data.Actions {
			out = append(out, fmt.Sprintf(`{"status_code":200,"body":{"data":%s}}`, f.json(strings.TrimPrefix(a.RelativePath, "/tasks/"))))
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(out, ","))
	case strings.HasPrefix(path, "/tasks/"):
		gid := strings.TrimPrefix(path, "/tasks/")
		if _, ok := f.members[gid]; !ok {
			fuzzError(w, 404)
			return
		}
		fmt.Fprintf(w, `{"data":%s}`, f.json(gid))
	default:
		fuzzError(w, 404)
	}
}

// brokenStore fails one of the writes at the end of a pull.
type brokenStore struct {
	*store.Store
	token, state, synced bool
}

var errBroken = errors.New("disk")

func (b *brokenStore) SetEventsToken(ctx context.Context, p, t string) error {
	if b.token && p == "p2" {
		return errBroken
	}
	return b.Store.SetEventsToken(ctx, p, t)
}

func (b *brokenStore) SetProjectTaskState(ctx context.Context, p, s string) error {
	if b.state {
		return errBroken
	}
	return b.Store.SetProjectTaskState(ctx, p, s)
}

func (b *brokenStore) SetProjectTasksSynced(ctx context.Context, p string, at time.Time, token string) error {
	if b.synced && p == "p2" {
		return errBroken
	}
	return b.Store.SetProjectTasksSynced(ctx, p, at, token)
}

func TestTasksSyncedRandomFailuresNeverClaimMissingChanges(t *testing.T) {
	seeds, steps := 40, 30
	if testing.Short() {
		seeds = 8
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			rng := rand.New(rand.NewSource(int64(seed)))
			now := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
			fake := newFuzzAsana(now.Add(-24 * time.Hour))
			srv := httptest.NewServer(fake)
			t.Cleanup(srv.Close)
			st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			api := asana.NewClient(srv.Client())
			api.BaseURL, api.MaxRetries = srv.URL, 0
			bs := &brokenStore{Store: st}
			s := &Syncer{API: api, Store: bs, Cfg: Config{CompletedDays: 14, LazyProjects: true, AllProjects: true},
				DeferCompleted: seed%2 == 0, now: func() time.Time { return now }}
			var trace []string
			gids := []string{"t1", "t2", "t3", "t4", "s1"}
			for step := range steps {
				var what []string
				note := func(format string, a ...any) { what = append(what, fmt.Sprintf(format, a...)) }
				fake.mu.Lock()
				fake.heal()
				changes := rng.Intn(3)
				if rng.Intn(10) == 0 {
					changes = 25 + rng.Intn(20) // more than one sync reads
				}
				for range changes {
					now = now.Add(time.Second)
					g := gids[rng.Intn(len(gids))]
					fake.change(g, now)
					note("change %s", g)
				}
				for _, p := range []string{"p1", "p2"} {
					switch rng.Intn(10) {
					case 0:
						fake.evFail[p] = true
						note("%s events 503", p)
					case 1:
						fake.evPageFail[p] = true
						note("%s events page fails", p)
					case 2:
						fake.expire[p] = true
						note("%s 412", p)
					case 3:
						fake.evFail[p], fake.listFail[p] = true, []int{403, 404, 503, 429}[rng.Intn(4)]
						note("%s skip %d", p, fake.listFail[p])
					case 4:
						fake.listFail[p] = []int{403, 503}[rng.Intn(2)]
						note("%s list %d", p, fake.listFail[p])
					case 5:
						fake.completedFail[p] = 403
						note("%s completed 403", p)
					}
				}
				if rng.Intn(5) == 0 {
					fake.batchFail = []int{500, 429, 400}[rng.Intn(3)]
					note("batch %d", fake.batchFail)
					if fake.batchFail == 400 {
						fake.batchFail = 500 // one by one would succeed
					}
				}
				if rng.Intn(15) == 0 {
					fake.subFail = true
					note("subtasks fail")
				}
				bs.token, bs.state, bs.synced = rng.Intn(15) == 0, rng.Intn(20) == 0, rng.Intn(15) == 0
				if bs.token || bs.state || bs.synced {
					note("store fails token=%t state=%t synced=%t", bs.token, bs.state, bs.synced)
				}
				older := ""
				if rng.Intn(15) == 0 { // an older version moved the token past what it has not stored
					older = []string{"p1", "p2"}[rng.Intn(2)]
					if v, _ := st.EventsToken(ctx, older); v != "" {
						if err := st.SetEventsToken(ctx, older, fmt.Sprintf("%s:%d", older, len(fake.logs[older]))); err != nil {
							t.Fatal(err)
						}
						note("older version moved %s", older)
					}
				}
				fake.mu.Unlock()

				d := []time.Duration{5 * time.Minute, 5 * time.Minute, 5 * time.Minute, 61 * time.Minute, 25 * time.Hour}[rng.Intn(5)]
				now = now.Add(d)
				full := rng.Intn(20) == 0
				res, err := s.Run(ctx, full)
				note("sync +%s full=%t/%t err=%v", d, full, res.Full, err)
				if err == nil && s.DeferCompleted && rng.Intn(2) == 0 {
					now = now.Add(time.Second)
					_, ferr := s.FetchCompleted(ctx)
					note("fetch completed err=%v", ferr)
				}
				trace = append(trace, fmt.Sprintf("%d: %s", step, strings.Join(what, "; ")))

				ps, err := st.ListProjects(ctx, false)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range ps {
					if p.TasksSyncedAt == nil {
						continue
					}
					for _, gid := range gids {
						if !slices.Contains(fake.members[gid], p.GID) {
							continue
						}
						want := 0
						for _, v := range fake.history[gid] {
							if v.at.Before(*p.TasksSyncedAt) {
								want = v.n
							}
						}
						have := -1
						if d, err := st.GetTask(ctx, gid); err == nil {
							have, _ = strconv.Atoi(strings.TrimPrefix(d.Name, "v"))
						}
						if have < want {
							t.Fatalf("seed %d: %s claims %s, but %s is v%d in the cache, v%d before then\n%s",
								seed, p.GID, p.TasksSyncedAt.Format(time.RFC3339), gid, have, want,
								strings.Join(trace, "\n"))
						}
					}
				}
			}
		})
	}
}

// Fetched whole while the events cannot be read: the token they stay at is remembered, so
// the time goes on once they can be read again, without waiting for another full sync.
func TestTasksSyncedGoesOnAfterFullWithoutEvents(t *testing.T) {
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	e.fake.events = func(string) (int, string) { return 503, `{}` }
	if res := e.run(t, FullSyncInterval); !res.Full {
		t.Fatalf("setup: want a full sync: %+v", res)
	}
	wantSynced(t, e, stampOf(e))
	e.fake.events = chain()
	e.run(t, 5*time.Minute)
	wantSynced(t, e, stampOf(e))
}

// Two syncers on one store: one is refused by the lock or they run in turn, and the
// recorded values stay readable.
func TestTasksSyncedTwoSyncers(t *testing.T) {
	ctx := context.Background()
	e := setupEvents(t)
	e.fake.events = chain()
	e.run(t, 0)
	other := &Syncer{API: e.s.API, Store: e.st, Cfg: e.s.Cfg, now: e.s.now}
	var wg stdsync.WaitGroup
	for _, s := range []*Syncer{e.s, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if _, err := s.Run(ctx, false); err != nil && !errors.Is(err, readmodel.ErrPushBusy) {
					t.Errorf("run: %v", err)
				}
				if _, err := s.FetchCompleted(ctx); err != nil && !errors.Is(err, readmodel.ErrPushBusy) {
					t.Errorf("fetch completed: %v", err)
				}
				if _, err := e.st.ListProjects(ctx, false); err != nil {
					t.Error(err)
				}
				if _, err := e.st.Stats(ctx); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	wantSynced(t, e, stampOf(e))
	if sk := lastSkippedOf(t, e.st); sk == nil || len(sk) != 0 {
		t.Errorf("skipped %#v", sk)
	}
}
