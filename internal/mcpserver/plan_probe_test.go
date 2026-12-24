package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	stdsync "sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// planAsana is an Asana whose plan offers goals and portfolios, or not (402).
type planAsana struct {
	mu    stdsync.Mutex
	paid  bool
	calls []string
}

func (f *planAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.URL.Path)
	f.mu.Unlock()
	if !f.paid {
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprint(w, `{"errors":[{"message":"Payment Required"}]}`)
		return
	}
	switch r.URL.Path {
	case "/goals", "/time_periods", "/portfolios":
		fmt.Fprint(w, `{"data":[]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"errors":[{"message":"Not Found"}]}`)
	}
}

func (f *planAsana) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func planServer(t *testing.T, st *store.Store, f *planAsana) *Server {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Server{app: wire.AgentUseCases(st), ProbePlan: true, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		api.MaxRetries = 0
		return &sync.Syncer{API: api, Store: st}, nil
	}, nil)}
}

// listed is the tools s lists, on the real clock (the sync records a 402 at it).
func listed(t *testing.T, s *Server) []string {
	t.Helper()
	ctx := context.Background()
	ct, sst := mcp.NewInMemoryTransports()
	go func() { _ = s.New(ctx).Run(ctx, sst) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

var goalToolNames = []string{"list_goals", "get_goal", "list_portfolios", "get_portfolio"}

// Issue #239: at the first start (nothing known of the plan), Asana is asked; a plan
// without goals and portfolios (402) does not list their tools, and says so for the next
// start without asking again.
func TestPlanProbeHidesWhatThePlanLacks(t *testing.T) {
	st := seed(t)
	f := &planAsana{}
	got := listed(t, planServer(t, st, f))
	for _, n := range goalToolNames {
		if slices.Contains(got, n) {
			t.Errorf("%s listed on a plan without it", n)
		}
	}
	if !slices.Contains(f.asked(), "/goals") || !slices.Contains(f.asked(), "/portfolios") {
		t.Errorf("Asana not asked: %v", f.asked())
	}
	for _, feature := range []string{plan.Goals, plan.Portfolios} {
		if _, ok, err := st.PlanRefusedAt(context.Background(), feature, "w1"); err != nil || !ok {
			t.Errorf("%s: the 402 is not recorded (%v)", feature, err)
		}
	}
	f2 := &planAsana{}
	got = listed(t, planServer(t, st, f2))
	if slices.Contains(got, "list_goals") || len(f2.asked()) != 0 {
		t.Errorf("second start: listed %v, asked %v", got, f2.asked())
	}
}

// A 402 older than plan.RecheckAfter is asked again (not listed meanwhile): still refused,
// they stay hidden.
func TestPlanProbeRechecksAnOldRefusal(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	old := time.Now().Add(-plan.RecheckAfter - time.Hour)
	for _, f := range []string{plan.Goals, plan.Portfolios} {
		if err := st.RecordPlanRefusal(ctx, f, "w1", old); err != nil {
			t.Fatal(err)
		}
	}
	f := &planAsana{}
	got := listed(t, planServer(t, st, f))
	for _, n := range goalToolNames {
		if slices.Contains(got, n) {
			t.Errorf("%s listed after an old refusal, still refused", n)
		}
	}
	if !slices.Contains(f.asked(), "/goals") || !slices.Contains(f.asked(), "/portfolios") {
		t.Errorf("not asked again: %v", f.asked())
	}
	// the plan changed meanwhile: listed
	st2 := seed(t)
	for _, f := range []string{plan.Goals, plan.Portfolios} {
		if err := st2.RecordPlanRefusal(ctx, f, "w1", old); err != nil {
			t.Fatal(err)
		}
	}
	got = listed(t, planServer(t, st2, &planAsana{paid: true}))
	if !slices.Contains(got, "list_goals") || !slices.Contains(got, "list_portfolios") {
		t.Errorf("not listed once the plan offers them: %v", got)
	}
}

// A plan with them lists them after asking once; the next start does not ask.
func TestPlanProbeListsWhatThePlanOffers(t *testing.T) {
	st := seed(t)
	f := &planAsana{paid: true}
	got := listed(t, planServer(t, st, f))
	for _, n := range goalToolNames {
		if !slices.Contains(got, n) {
			t.Errorf("%s not listed on a plan with it: %v", n, got)
		}
	}
	f2 := &planAsana{paid: true}
	got = listed(t, planServer(t, st, f2))
	if !slices.Contains(got, "list_goals") || !slices.Contains(got, "list_portfolios") || len(f2.asked()) != 0 {
		t.Errorf("second start: listed %v, asked %v", got, f2.asked())
	}
}

// Asana cannot be reached: nothing is known, so they are not listed (offline, their cache
// is empty anyway).
func TestPlanProbeOffline(t *testing.T) {
	st := seed(t)
	s := &Server{app: wire.AgentUseCases(st), ProbePlan: true, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		return nil, errors.New("offline")
	}, nil)}
	got := listed(t, s)
	for _, n := range goalToolNames {
		if slices.Contains(got, n) {
			t.Errorf("%s listed while unknown", n)
		}
	}
}

// Fetched before (the TUI or the CLI read them): listed without asking.
func TestPlanProbeKnownFromTheCache(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	now := time.Now()
	if err := st.SetGoalsFetchedAt(ctx, "w1", now); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPortfoliosFetchedAt(ctx, "w1", now); err != nil {
		t.Fatal(err)
	}
	f := &planAsana{}
	got := listed(t, planServer(t, st, f))
	if !slices.Contains(got, "list_goals") || !slices.Contains(got, "list_portfolios") || len(f.asked()) != 0 {
		t.Errorf("listed %v, asked %v", got, f.asked())
	}
}
