package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The third stage of the verbs keymap (Issue #326, openspec tui-verbs design-3.md): the
// windows of f and v, the forms, the overview, the goals and the portfolios.

// seeWeb is Web サイト改修's gid in seeStore: views.toml takes digits only.
const seeWeb = "1001"

// seeStore is verbStore with what the third stage's designs show: the sections 確認中 and
// 完了, tasks done, late and a milestone, the project's owner, dates, status and brief, four
// goals and a portfolio.
func seeStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := verbStoreOf(t, seeWeb)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	sato, yamada, suzuki := &asana.Ref{GID: "sato", Name: "佐藤 花子"}, &asana.Ref{GID: "yamada", Name: "山田 太郎"}, &asana.Ref{GID: "suzuki", Name: "鈴木 一郎"}
	members := []asana.Ref{*sato, *yamada, *suzuki}
	project := asana.Project{GID: seeWeb, Name: "Web サイト改修", Members: members, Owner: yamada, StartOn: "2026-11-02", DueOn: "2027-01-29",
		Team: &asana.Ref{GID: "tp", Name: "プロダクト"}}
	must(st.UpsertProjects(ctx, "w1", []asana.Project{project}, "sato"))
	must(st.ReplaceSections(ctx, seeWeb, []asana.Section{{GID: "doing", Name: "作業中"}, {GID: "check", Name: "確認中"}, {GID: "todo", Name: "未着手"}, {GID: "done", Name: "完了"}}))
	task := func(gid, name, sec, start, due string, by *asana.Ref) asana.Task {
		return asana.Task{GID: gid, Name: name, StartOn: start, DueOn: due, Assignee: by, CreatedAt: boardNow.AddDate(0, 0, -30), ModifiedAt: boardNow.Add(-time.Hour),
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: seeWeb, Name: "Web サイト改修"}, Section: &asana.Ref{GID: sec}}}}
	}
	first := task("release", "初回リリース", "todo", "", "2026-12-25", nil)
	first.ResourceSubtype = "milestone"
	plan, size := task("plan", "設計を書く", "done", "", "2026-12-15", sato), task("size", "見積もり", "done", "", "2026-12-08", sato)
	plan.Completed, size.Completed = true, true
	done := boardNow.AddDate(0, 0, -7)
	plan.CompletedAt, size.CompletedAt = &done, &done
	must(st.UpsertTasks(ctx, []asana.Task{first, plan, size,
		task("header", "ヘッダーとフッターを組む", "check", "2026-12-20", "2026-12-22", yamada),
		task("speed", "ページの読み込みを速くする", "check", "2026-12-21", "2026-12-24", sato),
		task("cost", "経費の申請", "todo", "", "2026-12-18", suzuki),
	}))
	must(st.SetCardFields(ctx, seeWeb, `{"columns":["due","assignee","tags","field:3001"]}`))
	must(st.ReplaceStatusUpdates(ctx, seeWeb, []asana.StatusUpdate{{GID: "su1", StatusType: "at_risk", Title: "12/18 の状況",
		Text: "トップページの案が 1 週間遅れています。初回リリースは 12/25 のまま進めます。", Author: yamada, CreatedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)}}))
	must(st.SaveProjectOverview(ctx, seeWeb, &asana.TaskCounts{NumTasks: 100, NumCompletedTasks: 58}, store.BriefAvailable,
		&asana.ProjectBrief{GID: "b1", Text: "問い合わせまでの手順を短くする。まずログインとフォームの 2 画面から直し、年明けに全体へ広げる。"}, boardNow))
	must(st.SaveProjectOverview(ctx, "hire", &asana.TaskCounts{NumTasks: 100, NumCompletedTasks: 20}, store.BriefNone, nil, boardNow))

	half := &asana.TimePeriod{GID: "h2", DisplayName: "2026 下期", StartOn: "2026-07-01", EndOn: "2026-12-31"}
	quarter := &asana.TimePeriod{GID: "q4", DisplayName: "2026 10〜12 月", StartOn: "2026-10-01", EndOn: "2026-12-31"}
	goal := func(gid, name, status string, by *asana.Ref, p *asana.TimePeriod, at float64) asana.Goal {
		return asana.Goal{GID: gid, Name: name, Status: status, Owner: by, TimePeriod: p,
			Metric: &asana.GoalMetric{Unit: "percentage", TargetNumberValue: ptrF(1), CurrentNumberValue: ptrF(at)}}
	}
	goals := []asana.Goal{goal("9001", "問い合わせを 2 割増やす", "green", yamada, half, .64), goal("9002", "ログインの失敗を半分に", "yellow", sato, quarter, .35),
		goal("9003", "フォームの離脱を減らす", "green", suzuki, quarter, .72), goal("9004", "採用を 5 人", "red", &asana.Ref{GID: "takahashi", Name: "高橋 直子"}, half, .2)}
	must(st.ReplaceGoals(ctx, "w1", goals))
	under := func(gid, name string) asana.GoalRelationship {
		return asana.GoalRelationship{ResourceSubtype: "subgoal", SupportingResource: &asana.SupportingWork{GID: gid, ResourceType: "goal", Name: name}}
	}
	must(st.SaveGoal(ctx, goals[0], []asana.GoalRelationship{under("9002", goals[1].Name), under("9003", goals[2].Name)}, boardNow))
	folder := asana.Portfolio{GID: "8001", Name: "2026 下期", PermalinkURL: "https://app.asana.com/0/portfolio/8001"}
	must(st.ReplacePortfolios(ctx, "w1", []asana.Portfolio{folder}))
	must(st.SavePortfolio(ctx, folder, []asana.PortfolioItem{
		{GID: seeWeb, ResourceType: "project", Name: "Web サイト改修", DueOn: "2027-01-29", CurrentStatusUpdate: &asana.StatusBrief{StatusType: "at_risk"}},
		{GID: "mobile", ResourceType: "project", Name: "モバイルアプリ v2", DueOn: "2027-03-31", CurrentStatusUpdate: &asana.StatusBrief{StatusType: "on_track"}},
		{GID: "hire", ResourceType: "project", Name: "採用 2027", DueOn: "2027-03-31", CurrentStatusUpdate: &asana.StatusBrief{StatusType: "off_track"}},
	}, boardNow))
	return st
}

// seeDeps are the files of the views and the searches the designs show.
func seeDeps(t *testing.T) (Deps, config.ViewFile) {
	t.Helper()
	views := viewsFile(t,
		readmodel.SavedView{Project: seeWeb, Name: "担当者別", GroupBy: "assignee"},
		readmodel.SavedView{Project: seeWeb, Name: "期限切れボード", Mode: "board", Status: "overdue"},
		readmodel.SavedView{Project: seeWeb, Name: "急ぎのカレンダー", Mode: "calendar", Tags: []string{"急ぎ"}})
	return Deps{Views: views, Searches: savedSearchFile(t, readmodel.SavedSearch{Name: "急ぎの未割り当て", Tag: "急ぎ"},
		readmodel.SavedSearch{Name: "今週", DueBefore: "+7d"}, readmodel.SavedSearch{Name: "契約", Query: "契約"})}, views
}

// chooseRow presses enter on the row of the window (f, v) whose label holds text.
func (h *harness) chooseRow(text string) {
	h.t.Helper()
	if h.m.act == nil {
		h.t.Fatalf("no window to choose %q from; status %q\n%s", text, h.m.status, h.screen())
	}
	for i, r := range h.m.actRows() {
		if !r.still && !r.rule && strings.Contains(ansi.Strip(r.label), text) {
			h.m.act.cursor = i
			h.key("enter")
			return
		}
	}
	h.t.Fatalf("no row %q in the window:\n%s", text, h.screen())
}

// filterThree narrows the list as board 3-1 does: @自分, #急ぎ and #文言.
func (h *harness) filterThree() {
	h.t.Helper()
	h.key("f")
	h.chooseRow(tAssigneeFilterSelf.In(h.m.lang))
	h.chooseRow("#急ぎ")
	h.chooseRow("#文言")
}

// seeOn opens seeStore's Web サイト改修 on login in verbs, w×height.
func seeOn(t *testing.T, l i18n.Lang, w, height int) (*harness, *store.Store, config.ViewFile) {
	t.Helper()
	d, views := seeDeps(t)
	st := seeStore(t)
	h := verbsOn(t, st, l, settings.KeymapVerbs, w, height, d)
	return h, st, views
}
