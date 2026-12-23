package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

type fakeProvider struct {
	syncs  int
	pushes int
	err    error
	res    readmodel.PlaceSyncResult
}

func (f *fakeProvider) Place() gid.Place                      { return gid.PlaceGitHub }
func (f *fakeProvider) Details(context.Context, string) error { return nil }
func (f *fakeProvider) Push(context.Context) (readmodel.PushResult, error) {
	f.pushes++
	return readmodel.PushResult{}, f.err
}
func (f *fakeProvider) PushOnly(context.Context, []int64) (readmodel.SendOnly, error) {
	return readmodel.SendOnly{}, f.err
}
func (f *fakeProvider) Pull(context.Context, readmodel.PullSpec) (readmodel.FetchedPull, error) {
	return readmodel.FetchedPull{}, ghmodel.ErrPullNotFound
}
func (f *fakeProvider) Sync(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	f.syncs++
	r := f.res
	r.Place = "github"
	if f.err != nil {
		r.Error = "failed: " + f.err.Error()
	}
	return readmodel.SyncResult{Providers: []readmodel.PlaceSyncResult{r}}, f.err
}

// customPort is an Asana port that finds custom IDs (counting the asks).
type customPort struct {
	fakePort
	ids  map[string]string
	err  error
	asks []string
}

func (c *customPort) TaskByCustomID(_ context.Context, id string) (string, error) {
	c.asks = append(c.asks, id)
	if c.err != nil {
		return "", c.err
	}
	if g, ok := c.ids[id]; ok {
		return g, nil
	}
	return "", readmodel.ErrNotFound
}

type fakeLinkStore struct {
	open   []readmodel.PullRefs
	cached map[string]bool
	known  map[string]string
	set    map[string][]string
	opened map[string]bool
	asked  map[string]string
	desks  map[string]string // DeskRefTargets' answers
}

func newLinkStore(open ...readmodel.PullRefs) *fakeLinkStore {
	return &fakeLinkStore{open: open, cached: map[string]bool{}, known: map[string]string{},
		set: map[string][]string{}, opened: map[string]bool{}, asked: map[string]string{}}
}

func (s *fakeLinkStore) GitHubOpenRefs(context.Context) ([]readmodel.PullRefs, error) {
	return s.open, nil
}
func (s *fakeLinkStore) CachedTasks(_ context.Context, gids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, g := range gids {
		out[g] = s.cached[g]
	}
	return out, nil
}
func (s *fakeLinkStore) CustomIDTaskGID(_ context.Context, id string) (string, error) {
	return s.known[id], nil
}
func (s *fakeLinkStore) DeskRefTargets(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if to, ok := s.desks[id]; ok {
			out[id] = to
		}
	}
	return out, nil
}
func (s *fakeLinkStore) SetGitHubRefs(_ context.Context, id, _ string, tasks []string, open bool, askedAt string, _ time.Time) error {
	s.set[id], s.opened[id] = tasks, open
	if askedAt != "" {
		s.asked[id] = askedAt
		for i := range s.open { // as the store keeps it
			if s.open[i].ID == id {
				s.open[i].RefsAskedAt = askedAt
			}
		}
	}
	return nil
}

// GitHub is not in use: the result is Asana's as before, without providers.
func TestRemoteWithoutGitHub(t *testing.T) {
	p := &fakePort{}
	r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) { return p, nil },
		GitHub: func(context.Context) (Provider, error) { return nil, ErrProviderNotSetUp }, Links: &PullLinks{St: newLinkStore()}})
	res, err := r.Sync(context.Background(), readmodel.SyncOptions{})
	if err != nil || res.Tasks != 3 || res.Providers != nil {
		t.Errorf("res %+v, %v", res, err)
	}
	if r.Online(gid.PlaceGitHub) {
		t.Error("online without GitHub")
	}
}

// GitHub's failure is in providers; Asana's result and error stay as they are.
func TestRemoteGitHubFailureLeavesAsana(t *testing.T) {
	p := &fakePort{}
	gh := &fakeProvider{err: errors.New("500")}
	connects := 0
	r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) { return p, nil },
		GitHub: func(context.Context) (Provider, error) { connects++; return gh, nil }})
	res, err := r.Sync(context.Background(), readmodel.SyncOptions{})
	if err != nil || res.Tasks != 3 || len(res.Providers) != 1 || !strings.Contains(res.Providers[0].Error, "500") {
		t.Fatalf("res %+v, %v", res, err)
	}
	if res.Providers[0].Warnings == nil {
		t.Error("warnings is null in JSON")
	}
	// A token refused forgets the connection: the next sync connects again.
	gh.err = readmodel.ErrTokenRefused
	r.Sync(context.Background(), readmodel.SyncOptions{})
	r.Sync(context.Background(), readmodel.SyncOptions{})
	if connects != 2 {
		t.Errorf("connects = %d", connects)
	}
	// Asana failing does not stop GitHub.
	p.setErr(errors.New("offline"))
	gh.err = nil
	res, err = r.Sync(context.Background(), readmodel.SyncOptions{})
	if err == nil || len(res.Providers) != 1 || res.Providers[0].Error != "" {
		t.Errorf("Asana offline: %+v, %v", res, err)
	}
	if !r.Online(gid.PlaceGitHub) {
		t.Error("not online after a sync")
	}
	if pl, help := r.LoginHelp(placeErr(gid.PlaceGitHub, readmodel.ErrTokenRefused)); pl != gid.PlaceGitHub || help == "" {
		t.Errorf("login help = %v %q", pl, help)
	}
}

// A connection that fails is an error in providers, not Asana's.
func TestRemoteGitHubConnectFails(t *testing.T) {
	r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) { return &fakePort{}, nil },
		GitHub: func(context.Context) (Provider, error) { return nil, errors.New("keychain locked") }})
	res, err := r.Sync(context.Background(), readmodel.SyncOptions{})
	if err != nil || len(res.Providers) != 1 || !strings.Contains(res.Providers[0].Error, "keychain locked") {
		t.Errorf("res %+v, %v", res, err)
	}
}

// Resolving: gids only in the cache, custom IDs asked at most 20 a sync, candidates never.
func TestResolve(t *testing.T) {
	var refs []readmodel.PullRef
	for i := range 50 {
		refs = append(refs, readmodel.PullRef{CustomID: "ENG-" + string(rune('A'+i%26)) + string(rune('A'+i/26))})
	}
	st := newLinkStore(
		readmodel.PullRefs{ID: "gh:PR_1", UpdatedAt: "u1", Refs: []readmodel.PullRef{{TaskGID: "111"}, {TaskGID: "1700000000"}}},
		readmodel.PullRefs{ID: "gh:PR_2", UpdatedAt: "u2", Refs: []readmodel.PullRef{{CustomID: "eng-42", Candidate: true}, {CustomID: "OPS-1", Candidate: true}}},
		readmodel.PullRefs{ID: "gh:PR_3", UpdatedAt: "u3", Refs: refs},
	)
	st.cached["111"] = true
	st.known["ENG-42"] = "222"
	asana := &customPort{ids: map[string]string{"ENG-AA": "333"}}
	links, err := PullLinks{St: st}.Resolve(context.Background(), asana)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.set["gh:PR_1"], []string{"111"}) || !st.opened["gh:PR_1"] {
		t.Errorf("PR_1: %v open %v", st.set["gh:PR_1"], st.opened["gh:PR_1"])
	}
	if !slices.Equal(st.set["gh:PR_2"], []string{"222"}) {
		t.Errorf("PR_2: %v", st.set["gh:PR_2"])
	}
	if len(asana.asks) != MaxCustomIDAsks || slices.Contains(asana.asks, "eng-42") {
		t.Errorf("asked %d: %v", len(asana.asks), asana.asks)
	}
	if !slices.Equal(st.set["gh:PR_3"], []string{"333"}) || !st.opened["gh:PR_3"] || st.asked["gh:PR_3"] != "u3#20" {
		t.Errorf("PR_3: %v open %v asked %q", st.set["gh:PR_3"], st.opened["gh:PR_3"], st.asked["gh:PR_3"])
	}
	if links != 3 {
		t.Errorf("links = %d", links)
	}
	// The next syncs go on with the next 20, then the last 10; then nothing is asked.
	st.known["ENG-AA"] = "333" // found, as TaskByCustomID remembers it
	for _, want := range []int{20, 10, 0} {
		asana.asks = nil
		PullLinks{St: st}.Resolve(context.Background(), asana)
		if len(asana.asks) != want || slices.Contains(asana.asks, "ENG-AA") {
			t.Fatalf("asked %d (want %d): %v", len(asana.asks), want, asana.asks)
		}
	}
	if st.asked["gh:PR_3"] != "u3" || st.opened["gh:PR_3"] || !slices.Equal(st.set["gh:PR_3"], []string{"333"}) {
		t.Errorf("PR_3 at the end: asked %q open %v links %v", st.asked["gh:PR_3"], st.opened["gh:PR_3"], st.set["gh:PR_3"])
	}
}

// Desk tasks (Issue #263, design 3.2): on the desk, itself; sent to Asana, the Asana task
// once cached (else tried again); sent to GitHub or not on the desk, never (not tried again).
func TestResolveDesk(t *testing.T) {
	const onDesk, sent, sentUncached, gone = "desk:0000000000000001", "desk:0000000000000002", "desk:0000000000000003", "desk:0000000000000004"
	st := newLinkStore(
		readmodel.PullRefs{ID: "gh:PR_1", UpdatedAt: "u1", Refs: []readmodel.PullRef{{DeskID: onDesk}, {DeskID: sent}, {DeskID: gone}}},
		readmodel.PullRefs{ID: "gh:PR_2", UpdatedAt: "u2", Refs: []readmodel.PullRef{{DeskID: sentUncached}}},
	)
	st.desks = map[string]string{onDesk: onDesk, sent: "777", sentUncached: "888"}
	st.cached["777"] = true
	links, err := PullLinks{St: st}.Resolve(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.set["gh:PR_1"], []string{onDesk, "777"}) || st.opened["gh:PR_1"] {
		t.Errorf("PR_1: %v open %v", st.set["gh:PR_1"], st.opened["gh:PR_1"])
	}
	if len(st.set["gh:PR_2"]) != 0 || !st.opened["gh:PR_2"] {
		t.Errorf("PR_2: %v open %v", st.set["gh:PR_2"], st.opened["gh:PR_2"])
	}
	if links != 2 {
		t.Errorf("links = %d", links)
	}
}

// Asana offline: the cache resolves what it can, the rest is tried again; a pull request
// asked already (the same updated_at) is not asked again.
func TestResolveOffline(t *testing.T) {
	st := newLinkStore(readmodel.PullRefs{ID: "gh:PR_1", UpdatedAt: "u1", Refs: []readmodel.PullRef{{CustomID: "ENG-1"}, {CustomID: "ENG-2"}}})
	st.known["ENG-1"] = "111"
	asana := &customPort{err: errors.New("dial tcp: offline")}
	if _, err := (PullLinks{St: st}).Resolve(context.Background(), asana); err == nil {
		t.Error("no warning")
	}
	if !slices.Equal(st.set["gh:PR_1"], []string{"111"}) || !st.opened["gh:PR_1"] || len(asana.asks) != 1 {
		t.Errorf("offline: %v open %v asks %v", st.set["gh:PR_1"], st.opened["gh:PR_1"], asana.asks)
	}
	// Online: ENG-2 is found, the pull request is resolved and marked asked.
	asana = &customPort{ids: map[string]string{"ENG-1": "111", "ENG-2": "222"}}
	PullLinks{St: st}.Resolve(context.Background(), asana)
	if !slices.Equal(st.set["gh:PR_1"], []string{"111", "222"}) || st.opened["gh:PR_1"] || st.asked["gh:PR_1"] != "u1" {
		t.Errorf("online: %v open %v asked %q", st.set["gh:PR_1"], st.opened["gh:PR_1"], st.asked["gh:PR_1"])
	}
	// An ID Asana does not know, asked at this updated_at: not asked again.
	st.open[0].RefsAskedAt = "u1"
	st.open[0].Refs = []readmodel.PullRef{{CustomID: "NOPE-1"}}
	asana = &customPort{}
	PullLinks{St: st}.Resolve(context.Background(), asana)
	if len(asana.asks) != 0 || st.opened["gh:PR_1"] {
		t.Errorf("asked again: %v", asana.asks)
	}
	// An Asana API error (an answer) is about that ID only.
	st.open[0].RefsAskedAt = ""
	st.open[0].Refs = []readmodel.PullRef{{CustomID: "A-1"}, {CustomID: "A-2"}}
	asana = &customPort{err: &model.Error{Status: 500}}
	PullLinks{St: st}.Resolve(context.Background(), asana)
	if len(asana.asks) != 2 {
		t.Errorf("an API error stopped the asks: %v", asana.asks)
	}
}
