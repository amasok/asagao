package ghsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// spyStore records what the provider asks the store to save.
type spyStore struct {
	*store.Store
	saves []readmodel.GitHubSave
}

func (s *spyStore) SaveGitHub(ctx context.Context, gen int64, w readmodel.GitHubSave, now time.Time) (int64, error) {
	s.saves = append(s.saves, w)
	return s.Store.SaveGitHub(ctx, gen, w, now)
}

// hookClient runs hook before the n-th item page (1-based) is answered.
type hookClient struct {
	*fakeClient
	pages int
	hook  func(n int)
}

func (h *hookClient) ProjectItems(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error) {
	h.pages++
	if h.hook != nil {
		h.hook(h.pages)
	}
	return h.fakeClient.ProjectItems(ctx, id, after, first)
}

func pullsSaved(t *testing.T, st *store.Store) int {
	t.Helper()
	return len(pullsKept(t, st))
}

// A page of far more items than asked (a hostile or broken answer) is cut at MaxItems.
func TestAttackHugePageCutAtMaxItems(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 6000, t0)
	h := &hookClient{fakeClient: f}
	// Whatever "first" is, the fake gives everything in one page.
	f.mu.Lock()
	all := f.items["PVT_1"]
	f.mu.Unlock()
	p := provider(&bigPageClient{hookClient: h, all: all}, st, Config{Projects: []string{"amasok/1"}})
	res := syncOnce(t, p)
	if n := len(itemIDs(t, st, "amasok/1")); n != MaxItems {
		t.Fatalf("%d items kept (want %d); %+v", n, MaxItems, res)
	}
	if res.Items > MaxItems {
		t.Errorf("result counts %d items", res.Items)
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "2000") {
		t.Errorf("no warning of the cut: %v", res.Warnings)
	}
}

type bigPageClient struct {
	*hookClient
	all []ghmodel.ProjectItem
}

func (b *bigPageClient) ProjectItems(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error) {
	return ghmodel.ItemPage{Items: slices.Clone(b.all), Viewer: b.viewer, Rate: b.rate, HasNext: true, EndCursor: "x"}, nil
}

// Values of no field the project has, of another field's choice, of the wrong type, and a
// choice of another field are not written.
func TestAttackValuesOfNoFieldAreNotSaved(t *testing.T) {
	spy := &spyStore{Store: openStore(t)}
	f := newFake()
	pj := ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1, UpdatedAt: t0,
		Fields: []ghmodel.ProjectField{
			{ID: "F_status", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{{ID: "o_todo"}}},
			{ID: "F_other", Name: "Other", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{{ID: "o_x"}}},
			{ID: "F_it", Name: "It", Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{{ID: "i1"}}},
			{ID: "F_due", Name: "Due", Type: ghmodel.FieldDate},
			{ID: "F_n", Name: "N", Type: ghmodel.FieldNumber},
			{ID: "F_t", Name: "T", Type: ghmodel.FieldText},
		}}
	f.projects["amasok/1"] = pj
	n := 1.5
	it := item("PVTI_1")
	it.Values = map[string]ghmodel.FieldValue{
		"F_status": {Option: "o_x"},         // a choice of another field
		"F_other":  {Option: "o_x"},         // fine
		"F_ghost":  {Text: "no such field"}, // no field
		"F_it":     {Option: "i1"},          // wrong type
		"F_due":    {Text: "2026-01-01"},    // wrong type
		"F_n":      {Number: &n},            // fine
		"F_t":      {Text: ""},              // empty
	}
	f.items["PVT_1"] = []ghmodel.ProjectItem{it}
	p := New(f, spy, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return t0 }})
	syncOnce(t, p)
	var got map[string]ghmodel.FieldValue
	for _, s := range spy.saves {
		if s.Projects == nil {
			continue
		}
		for _, w := range s.Projects.Projects {
			for _, i := range w.Items {
				got = i.Item.Values
			}
		}
	}
	if len(got) != 2 || got["F_other"].Option != "o_x" || got["F_n"].Number == nil {
		t.Errorf("values saved: %+v", got)
	}
}

// A page failing for the rate limit (or the pause after it) in the middle of a round keeps
// the items of the round before; the next sync goes on from the cursor and only at the end
// the items not seen go.
func TestAttackRoundSurvivesPause(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	now := t0
	h := &hookClient{fakeClient: f}
	p := provider(h, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if len(itemIDs(t, st, "amasok/1")) != 250 {
		t.Fatal("first round")
	}
	// A new round (the project changed) with other items; page 2 is rate limited.
	f.project("amasok/1", "PVT_1", 0, t0.Add(time.Minute))
	var next []ghmodel.ProjectItem
	for i := range 250 {
		next = append(next, item(fmt.Sprintf("PVTI_n%d", i)))
	}
	f.mu.Lock()
	f.items["PVT_1"] = next
	f.mu.Unlock()
	h.hook = func(n int) {
		if n == 2 {
			f.mu.Lock()
			f.rate = ghmodel.Rate{Known: true, Remaining: 3, ResetAt: t0.Add(10 * time.Minute)}
			f.mu.Unlock()
		}
	}
	h.pages = 0
	syncAt(t, p, &now, t0.Add(2*time.Minute), false)
	states, _ := st.GitHubProjectsState(ctx)
	s := states["amasok/1"]
	if s.Cursor == "" {
		t.Fatalf("no cursor kept after the pause: %+v", s)
	}
	ids := itemIDs(t, st, "amasok/1")
	if len(ids) < 250 || !slices.Contains(ids, "gh:PVTI_PVT_1_0") {
		t.Fatalf("the previous round's items went before the round ended: %d", len(ids))
	}
	pages := h.pages
	// Paused: nothing is asked.
	syncAt(t, p, &now, t0.Add(3*time.Minute), false)
	if h.pages != pages {
		t.Errorf("asked during the pause")
	}
	// After the pause the round ends from its cursor.
	f.mu.Lock()
	f.rate = ghmodel.Rate{}
	f.mu.Unlock()
	h.hook = nil
	syncAt(t, p, &now, t0.Add(12*time.Minute), false)
	ids = itemIDs(t, st, "amasok/1")
	if len(ids) != 250 || ids[0] != "gh:PVTI_n0" || slices.Contains(ids, "gh:PVTI_PVT_1_0") {
		t.Errorf("after the round: %d items, first %v", len(ids), ids[:1])
	}
}

// The budget ending half-way through a round leaves the cursor, not a deletion.
func TestAttackBudgetEndKeepsOldItems(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 100, t0)
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	// 4000 items would need more than the budget: 40 reserved requests = 4000 items at most
	// but the project is cut at MaxItems, so use 2 projects of 2000 to exhaust the reserve.
	f.project("org/2", "PVT_2", 2000, t0)
	f.project("amasok/1", "PVT_1", 2000, t0.Add(time.Minute))
	p = provider(f, st, Config{Projects: []string{"amasok/1", "org/2"}, Now: func() time.Time { return now }})
	now = t0.Add(2 * time.Minute)
	for i := 0; i < 2; i++ {
		syncAt(t, p, &now, now.Add(time.Minute), true)
		states, _ := st.GitHubProjectsState(ctx)
		for spec, s := range states {
			if s.Cursor != "" && s.Seen == 0 && s.Pass != "" {
				t.Errorf("round %d %s: a cursor with no items kept: %+v", i, spec, s)
			}
		}
	}
	for _, spec := range []string{"amasok/1", "org/2"} {
		if n := len(itemIDs(t, st, spec)); n != 2000 {
			t.Errorf("%s: %d items after the rounds", spec, n)
		}
	}
}

// The account changing in the middle of a round (gh switched): the cache is emptied and
// filled again; nothing of the first account stays.
func TestAttackAccountSwitchMidRound(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	h := &hookClient{fakeClient: f}
	now := t0
	p := provider(h, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now },
		SameToken: func(context.Context) (bool, error) { return true, nil }})
	syncAt(t, p, &now, t0, false) // account me, 250 items

	var other []ghmodel.ProjectItem
	for i := range 130 {
		other = append(other, item(fmt.Sprintf("PVTI_o%d", i)))
	}
	h.pages = 0
	h.hook = func(n int) {
		if n == 2 { // after the first page, another account
			f.mu.Lock()
			f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
			f.items["PVT_1"] = other
			f.mu.Unlock()
		}
	}
	f.project("amasok/1", "PVT_1", 0, t0.Add(time.Minute))
	f.mu.Lock()
	f.items["PVT_1"] = f.items["PVT_1"][:0]
	for i := range 250 {
		f.items["PVT_1"] = append(f.items["PVT_1"], item(fmt.Sprintf("PVTI_m%d", i)))
	}
	f.mu.Unlock()
	now = t0.Add(2 * time.Minute)
	// The switch inside a sync may end it with an error; either way nothing of the first
	// account stays, and the next sync fills the cache from the new account.
	_, _ = p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	for _, id := range itemIDs(t, st, "amasok/1") {
		if strings.HasPrefix(id, "gh:PVTI_m") || strings.HasPrefix(id, "gh:PVTI_PVT_1_") {
			t.Fatalf("an item of the first account stayed after the sync: %s", id)
		}
	}
	h.hook = nil
	now = t0.Add(3 * time.Minute)
	if res, err := p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true}); err != nil {
		t.Fatalf("next sync: %v %+v", err, res)
	}
	ids := itemIDs(t, st, "amasok/1")
	for _, id := range ids {
		if strings.HasPrefix(id, "gh:PVTI_m") || strings.HasPrefix(id, "gh:PVTI_PVT_1_") {
			t.Fatalf("an item of the first account stayed: %s (of %d)", id, len(ids))
		}
	}
	if len(ids) != 130 {
		t.Errorf("%d items of the new account", len(ids))
	}
}

// A login (ResetGitHub) during a sync: the sync writes nothing at the old generation, the
// Projects included.
func TestAttackGenerationChangesDuringSync(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	h := &hookClient{fakeClient: f}
	h.hook = func(n int) {
		if n == 2 {
			if _, err := st.BumpGitHubGeneration(context.Background()); err != nil {
				t.Error(err)
			}
		}
	}
	p := provider(h, st, Config{Projects: []string{"amasok/1"}})
	_, err := p.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Fatalf("err = %v", err)
	}
	if n := len(itemIDs(t, st, "amasok/1")); n != 0 {
		t.Errorf("%d items written at an old generation", n)
	}
	if states, _ := st.GitHubProjectsState(context.Background()); len(states) != 0 {
		t.Errorf("projects written at an old generation: %+v", states)
	}
}

// Failures of the Projects' part other than a refused token or the rate limit leave the
// pull requests saved and the sync without an error.
func TestAttackProjectsFailureKeepsPulls(t *testing.T) {
	errs := map[string]error{
		"500":      errors.New("HTTP 500"),
		"502":      &fakeTemporary{},
		"graphql":  errors.New("Something went wrong"),
		"notfound": errors.New("the project was not found"),
	}
	// request 1 = the repository, 2 = the projects, 3 = the first page of items.
	for name, e := range errs {
		for _, at := range []int{2, 3, 4} {
			t.Run(fmt.Sprintf("%s@%d", name, at), func(t *testing.T) {
				st := openStore(t)
				f := newFake()
				f.project("amasok/1", "PVT_1", 250, t0)
				f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0, taskRef)}
				f.fail[at] = e
				p := provider(f, st, Config{Projects: []string{"amasok/1"}, Repos: []string{"o/r"}})
				res := syncOnce(t, p)
				if res.Error != "" {
					t.Errorf("the sync failed: %q", res.Error)
				}
				if pullsSaved(t, st) != 1 {
					t.Errorf("the pull request was not saved")
				}
				// The next sync (not asked by the user, the failure forgotten) completes.
				p2 := provider(f, st, Config{Projects: []string{"amasok/1"}, Repos: []string{"o/r"}, Generation: p.cfg.Generation})
				syncOnce(t, p2)
				if n := len(itemIDs(t, st, "amasok/1")); n != 250 {
					t.Errorf("%d items after the next sync", n)
				}
			})
		}
	}
}

// A refused token (401) stops the sync with the connection error; the rate limit pauses
// and the pull requests are still saved.
func TestAttackProjectsRefusedAndRateLimited(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0, taskRef)}
	f.fail[2] = &ghmodel.RateLimitedError{Until: t0.Add(5 * time.Minute)}
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Repos: []string{"o/r"}})
	res := syncOnce(t, p)
	if res.PausedUntil == "" || pullsSaved(t, st) != 1 {
		t.Errorf("rate limited at the projects: %+v, pulls %d", res, pullsSaved(t, st))
	}

	st2 := openStore(t)
	f2 := newFake()
	f2.project("amasok/1", "PVT_1", 250, t0)
	f2.fail[3] = ghmodel.ErrUnauthorized
	p2 := provider(f2, st2, Config{Projects: []string{"amasok/1"}, Repos: []string{"o/r"}})
	f2.repos["o/r"] = nil
	_, err := p2.Sync(context.Background(), readmodel.SyncOptions{Interactive: true})
	if !errors.Is(err, readmodel.ErrTokenRefused) {
		t.Errorf("a refused token on a page: %v", err)
	}
}

// The settings read again: the case and the leading zeros are made one spec, the doubles
// and the malformed go, and an empty list removes every project.
func TestAttackNormalizeProject(t *testing.T) {
	for in, want := range map[string]string{
		"Amasok/01": "amasok/1", "AMASOK/1": "amasok/1", "amasok/000100": "amasok/100",
		"amasok/0": "", "amasok/-1": "", "amasok/": "", "/1": "", "amasok": "", "a/b/1": "", "amasok/1.5": "",
		"amasok/ 1": "", "amasok/99999999999999999999": "", "": "/", "amasok/١": "",
	} {
		if want == "/" {
			want = ""
		}
		if got := NormalizeProject(in); got != want {
			t.Errorf("NormalizeProject(%q) = %q, want %q", in, got, want)
		}
	}
	got := normalizeProjects([]string{"Amasok/1", "amasok/01", "org/2", "bad", "ORG/2"})
	if !slices.Equal(got, []string{"amasok/1", "org/2"}) {
		t.Errorf("normalizeProjects = %v", got)
	}
}

// NormalizeProject must not accept what the settings refuse (a sign, a plus).
func TestAttackNormalizeProjectRefusesWhatSettingsRefuse(t *testing.T) {
	for _, in := range []string{"amasok/+1", "own er/1", "amasok/1\n", "ama\x00sok/1"} {
		if got := NormalizeProject(in); got != "" {
			t.Errorf("NormalizeProject(%q) = %q, want it refused", in, got)
		}
	}
}

func TestAttackLoadProjectsEmptyRemovesAll(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 3, t0)
	specs := []string{"Amasok/01"}
	now := t0
	p := provider(f, st, Config{LoadProjects: func() ([]string, error) { return specs, nil }, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if len(itemIDs(t, st, "amasok/1")) != 3 {
		t.Fatal("not fetched")
	}
	specs = nil
	syncAt(t, p, &now, t0.Add(time.Minute), false)
	if s, _ := st.GitHubProjectsState(ctx); len(s) != 0 || len(itemIDs(t, st, "amasok/1")) != 0 {
		t.Errorf("an empty list kept projects: %+v", s)
	}
	if q := asked(f, "projects"); len(q) != 1 {
		t.Errorf("projects asked with none listed: %v", q)
	}
	// And the same project listed under another case is the same project, not a second.
	specs = []string{"AMASOK/1", "amasok/001"}
	syncAt(t, p, &now, t0.Add(2*time.Minute), false)
	if s, _ := st.GitHubProjectsState(ctx); len(s) != 1 {
		t.Errorf("projects: %+v", s)
	}
}

// A project GitHub gives again under the same spec with another id (deleted and made again)
// loses the old items, even when a round was half-way.
func TestAttackProjectRecreatedMidRound(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	h := &hookClient{fakeClient: f}
	now := t0
	p := provider(h, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	h.hook = func(n int) {
		if n == 2 {
			f.mu.Lock()
			f.itemFail[100] = errors.New("HTTP 500")
			f.mu.Unlock()
		}
	}
	syncAt(t, p, &now, t0, false)
	states, _ := st.GitHubProjectsState(ctx)
	if states["amasok/1"].Cursor == "" {
		t.Fatalf("no half-way round: %+v", states)
	}
	f.mu.Lock()
	f.itemFail = map[int]error{}
	f.mu.Unlock()
	h.hook = nil
	f.project("amasok/1", "PVT_2", 5, t0.Add(time.Minute))
	syncAt(t, p, &now, t0.Add(2*time.Minute), false)
	ids := itemIDs(t, st, "amasok/1")
	if len(ids) != 5 {
		t.Errorf("%d items; the old project's stayed or the round did not start again", len(ids))
	}
	states, _ = st.GitHubProjectsState(ctx)
	if states["amasok/1"].Cursor != "" || states["amasok/1"].ID != "gh:PVT_2" {
		t.Errorf("state %+v", states["amasok/1"])
	}
}

// A round stopped half-way whose cursor GitHub no longer accepts must not stay stuck for
// good: some later sync (not --full) ends the round.
func TestAttackStaleCursorDoesNotStickForever(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	now := t0
	c := &staleCursorClient{fakeClient: f}
	p := provider(c, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	f.itemFail[100] = nil
	c.failAfter = "" // the first sync: page 2 fails with a 500 at every size
	f.mu.Lock()
	f.fail[3] = errors.New("HTTP 500") // projects def = 1 (no repos), page 1 = 2, page 2 = 3
	f.mu.Unlock()
	syncAt(t, p, &now, t0, false)
	c.failAfter = "100" // now GitHub refuses the cursor of the page-2 start
	var last int
	for i := 1; i <= 6; i++ {
		syncAt(t, p, &now, t0.Add(time.Duration(i)*20*time.Minute), true)
		last = len(itemIDs(t, st, "amasok/1"))
	}
	states, _ := st.GitHubProjectsState(context.Background())
	if states["amasok/1"].Cursor != "" || last != 250 {
		t.Errorf("stuck on a cursor GitHub refuses: %+v, %d items", states["amasok/1"], last)
	}
}

type staleCursorClient struct {
	*fakeClient
	failAfter string
}

// ProjectItems refuses cursor failAfter until a round starts again from the first page:
// the cursors it gives then are new ones (an expired cursor, not a page that always fails).
func (c *staleCursorClient) ProjectItems(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error) {
	if c.failAfter != "" && after == "" {
		c.failAfter = ""
	}
	if c.failAfter != "" && after == c.failAfter {
		return ghmodel.ItemPage{}, errors.New("Variable $after of type String was provided invalid value")
	}
	return c.fakeClient.ProjectItems(ctx, id, after, first)
}

// Item details: exactly ItemDetailsInterval is old enough; a clock gone back fetches; ids
// not of a kept item (or hostile) ask nothing; another account writes nothing.
func TestAttackItemDetailsEdges(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 1, t0)
	f.details["PVTI_PVT_1_0"] = ghmodel.ItemDetails{Body: "b"}
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(p.Details(ctx, "gh:PVTI_PVT_1_0"))
	n := len(asked(f, "item "))
	if n != 1 {
		t.Fatalf("asked %d", n)
	}
	// DetailsInterval for the asked mark is shared with the pull requests: step past it too.
	now = t0.Add(ItemDetailsInterval - time.Second)
	must(p.Details(ctx, "gh:PVTI_PVT_1_0"))
	if len(asked(f, "item ")) != 1 {
		t.Error("fetched a second before the interval")
	}
	now = t0.Add(ItemDetailsInterval)
	must(p.Details(ctx, "gh:PVTI_PVT_1_0"))
	if len(asked(f, "item ")) != 2 {
		t.Error("not fetched at exactly the interval")
	}
	for _, id := range []string{"gh:PVTI_' OR 1=1 --", "PVTI_", "gh:PVTI_PVT_1_0 ", "gh:PVTI_\n", "gh:" + strings.Repeat("PVTI_a", 5000)} {
		before := len(asked(f, "item "))
		if err := p.Details(ctx, id); err != nil || len(asked(f, "item ")) != before {
			t.Errorf("hostile id %.20q: err %v, asked %d more", id, err, len(asked(f, "item "))-before)
		}
	}
	// A clock gone back: the details written "in the future" are not fresh.
	now = t0.Add(-time.Hour)
	must(p.Details(ctx, "gh:PVTI_PVT_1_0"))
	if len(asked(f, "item ")) != 3 {
		t.Errorf("a clock gone back did not fetch: %d", len(asked(f, "item ")))
	}
	// Another account behind the same login: nothing is written.
	f.mu.Lock()
	f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	f.details["PVTI_PVT_1_0"] = ghmodel.ItemDetails{Body: "SECRET of the other account"}
	f.mu.Unlock()
	now = t0.Add(time.Hour)
	if err := p.Details(ctx, "gh:PVTI_PVT_1_0"); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("another account: %v", err)
	}
	// 401 on details is a token problem, not a swallowed error.
	f.mu.Lock()
	f.viewer = ghmodel.Viewer{ID: "U_me", Login: "me"}
	f.fail[f.requests+1] = ghmodel.ErrUnauthorized
	f.mu.Unlock()
	now = t0.Add(3 * time.Hour)
	if err := p.Details(ctx, "gh:PVTI_PVT_1_0"); err == nil {
		t.Error("a refused token on details was swallowed")
	}
}
