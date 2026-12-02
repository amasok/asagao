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

func (f *fakeClient) Projects(ctx context.Context, specs []string) (ghmodel.ProjectsAnswer, error) {
	if err := f.next("projects " + strings.Join(specs, ",")); err != nil {
		return ghmodel.ProjectsAnswer{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := ghmodel.ProjectsAnswer{Missing: map[string]string{}, Viewer: f.viewer, Rate: f.rate}
	for _, s := range specs {
		if p, ok := f.projects[s]; ok {
			out.Projects = append(out.Projects, p)
		} else if why := f.projMissing[s]; why != "" {
			out.Missing[s] = why
		} else {
			out.Missing[s] = ghmodel.MissingNotFound
		}
	}
	return out, nil
}

func (f *fakeClient) ProjectItems(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error) {
	if err := f.next(fmt.Sprintf("items %s %s %d", id, after, first)); err != nil {
		return ghmodel.ItemPage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.itemFail[first]; err != nil {
		return ghmodel.ItemPage{}, err
	}
	all := f.items[id]
	start := 0
	if after != "" {
		fmt.Sscanf(after, "%d", &start)
	}
	end := min(start+first, len(all))
	p := ghmodel.ItemPage{Items: slices.Clone(all[start:end]), Viewer: f.viewer, Rate: f.rate}
	if end < len(all) {
		p.HasNext, p.EndCursor = true, fmt.Sprint(end)
	}
	return p, nil
}

func (f *fakeClient) ProjectItemDetails(ctx context.Context, id string) (ghmodel.ItemDetailsAnswer, error) {
	if err := f.next("item " + id); err != nil {
		return ghmodel.ItemDetailsAnswer{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.details[id]
	if !ok {
		return ghmodel.ItemDetailsAnswer{Viewer: f.viewer, Rate: f.rate}, ghmodel.ErrItemNotFound
	}
	return ghmodel.ItemDetailsAnswer{Details: d, Viewer: f.viewer, Rate: f.rate}, nil
}

// project is a project amasok/1 (PVT_1) with a Status field (Todo, Done) and n items.
func (f *fakeClient) project(spec, id string, n int, updated time.Time) {
	f.projects[spec] = ghmodel.Project{Spec: spec, ID: id, Owner: strings.Split(spec, "/")[0], OwnerKind: ghmodel.OwnerUser,
		Number: 1, Title: "p " + spec, UpdatedAt: updated, Fields: []ghmodel.ProjectField{{ID: "F_status", Name: "Status",
			Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{{ID: "o_todo", Name: "Todo"}, {ID: "o_done", Name: "Done"}}}}}
	var items []ghmodel.ProjectItem
	for i := range n {
		items = append(items, item(fmt.Sprintf("PVTI_%s_%d", id, i)))
	}
	f.items[id] = items
}

func item(id string) ghmodel.ProjectItem {
	return ghmodel.ProjectItem{ID: id, Type: ghmodel.ItemIssue, ContentID: "I_" + id, Repo: "amasok/asagao", Number: 1,
		Title: "t " + id, State: "open", Values: map[string]ghmodel.FieldValue{"F_status": {Option: "o_todo"}}}
}

func itemIDs(t *testing.T, st *store.Store, spec string) []string {
	t.Helper()
	ids, err := st.GitHubProjectItemIDs(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func asked(f *fakeClient, prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, q := range f.queries {
		if strings.HasPrefix(q, prefix) {
			out = append(out, q)
		}
	}
	return out
}

func syncAt(t *testing.T, p *Provider, now *time.Time, at time.Time, interactive bool) readmodel.PlaceSyncResult {
	t.Helper()
	*now = at
	res, err := p.Sync(context.Background(), readmodel.SyncOptions{Interactive: interactive})
	if err != nil {
		t.Fatalf("sync: %v (%+v)", err, res)
	}
	return res.Providers[0]
}

// Without projects in the settings, no Projects query is sent and nothing is said of them.
func TestNoProjectsAsksNothing(t *testing.T) {
	st := openStore(t)
	f := newFake()
	p := provider(f, st, Config{})
	res := syncOnce(t, p)
	if q := asked(f, "projects"); len(q) != 0 || res.Projects != 0 || res.Items != 0 {
		t.Errorf("asked %v, result %+v", q, res)
	}
}

// A round fetches every page, in order; a project unchanged is not fetched again before
// ItemsRefresh, then is; an item gone from the project goes when a round ends.
func TestProjectRound(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	now := t0
	p := provider(f, st, Config{Projects: []string{"Amasok/01"}, Now: func() time.Time { return now }})

	res := syncAt(t, p, &now, t0, false)
	ids := itemIDs(t, st, "amasok/1")
	if len(ids) != 250 || ids[0] != "gh:PVTI_PVT_1_0" || ids[249] != "gh:PVTI_PVT_1_249" || res.Projects != 1 || res.Items != 250 {
		t.Fatalf("%d items (%v…), result %+v", len(ids), ids[:min(3, len(ids))], res)
	}
	if q := asked(f, "items"); len(q) != 3 {
		t.Errorf("pages asked: %v", q)
	}

	// Five minutes on, unchanged: the definition is asked, no item.
	syncAt(t, p, &now, t0.Add(5*time.Minute), false)
	if q := asked(f, "items"); len(q) != 3 {
		t.Errorf("an unchanged project fetched again: %v", q)
	}
	// The user asks: a round again.
	syncAt(t, p, &now, t0.Add(6*time.Minute), true)
	if q := asked(f, "items"); len(q) != 6 {
		t.Errorf("an interactive sync did not fetch the items: %v", q)
	}

	// An item removed; past ItemsRefresh, the round removes it.
	f.mu.Lock()
	f.items["PVT_1"] = f.items["PVT_1"][1:]
	f.mu.Unlock()
	syncAt(t, p, &now, t0.Add(6*time.Minute+ItemsRefresh), false)
	ids = itemIDs(t, st, "amasok/1")
	if len(ids) != 249 || ids[0] != "gh:PVTI_PVT_1_1" {
		t.Errorf("after the item went: %d items, first %v", len(ids), ids[:1])
	}
}

// A project changed on GitHub is fetched again at the next sync.
func TestProjectChangedIsFetched(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 3, t0)
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	f.mu.Lock()
	pr := f.projects["amasok/1"]
	pr.UpdatedAt = t0.Add(2 * time.Minute)
	f.projects["amasok/1"] = pr
	f.mu.Unlock()
	syncAt(t, p, &now, t0.Add(3*time.Minute), false)
	if q := asked(f, "items"); len(q) != 2 {
		t.Errorf("a changed project not fetched again: %v", q)
	}
}

// A page failing keeps the pages before it and the items of the round before, saves the
// pull requests, and the next sync (even one the user asked for) goes on from there; when
// the round ends, the items it did not see go.
func TestProjectRoundResumes(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 3, t0)
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Repos: []string{"o/r"}, Now: func() time.Time { return now }})
	f.repos["o/r"] = nil
	syncAt(t, p, &now, t0, false)
	if n := len(itemIDs(t, st, "amasok/1")); n != 3 {
		t.Fatalf("%d items", n)
	}

	// The project now has 250 others; its second page fails (an error a smaller page does
	// not help).
	f.project("amasok/1", "PVT_1", 0, t0.Add(time.Minute))
	var many []ghmodel.ProjectItem
	for i := range 250 {
		many = append(many, item(fmt.Sprintf("PVTI_new_%d", i)))
	}
	f.mu.Lock()
	f.items["PVT_1"] = many
	f.mu.Unlock()
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0.Add(time.Minute), taskRef)}
	boom := errors.New("HTTP 500")
	before := f.requests
	// requests: projects def, page 1 (100) — then page 2 fails at every size.
	f.mu.Lock()
	f.fail[before+1+1+2] = boom // the repository, the definitions, page 1, then page 2
	f.mu.Unlock()
	res := syncAt(t, p, &now, t0.Add(2*time.Minute), false)
	ids := itemIDs(t, st, "amasok/1")
	if len(ids) != 103 || !slices.Contains(ids, "gh:PVTI_PVT_1_0") || !slices.Contains(ids, "gh:PVTI_new_99") {
		t.Fatalf("after a failed page: %d items; result %+v", len(ids), res)
	}
	if len(pullsKept(t, st)) != 1 {
		t.Errorf("the pull request was not saved: %v", pullsKept(t, st))
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "amasok/1") {
		t.Errorf("no warning: %v", res.Warnings)
	}
	states, _ := st.GitHubProjectsState(ctx)
	if s := states["amasok/1"]; s.Cursor != "100" || s.Seen != 100 {
		t.Errorf("state %+v", s)
	}

	// The next sync, asked by the user, goes on from the cursor.
	syncAt(t, p, &now, t0.Add(3*time.Minute), true)
	if q := asked(f, "items"); !strings.HasPrefix(q[len(q)-2], "items PVT_1 100 ") {
		t.Errorf("not on from the cursor: %v", q)
	}
	ids = itemIDs(t, st, "amasok/1")
	if len(ids) != 250 || ids[0] != "gh:PVTI_new_0" || ids[249] != "gh:PVTI_new_249" {
		t.Errorf("after the round: %d items", len(ids))
	}
}

// A heavy page failing (a 502) is asked again smaller.
func TestHeavyPageAskedSmaller(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 120, t0)
	f.itemFail[100] = &fakeTemporary{}
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if n := len(itemIDs(t, st, "amasok/1")); n != 120 {
		t.Errorf("%d items; asked %v", n, asked(f, "items"))
	}
}

type fakeTemporary struct{}

func (*fakeTemporary) Error() string   { return "HTTP 502" }
func (*fakeTemporary) Temporary() bool { return true }

// A token without the scope: every project is missing for it, the advice is given once,
// and the pull requests are saved.
func TestProjectsWithoutScope(t *testing.T) {
	st := openStore(t)
	f := newFake()
	f.projMissing["amasok/1"], f.projMissing["org/2"] = ghmodel.MissingScope, ghmodel.MissingScope
	f.repos["o/r"] = []ghmodel.Pull{pr("PR_1", "o/r", t0, taskRef)}
	p := provider(f, st, Config{Projects: []string{"amasok/1", "org/2"}, Repos: []string{"o/r"}, TokenFromGH: true})
	res := syncOnce(t, p)
	if res.Error != "" || len(pullsKept(t, st)) != 1 {
		t.Fatalf("result %+v", res)
	}
	w := strings.Join(res.Warnings, "\n")
	if strings.Count(w, "Projects を読む権限がありません") != 1 || !strings.Contains(w, "gh auth refresh -s read:project") {
		t.Errorf("warnings %v", res.Warnings)
	}
}

// A project removed from the settings goes with its items at the next sync; one GitHub
// stops showing keeps its items.
func TestProjectRemovedFromSettings(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 2, t0)
	f.project("org/2", "PVT_2", 2, t0)
	specs := []string{"amasok/1", "org/2"}
	now := t0
	p := provider(f, st, Config{LoadProjects: func() ([]string, error) { return specs, nil }, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if len(itemIDs(t, st, "org/2")) != 2 {
		t.Fatal("org/2 not fetched")
	}
	specs = []string{"amasok/1"}
	f.mu.Lock()
	delete(f.projects, "amasok/1")
	f.mu.Unlock()
	syncAt(t, p, &now, t0.Add(2*time.Minute), false)
	states, _ := st.GitHubProjectsState(ctx)
	if _, ok := states["org/2"]; ok || len(itemIDs(t, st, "org/2")) != 0 {
		t.Errorf("org/2 kept: %+v", states)
	}
	if len(itemIDs(t, st, "amasok/1")) != 2 {
		t.Errorf("a project GitHub stopped showing lost its items")
	}
	// A settings file failing to load keeps the projects the provider had.
	specs = nil
	p.cfg.LoadProjects = func() ([]string, error) { return nil, errors.New("bad toml") }
	syncAt(t, p, &now, t0.Add(4*time.Minute), false)
	if states, _ := st.GitHubProjectsState(ctx); len(states) != 1 {
		t.Errorf("projects after a bad settings file: %+v", states)
	}
}

// With projects to sync, the pull requests use at most 60 requests: the projects get the
// rest; the projects take turns for them.
func TestProjectsKeepTheirRequests(t *testing.T) {
	st := openStore(t)
	f := newFake()
	var repos []string
	for i := range 30 {
		repo := fmt.Sprintf("o/r%d", i)
		repos = append(repos, repo)
		var ps []ghmodel.Pull
		for j := range 500 {
			ps = append(ps, pr(fmt.Sprintf("PR_%d_%d", i, j), repo, t0.Add(-time.Duration(j)*time.Minute), ""))
		}
		f.repos[repo] = ps
	}
	f.project("amasok/1", "PVT_1", 5000, t0)
	f.project("org/2", "PVT_2", 5000, t0)
	now := t0
	p := provider(f, st, Config{Repos: repos, Projects: []string{"amasok/1", "org/2"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if pulls, items := len(asked(f, "repo")), len(asked(f, "items")); pulls != 60 || items != 39 {
		t.Fatalf("requests: %d of the repositories, %d of the items", pulls, items)
	}
	// The first project was cut at MaxItems after 20 pages; the second's round began.
	if n := len(itemIDs(t, st, "amasok/1")); n != MaxItems {
		t.Errorf("amasok/1: %d items", n)
	}
	if n := len(itemIDs(t, st, "org/2")); n != 1900 {
		t.Errorf("org/2: %d items", n)
	}
}

// The second project's round ends at the next sync though the first one changes every
// time: the project stopped on goes first; the definitions of the projects not got to are
// written anyway.
func TestProjectsTakeTurns(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	var repos []string
	for i := range 30 {
		repo := fmt.Sprintf("o/r%d", i)
		repos = append(repos, repo)
		var ps []ghmodel.Pull
		for j := range 500 {
			ps = append(ps, pr(fmt.Sprintf("PR_%d_%d", i, j), repo, t0.Add(-time.Duration(j)*time.Minute), ""))
		}
		f.repos[repo] = ps
	}
	f.project("amasok/1", "PVT_1", 3000, t0)
	f.project("org/2", "PVT_2", 3000, t0)
	f.project("org/3", "PVT_3", 1, t0)
	f.itemFail[ItemPageSize] = &fakeTemporary{} // every page asked twice, of 50: a round is 80 requests
	now := t0
	p := provider(f, st, Config{Repos: repos, Projects: []string{"amasok/1", "org/2", "org/3"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	states, _ := st.GitHubProjectsState(ctx)
	if s := states["org/3"]; s.ID != "gh:PVT_3" || s.Pass != "" {
		t.Errorf("org/3's definition not written while waiting: %+v", s)
	}
	for i := 1; i <= 6; i++ {
		f.mu.Lock()
		d := f.projects["amasok/1"]
		d.UpdatedAt = t0.Add(time.Duration(i) * time.Minute)
		f.projects["amasok/1"] = d
		f.mu.Unlock()
		syncAt(t, p, &now, t0.Add(time.Duration(i)*2*time.Minute), false)
	}
	states, _ = st.GitHubProjectsState(ctx)
	if states["org/2"].CompleteAt == "" || states["org/3"].CompleteAt == "" {
		t.Errorf("the others' rounds never end: %+v", states)
	}
}

// MaxItems exactly is the whole project; one more is cut, and said so.
func TestMaxItemsBoundary(t *testing.T) {
	for _, n := range []int{MaxItems, MaxItems + 1} {
		st := openStore(t)
		f := newFake()
		f.project("amasok/1", "PVT_1", n, t0)
		now := t0
		p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
		res := syncAt(t, p, &now, t0, false)
		warned := strings.Contains(strings.Join(res.Warnings, "\n"), fmt.Sprintf("先頭の %d だけ", MaxItems))
		if got := len(itemIDs(t, st, "amasok/1")); got != MaxItems || warned != (n > MaxItems) {
			t.Errorf("%d items: kept %d, warned %v (%v)", n, got, warned, res.Warnings)
		}
		states, _ := st.GitHubProjectsState(context.Background())
		if states["amasok/1"].CompleteAt == "" {
			t.Errorf("%d items: the round did not end", n)
		}
	}
}

// --full forgets the rounds only when the user asked (the CLI); a full sync without
// (MCP's sync(full)) goes on from the cursor and keeps the turn.
func TestFullSyncForgetsRoundsOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 250, t0)
	f.project("org/2", "PVT_2", 1, t0)
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1", "org/2"}, Now: func() time.Time { return now }})
	f.mu.Lock()
	f.fail[3] = errors.New("HTTP 500") // the definitions, page 1, then page 2 fails
	f.mu.Unlock()
	syncAt(t, p, &now, t0, false)
	if s := state(t, st)[keyNextProject]; s != "org/2" {
		t.Fatalf("next = %q", s)
	}

	now = t0.Add(time.Minute)
	before := len(asked(f, "items PVT_1"))
	if _, err := p.Sync(ctx, readmodel.SyncOptions{ForceFull: true}); err != nil {
		t.Fatal(err)
	}
	q := asked(f, "items PVT_1")
	if len(q) <= before || !strings.HasPrefix(q[before], "items PVT_1 100 ") {
		t.Errorf("a full sync without the user started the round again: %v", q[before:])
	}
	if n := len(itemIDs(t, st, "amasok/1")); n != 250 {
		t.Errorf("%d items after the round", n)
	}

	// Stop it half-way again, then a full sync by the user starts from the first page.
	f.mu.Lock()
	d := f.projects["amasok/1"]
	d.UpdatedAt = t0.Add(2 * time.Minute)
	f.projects["amasok/1"] = d
	f.fail[f.requests+3] = errors.New("HTTP 500")
	f.mu.Unlock()
	syncAt(t, p, &now, t0.Add(3*time.Minute), false)
	if s, _ := st.GitHubProjectsState(ctx); s["amasok/1"].Cursor == "" {
		t.Fatalf("not stopped half-way: %+v", s["amasok/1"])
	}
	now = t0.Add(4 * time.Minute)
	before = len(asked(f, "items PVT_1"))
	if _, err := p.Sync(ctx, readmodel.SyncOptions{ForceFull: true, Interactive: true}); err != nil {
		t.Fatal(err)
	}
	q = asked(f, "items PVT_1")
	if len(q) <= before || !strings.HasPrefix(q[before], "items PVT_1  ") {
		t.Errorf("the user's full sync did not start from the first page: %v", q[before:])
	}
}

// An item's details are fetched when older than ItemDetailsInterval, to every item of the
// same content.
func TestItemDetails(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	f := newFake()
	f.project("amasok/1", "PVT_1", 1, t0)
	f.details["PVTI_PVT_1_0"] = ghmodel.ItemDetails{Body: "本文", Comments: []ghmodel.Comment{{Author: "bob", Body: "c"}}}
	now := t0
	p := provider(f, st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return now }})
	syncAt(t, p, &now, t0, false)
	if err := p.Details(ctx, "gh:PVTI_PVT_1_0"); err != nil {
		t.Fatal(err)
	}
	kept, at, err := st.GitHubItemDetailsFetchedAt(ctx, "gh:PVTI_PVT_1_0")
	if err != nil || !kept || !at.Equal(t0) {
		t.Fatalf("details at %v (%v, %v)", at, kept, err)
	}
	now = t0.Add(2 * time.Minute)
	if err := p.Details(ctx, "gh:PVTI_PVT_1_0"); err != nil || len(asked(f, "item ")) != 1 {
		t.Errorf("fetched again within %v: %v", ItemDetailsInterval, asked(f, "item "))
	}
	now = t0.Add(ItemDetailsInterval + time.Minute)
	if err := p.Details(ctx, "gh:PVTI_PVT_1_0"); err != nil || len(asked(f, "item ")) != 2 {
		t.Errorf("not fetched again: %v", asked(f, "item "))
	}
	// An item not kept: nothing asked.
	if err := p.Details(ctx, "gh:PVTI_other"); err != nil || len(asked(f, "item ")) != 2 {
		t.Errorf("an item not kept: %v", asked(f, "item "))
	}
}
