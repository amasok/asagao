package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// countingProvider is GitHub's provider that counts the details asked of it.
type countingProvider struct {
	calls atomic.Int32
	err   error
	mu    sync.Mutex
	ids   map[string]int
}

func (p *countingProvider) asked(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ids[id]
}

func (p *countingProvider) Place() gid.Place { return gid.PlaceGitHub }
func (p *countingProvider) Push(context.Context) (readmodel.PushResult, error) {
	return readmodel.PushResult{}, nil
}
func (p *countingProvider) PushOnly(context.Context, []int64) (readmodel.SendOnly, error) {
	return readmodel.SendOnly{}, nil
}
func (p *countingProvider) Sync(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	return readmodel.SyncResult{}, nil
}
func (p *countingProvider) Details(_ context.Context, id string) error {
	p.calls.Add(1)
	p.mu.Lock()
	if p.ids == nil {
		p.ids = map[string]int{}
	}
	p.ids[id]++
	p.mu.Unlock()
	return p.err
}
func (p *countingProvider) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	return readmodel.FetchedPull{}, errors.New("not used")
}

// ghAttackHarness is newGitHubHarness with a Remote whose GitHub is p, a clock now can move
// and the user's key bindings.
func ghAttackHarness(t *testing.T, p *countingProvider, now *time.Time, keys map[string][]string) (*harness, *store.Store, int64) {
	t.Helper()
	st, gen := githubSeed(t)
	return ghAttackHarnessOn(t, st, gen, p, now, keys), st, gen
}

func ghAttackHarnessOn(t *testing.T, st *store.Store, gen int64, p *countingProvider, now *time.Time, keys map[string][]string) *harness {
	t.Helper()
	remote := app.NewRemote(app.RemoteConfig{
		Connect: func(context.Context) (app.AsanaPort, error) { return nil, errors.New("asana is not used") },
		GitHub:  func(context.Context) (app.Provider, error) { return p, nil },
	})
	d := onStore(st, Deps{Now: func() time.Time { return *now }, Remote: remote, KeyBindings: keys})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(200, 50))
	h.run(m.Init())
	return h
}

// Opening an item whose details are old asks GitHub once; the answer (failed or not) does
// not make it ask again, however often the detail is reloaded, until 5 minutes have passed.
func TestGitHubDetailRefetchedOnce(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{}
	h, _, _ := ghAttackHarness(t, p, &now, nil)
	h.openGitHubProject("amasok/1")
	h.key("enter")
	if n := p.calls.Load(); n != 1 {
		t.Fatalf("details asked %d times on opening, want 1", n)
	}
	// reloads (the fake writes nothing, so the details stay old)
	for range 5 {
		h.run(h.m.loadDetail("gh:PVTI_1"))
	}
	// opened again (esc, then away and back) within 5 minutes: not asked again
	h.key("esc")
	h.key("enter")
	if n := p.calls.Load(); n != 1 {
		t.Errorf("asked %d times within 5 minutes, want 1", n)
	}
	h.key("esc")
	h.key("j", "k")
	if h.m.detail.task == nil || h.m.detail.task.GID != "gh:PVTI_1" {
		t.Fatalf("not back on the item: %v", h.m.detail.task)
	}
	if n := p.asked("gh:PVTI_1"); n != 1 {
		t.Errorf("PVTI_1 asked %d times after j and k within 5 minutes, want 1", n)
	}
	now = now.Add(app.GitHubItemDetailsAge + time.Second)
	h.key("enter") // opened again after 5 minutes
	if n := p.asked("gh:PVTI_1"); n != 2 {
		t.Errorf("PVTI_1 asked %d times after 5 minutes, want 2", n)
	}
}

// Moving the cursor down the list is not opening each item: the detail pane's preview of
// an item passed in a moment does not ask GitHub (the Asana path waits, detailDebounceMsg).
func TestGitHubDetailNotFetchedWhileScrolling(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{}
	h, _, _ := ghAttackHarness(t, p, &now, nil)
	h.openGitHubProject("amasok/1")
	before := p.calls.Load()
	h.key("j", "j", "j", "j")
	if n := p.calls.Load() - before; n > 1 {
		t.Errorf("scrolling past 4 items asked GitHub %d times, want at most 1 (the one the cursor stopped on)", n)
	}
}

// Fresh details are not asked for again.
func TestGitHubDetailFreshNotRefetched(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{}
	h, st, gen := ghAttackHarness(t, p, &now, nil)
	if err := st.SaveGitHubItemDetails(context.Background(), gen, "PVTI_1", ghmodel.ItemDetails{Body: "b"}, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.openGitHubProject("amasok/1")
	h.key("enter")
	if n := p.calls.Load(); n != 0 {
		t.Errorf("fresh details asked %d times", n)
	}
}

// A failed fetch says so at the right of the heading and does not loop.
func TestGitHubDetailFetchFailureDoesNotLoop(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{err: errors.New("boom\x1b]52;c;aGk=\x07\x1b[2J")}
	h, _, _ := ghAttackHarness(t, p, &now, nil)
	h.openGitHubProject("amasok/1")
	h.key("enter")
	if n := p.calls.Load(); n != 1 {
		t.Fatalf("asked %d times, want 1", n)
	}
	s := ansiStripOnly(h.m.renderDetail(200))
	if !strings.Contains(s, "GitHub につながりません") {
		t.Errorf("the failure is not said:\n%s", s)
	}
	for range 5 {
		h.run(h.m.loadDetail("gh:PVTI_1"))
		h.key("j")
	}
	if n := p.calls.Load(); n != 1 {
		t.Errorf("kept asking after a failure: %d", n)
	}
	assertNoControl(t, "failed detail screen", h.m.render())
	assertNoControl(t, "failed detail status", h.m.status)
}

// A GitHub item found by the search, mixed with Asana's tasks, is not changed by the marks
// and the bulk keys; nothing of GitHub reaches the outbox or the desk.
func TestGitHubItemsInMixedSearchAreNotWritten(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{}
	h, st, _ := ghAttackHarness(t, p, &now, nil)
	ctx := context.Background()
	rev, _ := h.m.deps.App.Query().DeskRev(ctx)
	h.key("/")
	h.typeText("を")
	h.key("enter")
	var ghIDs, asanaIDs []string
	for _, id := range h.visibleGIDs() {
		if app.OnGitHub(id) {
			ghIDs = append(ghIDs, id)
		} else {
			asanaIDs = append(asanaIDs, id)
		}
	}
	if len(ghIDs) == 0 || len(asanaIDs) == 0 {
		t.Fatalf("the search is not mixed: %v", h.visibleGIDs())
	}
	check := func(where string) {
		t.Helper()
		ops, err := st.ListOps(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range ops {
			if strings.Contains(fmt.Sprintf("%+v", op), "gh:") {
				t.Errorf("%s: an outbox op mentions GitHub: %+v", where, op)
			}
		}
		if now, _ := h.m.deps.App.Query().DeskRev(ctx); now != rev {
			t.Errorf("%s: the desk changed", where)
		}
		for g := range h.m.list.marked {
			if app.OnGitHub(g) {
				t.Errorf("%s: %s is marked", where, g)
			}
		}
	}
	for _, id := range ghIDs {
		h.m.list.cursor = h.rowOf(id)
		for _, k := range []string{"V", "x", "@", "m", "e", "C"} {
			h.key(k)
			if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.bulkAsk != nil {
				t.Errorf("%s: %q opened an input", id, k)
				h.key("esc")
			}
		}
		h.key("s", "1")
		h.key("q")
		check("mark and write " + id)
	}
	// mark-all and mark-group over the mixed list: only Asana's tasks get marked, and the
	// bulk change that follows names only them.
	h.m.list.cursor = h.rowOf(ghIDs[0])
	h.key("*")
	h.send(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	check("mark all")
	h.key("x")
	if h.m.bulkAsk != nil {
		for _, tk := range h.m.bulkAsk.tasks {
			if app.OnGitHub(tk.GID) {
				t.Errorf("the bulk change names %s", tk.GID)
			}
		}
		h.key("y")
	}
	check("bulk over marks")
	// marks forced onto GitHub's items (as a stale mark would be)
	h.m.list.marked = map[string]bool{}
	for _, id := range ghIDs {
		h.m.list.marked[id] = true
	}
	for _, k := range []string{"x", "@", "m"} {
		h.key(k)
		h.key("y")
		h.key("esc")
	}
	h.key("s", "1", "enter")
	h.key("esc", "esc")
	check("forced marks")
}

func (h *harness) rowOf(id string) int {
	for i, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == id {
			return i
		}
	}
	h.t.Fatalf("no row of %s", id)
	return 0
}

// A key the user rebound to a task's action is still refused on a GitHub item.
func TestGitHubReboundKeysAreRefused(t *testing.T) {
	t.Parallel()
	now := testNow
	p := &countingProvider{}
	keys := map[string][]string{"complete": {"Z"}, "assignee": {"Y"}, "mark": {"W"}, "browser": {"B"}}
	h, st, _ := ghAttackHarness(t, p, &now, keys)
	h.openGitHubProject("amasok/1")
	for _, k := range []string{"Z", "Y", "W"} {
		h.m.status = ""
		h.key(k)
		if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.bulkAsk != nil {
			t.Errorf("rebound %q opened an input", k)
			h.key("esc")
		}
		if h.m.status != tGitHubReadOnly.In(h.m.lang) {
			t.Errorf("rebound %q said %q", k, h.m.status)
		}
	}
	h.key("v", "2") // (the board)
	if h.m.mode != viewBoard {
		t.Fatalf("not on the board:\n%s", h.screen())
	}
	h.key("m", "m", "enter", "Z", "Y", "enter")
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("outbox = %v", ops)
	}
}

// Hostile strings of GitHub reach no screen raw.
var ghHostile = []string{
	"\x1b[2J", "\x1b]52;c;aGk=\x07", "\a", "\u009b31m", "\u009d52;c;aGk=\u009c", "‮evil⁩", "\x1b_Gi=1;AAAA\x1b\\", "\r",
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// ansiStripOnly removes the styling the app itself draws (SGR), nothing else.
func ansiStripOnly(s string) string { return sgr.ReplaceAllString(s, "") }

func assertNoControl(t *testing.T, where, s string) {
	t.Helper()
	s = ansiStripOnly(s)
	for _, r := range s {
		switch {
		case r == '\n':
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
			t.Errorf("%s: control %U drawn in %q", where, r, s)
			return
		}
	}
}

func hostileSeed(t *testing.T, bad string) (*store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	st := fixtureStore(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status" + bad, Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "Todo" + bad, Color: "GREEN"}, {ID: "O_D", Name: "Done", Color: "RED"}}}
	iter := ghmodel.ProjectField{ID: "F_I", Name: "Iter" + bad, Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{
		{ID: "IT_1", Title: "It1" + bad, Start: "2026-11-01", Days: 14}}}
	text := ghmodel.ProjectField{ID: "F_X", Name: "Note" + bad, Type: ghmodel.FieldText}
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "proj" + bad, UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, iter, text}}
	items := []ghmodel.ProjectItem{{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asa" + bad, Number: 1,
		Title: "title" + bad, State: "open", Author: "au" + bad, Assignees: []string{"as" + bad, "b" + bad, "c" + bad},
		Labels: []ghmodel.Label{{Name: "lab" + bad}, {Name: "lab2" + bad}},
		Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_I": {Iteration: "IT_1"}, "F_X": {Text: "val" + bad}}, UpdatedAt: testNow}}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true}
	for i, it := range items {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
	}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHubItemDetails(ctx, gen, "PVTI_1", ghmodel.ItemDetails{Body: "body" + bad + "\nline2" + bad,
		Comments:    []ghmodel.Comment{{Author: "cm" + bad, Body: "c" + bad, CreatedAt: testNow}},
		LinkedPulls: []ghmodel.LinkedPull{{ID: "PR_9", Repo: "o/r" + bad, Number: 3, Title: "lp" + bad, State: "open"}}}, testNow); err != nil {
		t.Fatal(err)
	}
	return st, gen
}

func TestGitHubHostileStringsNeverReachTheScreen(t *testing.T) {
	t.Parallel()
	for i, bad := range ghHostile {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			st, gen := hostileSeed(t, bad)
			now := testNow
			h := ghAttackHarnessOn(t, st, gen, &countingProvider{}, &now, nil)
			shot := func(where string) {
				assertNoControl(t, where, h.m.render())
				assertNoControl(t, where+" status", h.m.status)
			}
			shot("sidebar")
			h.openGitHubProject("amasok/1")
			shot("list")
			if s := h.screen(); !strings.Contains(s, "title") || !strings.Contains(s, "lab") {
				t.Fatalf("the item is not drawn:\n%s", s)
			}
			h.key("v", "g")
			shot("group picker")
			assertNoControl(t, "group picker labels", strings.Join(h.pickerLabels(), "\n"))
			for range 3 { // each way of grouping
				h.key("enter")
				shot("list grouped")
				h.key("v", "v")
				shot("board")
				h.key("v", "v")
				h.key("v", "g")
				h.key("j")
			}
			h.key("esc")
			h.key("enter")
			shot("detail")
			assertNoControl(t, "detail", h.m.renderDetail(80))
			assertNoControl(t, "footer", h.m.renderFooter())
			for _, k := range []string{"x", "e", "V"} {
				h.key(k)
				shot("refusal " + k)
			}
		})
	}
}

// Narrow screens do not break the hostile strings through.
func TestGitHubHostileNarrow(t *testing.T) {
	t.Parallel()
	st, gen := hostileSeed(t, strings.Join(ghHostile, ""))
	now := testNow
	h := ghAttackHarnessOn(t, st, gen, &countingProvider{}, &now, nil)
	h.send(windowSize(40, 15))
	h.openGitHubProject("amasok/1")
	assertNoControl(t, "list", h.m.render())
	h.key("v", "v")
	assertNoControl(t, "board", h.m.render())
	h.key("enter")
	assertNoControl(t, "detail", h.m.render())
}

// Without a Project in the settings the sidebar has nothing of GitHub, and the keys work.
func TestNoGitHubSettingsKeepsKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.key("x")
	if h.m.status == tGitHubReadOnly.In(h.m.lang) {
		t.Errorf("x refused as GitHub's on an Asana task")
	}
	h.key("V")
	if len(h.m.list.marked) != 1 {
		t.Errorf("V does not mark an Asana task: %v", h.m.list.marked)
	}
}

// With Projects in the settings but GitHub not in use (no login), nothing of GitHub is listed.
func TestGitHubProjectsWithoutLoginAreNotListed(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil))
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(160, 40))
	h.run(m.Init())
	for _, s := range m.scopes {
		if s.gh != nil {
			t.Fatalf("a GitHub scope without a login: %+v", s)
		}
	}
	if strings.Contains(h.screen(), markGitHub) {
		t.Errorf("GitHub is drawn without a login:\n%s", h.screen())
	}
}
