package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
)

// goalsStore is overviewStore with goals of this quarter and of an old year (g1 supported
// by subgoal g2, project p1 and a task), and a portfolio holding p1.
func goalsStore(t *testing.T) *store.Store {
	t.Helper()
	st := overviewStore(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "w1", Name: "会社"}}))
	q := &model.TimePeriod{GID: "tpq", DisplayName: "Q4 FY26", StartOn: "2026-10-01", EndOn: "2026-12-31"}
	old := &model.TimePeriod{GID: "tpo", DisplayName: "FY01", StartOn: "2001-01-01", EndOn: "2001-12-31"}
	g1 := model.Goal{GID: "g1", Name: "売上を伸ばす", Status: "green", TimePeriod: q, Notes: "今期の柱",
		Metric: &model.GoalMetric{TargetNumberValue: ptrF(100), CurrentNumberValue: ptrF(40)}}
	must(st.ReplaceGoals(ctx, "w1", []model.Goal{g1, {GID: "g2", Name: "新規顧客", Status: "red", TimePeriod: q},
		{GID: "g3", Name: "昔のゴール", Status: "achieved", TimePeriod: old}}))
	must(st.SaveGoal(ctx, g1, []model.GoalRelationship{
		{SupportingResource: &model.SupportingWork{GID: "g2", ResourceType: "goal", Name: "新規顧客"}},
		{SupportingResource: &model.SupportingWork{GID: "p1", ResourceType: "project", Name: "新居プロジェクト"}},
	}, testNow))
	must(st.ReplacePortfolios(ctx, "w1", []model.Portfolio{{GID: "pf1", Name: "今期の施策"}}))
	must(st.SavePortfolio(ctx, model.Portfolio{GID: "pf1", Name: "今期の施策"},
		[]model.PortfolioItem{{GID: "p1", ResourceType: "project", Name: "新居プロジェクト", CurrentStatusUpdate: &model.StatusBrief{StatusType: "off_track"}}}, testNow))
	return st
}

func ptrF(v float64) *float64 { return &v }

func goalsHarness(t *testing.T, st *store.Store, now func() time.Time) *harness {
	t.Helper()
	m := New(context.Background(), onStore(st, Deps{Now: now}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	return h
}

func mustShow(t *testing.T, screen string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(screen, w) {
			t.Fatalf("screen lacks %q:\n%s", w, screen)
		}
	}
}

// space g g lists the goals; enter opens one with what supports it, and from there a
// subgoal (esc comes back) or a project (the list moves to it); f narrows to the current
// periods; tab shows the portfolios, and enter there a project's overview.
func TestGoalsScreen(t *testing.T) {
	h := goalsHarness(t, goalsStore(t), func() time.Time { return testNow })
	m := h.m
	h.do("goals")
	mustShow(t, h.screen(), "[ゴール 3]", "売上を伸ばす", "順調", "40%", "Q4 FY26", "└ 新規顧客", "遅れ", "昔のゴール", "達成")
	h.key("f")
	if s := h.screen(); strings.Contains(s, "昔のゴール") || !strings.Contains(s, "売上を伸ばす") {
		t.Fatalf("current periods:\n%s", s)
	}
	h.key("enter")
	mustShow(t, h.screen(), "ゴール（売上を伸ばす）", "今期の柱", "サブゴール  新規顧客", "プロジェクト  新居プロジェクト")
	h.key("enter") // the subgoal
	mustShow(t, h.screen(), "ゴール（新規顧客）", "オンラインのときに取得します")
	h.key("esc")
	mustShow(t, h.screen(), "ゴール（売上を伸ばす）")
	if m.goals.cursor != 0 {
		t.Fatalf("cursor after esc = %d", m.goals.cursor)
	}
	h.key("j", "enter") // the project
	if m.showing(overlayGoals) || m.currentProject() != "p1" {
		t.Fatalf("not moved to p1: open=%v project=%q", m.showing(overlayGoals), m.currentProject())
	}
	h.key("esc") // from its overview, back to the goal
	mustShow(t, h.screen(), "ゴール（売上を伸ばす）")
	h.key("esc", "esc") // to the list, and closes from it
	if m.showing(overlayGoals) {
		t.Fatalf("esc did not close the list:\n%s", h.screen())
	}
	h.do("goals")
	h.key("tab")
	mustShow(t, h.screen(), "[ポートフォリオ 1]", "今期の施策", "新居プロジェクト", "25%", "遅れ")
	h.key("enter")
	if !m.showing(overlayOverview) {
		t.Fatalf("enter on a project of a portfolio:\n%s", h.screen())
	}
	h.key("esc", "esc")
	if m.showing(overlayGoals) {
		t.Fatal("still open after esc")
	}
}

// Goals and portfolios that Asana refused with a 402 are not in the menu.
func TestGoalsMenuHiddenByPlan(t *testing.T) {
	st := goalsStore(t)
	if err := st.RecordPlanRefusal(context.Background(), plan.Goals, "w1", testNow.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	h := goalsHarness(t, st, func() time.Time { return testNow })
	if h.offers("goals") || !h.offers("portfolios") {
		t.Fatalf("offered: goals %v, portfolios %v", h.offers("goals"), h.offers("portfolios"))
	}
	h.do("portfolios")
	if s := h.screen(); strings.Contains(s, "ゴール 3") {
		t.Fatalf("tab offers hidden goals:\n%s", s)
	}
	h.key("tab")
	if h.m.goals.portfolios != true {
		t.Fatal("tab switched to hidden goals")
	}
}

// Online, the list is fetched when opened; a 402 says so and hides goals from the menu.
func TestGoalsScreenOnline402(t *testing.T) {
	st := goalsStore(t)
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/goals" && status != http.StatusOK:
			w.WriteHeader(status)
			fmt.Fprint(w, `{"errors":[{"message":"Payment Required"}]}`)
		case r.URL.Path == "/goals":
			fmt.Fprint(w, `{"data":[{"gid":"g9","name":"取ってきたゴール","status":"yellow"}]}`)
		case r.URL.Path == "/goals/g9":
			fmt.Fprint(w, `{"data":{"gid":"g9","name":"取ってきたゴール","status":"yellow"}}`)
		case r.URL.Path == "/time_periods":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"errors":[{"message":"Not Found"}]}`)
		}
	}))
	defer srv.Close()
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	h := goalsHarness(t, st, time.Now) // the 402 is recorded with the syncer's clock
	goOnline(h.m, &sync.Syncer{API: api, Store: st})
	h.do("goals")
	if s := h.screen(); !strings.Contains(s, "取ってきたゴール") || strings.Contains(s, "売上を伸ばす") {
		t.Fatalf("not fetched:\n%s", s)
	}
	h.key("esc")
	status = http.StatusPaymentRequired
	h.do("goals")
	mustShow(t, h.screen(), "ゴールを API で使えません")
	h.key("esc")
	if h.offers("goals") {
		t.Fatalf("goals still in the menu:\n%s", h.screen())
	}
}

// An answer of an older load, or the cached answer arriving after the fetched one, does
// not replace what is shown.
func TestGoalsScreenIgnoresStaleAnswers(t *testing.T) {
	h := goalsHarness(t, goalsStore(t), func() time.Time { return testNow })
	m := h.m
	h.do("goals")
	seq := m.goals.seq
	fetched := &readmodel.GoalList{Goals: []readmodel.GoalView{{GID: "new", Name: "新しい"}}, FetchedAt: "x"}
	cached := &readmodel.GoalList{Goals: []readmodel.GoalView{{GID: "old", Name: "古い"}}, FetchedAt: "x"}
	h.send(goalListMsg{seq: seq, fetched: true, list: fetched})
	h.send(goalListMsg{seq: seq, list: cached})
	h.send(goalListMsg{seq: seq - 1, fetched: true, list: cached})
	if s := h.screen(); !strings.Contains(s, "新しい") || strings.Contains(s, "古い") {
		t.Fatalf("stale answer shown:\n%s", s)
	}
}
