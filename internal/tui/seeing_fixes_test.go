package tui

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// What the review and the attacks on the third stage of verbs found (Issue #326).

// Going to the list of a project not cached yet before the cursor rested on it still
// fetches its tasks.
func TestOverviewLeftBeforeRest(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"enter", "l", "tab"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()
			h, st, _ := seeOn(t, i18n.Ja, 160, 50)
			ps := []asana.Project{{GID: "5000", Name: "山 00", Members: []asana.Ref{{GID: "sato"}}}, {GID: "5001", Name: "山 01", Members: []asana.Ref{{GID: "sato"}}}}
			if err := st.UpsertProjects(context.Background(), "w1", ps, "sato"); err != nil {
				t.Fatal(err)
			}
			h.run(h.m.loadScopes())
			srv := fakeasana.New(t)
			srv.NotFound()
			srv.Me("sato", "佐藤 花子")
			srv.Data("/status_updates", `[]`)
			srv.Data("/tasks", `[]`)
			srv.DataFunc("GET /projects/{gid}", func(r *http.Request) string {
				return fmt.Sprintf(`{"gid":%q,"name":"山","members":[{"gid":"sato"}]}`, r.PathValue("gid"))
			})
			srv.Data("GET /projects/{gid}/task_counts", `{"num_tasks":3,"num_completed_tasks":1}`)
			srv.Data("GET /projects/{gid}/sections", `[]`)
			srv.Data("GET /projects/{gid}/custom_field_settings", `[]`)
			api := asana.NewClient(srv.Client())
			api.BaseURL, api.MaxRetries = srv.URL, 0
			goOnline(h.m, &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, LazyProjects: true}})
			h.key("h")
			h.m.scopeCursor = slices.IndexFunc(h.m.scopes, func(s scope) bool { return s.project == "5000" })
			before := len(srv.Paths())
			cmds := []tea.Cmd{h.attackPress("j")} // (neither has come back)
			msg := tea.KeyPressMsg{Code: tea.KeyTab}
			if k != "tab" {
				msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
			}
			if k == "enter" {
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			}
			_, cmd := h.m.Update(msg)
			if h.m.currentProject() != "5001" || h.m.overviewPaneShown() {
				t.Fatalf("on %q, overview %v", h.m.currentProject(), h.m.overviewPaneShown())
			}
			for _, c := range append(cmds, cmd) {
				h.run(c)
			}
			if got := srv.Paths()[before:]; !slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "5001") }) {
				t.Errorf("nothing was fetched: %v", got)
			}
		})
	}
}

// The board, the timeline and the calendar take the sidebar's place until esc goes to it;
// whether the sidebar is shown in the list stays as it was.
func TestWideFormsHideSidebar(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	for _, k := range []string{"2", "3", "4"} {
		h.key("v", k)
		if side, _, _ := h.m.paneWidths(); side != 0 {
			t.Errorf("v %s: the sidebar is %d wide", k, side)
		}
		h.key("esc")
		if side, _, _ := h.m.paneWidths(); side == 0 || h.m.focus != paneSidebar {
			t.Errorf("v %s esc: the sidebar is %d wide, focus %v", k, side, h.m.focus)
		}
		h.key("l")
		if h.m.hideSidebar {
			t.Fatal("remembered as hidden")
		}
	}
	h.key("v", "1")
	if side, _, _ := h.m.paneWidths(); side == 0 {
		t.Error("the list has no sidebar")
	}
}

// A card's tags and choices are one line of words, as the designs draw them.
func TestCardWords(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "2")
	if s := h.screen(); !strings.Contains(s, "#文言 高") {
		t.Errorf("no tag and priority in a line:\n%s", s)
	}
}

// A row of a GitHub Project is its title, and under it which it is, who does it and its
// labels (board 8-4).
func TestGitHubRowWords(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.openGitHubProject("acme/1")
	for _, want := range []string{"☐ 同期を速くする", "web#10 · sato-hanako · enhancement", "☐ 一覧を直す", "web#11 · 未割り当て", "▾ Todo  2"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
}

// In v's window letters are its keys: j and k do not move.
func TestShowWindowArrowsOnly(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v")
	was := h.m.act.cursor
	h.key("j")
	if h.m.act == nil || h.m.act.cursor != was || h.m.status == "" {
		t.Errorf("j moved it, or says nothing: %q", h.m.status)
	}
	if s := h.screen(); strings.Contains(s, "[1 担当者別]") {
		t.Errorf("a view not used is marked:\n%s", s)
	}
	h.m.actCursorTo(showViews)
	if s := h.screen(); !strings.Contains(s, "[1 担当者別]") {
		t.Errorf("the view enter chooses is not marked:\n%s", s)
	}
}

// A view's name can be pasted: a line without control characters, of 40 at most.
func TestViewNamePasted(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "s", "enter")
	f := h.m.act.show.frame
	h.send(tea.PasteMsg{Content: "今週\x1b[31m\r\nの\u202e分\n"})
	if !strings.HasPrefix(f.name, "今週") || strings.ContainsAny(f.name, "\x1b\r\n\u202e") {
		t.Fatalf("pasted %q", f.name)
	}
	was := f.name
	h.send(tea.PasteMsg{Content: strings.Repeat("あ", 40)})
	if f.name != was || h.m.status == "" {
		t.Errorf("too long: %q, status %q", f.name, h.m.status)
	}
}

// f on a project of the sidebar shows the list it narrows.
func TestFilterFromSidebar(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("h", "f")
	if h.m.overviewPaneShown() || h.m.act == nil {
		t.Errorf("the overview is behind the window:\n%s", h.screen())
	}
}

// On a terminal 50 wide the status on is still told.
func TestFilterStatusNarrow(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 50, 40)
	h.key("f")
	if s := h.screen(); !strings.Contains(s, "[未完了]") {
		t.Errorf("no status:\n%s", s)
	}
}

// A project without Asana's counts is counted by its cached tasks.
func TestPortfolioProgressCached(t *testing.T) {
	t.Parallel()
	h, st, _ := seeOn(t, i18n.Ja, 160, 40)
	ctx := context.Background()
	if err := st.SaveProjectOverview(ctx, seeWeb, &asana.TaskCounts{}, store.BriefNone, nil, boardNow); err != nil {
		t.Fatal(err)
	}
	h.key(" ", "g", "g", "tab")
	if got, ok := h.m.goals.extra.done[seeWeb]; !ok || got != 2*100/12 {
		t.Errorf("%d %% done (%v), want 2 of 12:\n%s", got, ok, h.screen())
	}
}

// The cursor moved while f's window reads stays where it was moved to.
func TestFilterKeysBeforeLoaded(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	load := h.attackPress("f")
	h.key("j", "j", "j")
	was := h.m.actRowID()
	h.run(load)
	if got := h.m.actRowID(); got != was {
		t.Errorf("the cursor was on %q, is on %q once the counts came", was, got)
	}
}

// facetCounts are the counts of the people in the window.
func (h *harness) facetCounts() string {
	var out []string
	for _, p := range h.m.act.filter.people {
		out = append(out, fmt.Sprintf("%s=%d", p.gid, p.n))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// Changes of the status one after the other: the counts shown are of the last one,
// whichever answer comes last.
func TestFilterCountsInOrder(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("f")
	h.m.actCursorTo(seeStatus)
	steps := int(filterCompleted - filterOpen)
	for range steps {
		h.key("l")
	}
	done := h.facetCounts()
	for range steps {
		h.key("h")
	}
	var cmds []tea.Cmd
	for range steps {
		cmds = append(cmds, h.attackPress("l"))
	}
	for _, c := range slices.Backward(cmds) {
		h.run(c)
	}
	if got := h.facetCounts(); got != done {
		t.Errorf("status completed, the counts are %s, want %s", got, done)
	}
}

// A tag chosen and then deleted elsewhere can still be taken off in the window.
func TestFilterDeletedTag(t *testing.T) {
	t.Parallel()
	h, st, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("f")
	h.chooseRow("#文言")
	if err := st.DeleteTagLocal(context.Background(), "tag1", boardNow); err != nil {
		t.Fatal(err)
	}
	h.m.actCursorTo(seeStatus)
	h.key("l", "h")
	if !slices.ContainsFunc(h.m.actRows(), func(r windowRow) bool { return r.id == seeTags+":tag1" }) {
		t.Errorf("the tag chosen is not in the window:\n%s", h.screen())
	}
}

// A project in two portfolios: the cursor stays on the row it is on when the list comes
// again.
func TestPortfolioCursorStays(t *testing.T) {
	t.Parallel()
	d, _ := seeDeps(t)
	st := seeStore(t)
	ctx := context.Background()
	one, two := model.Portfolio{GID: "8001", Name: "2026 下期"}, model.Portfolio{GID: "8002", Name: "2027 上期"}
	if err := st.ReplacePortfolios(ctx, "w1", []model.Portfolio{one, two}); err != nil {
		t.Fatal(err)
	}
	item := []model.PortfolioItem{{GID: seeWeb, ResourceType: "project", Name: "Web サイト改修"}}
	for _, p := range []model.Portfolio{one, two} {
		if err := st.SavePortfolio(ctx, p, item, boardNow); err != nil {
			t.Fatal(err)
		}
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, d)
	h.key(" ", "g", "g", "tab", "G")
	was := h.m.goals.cursor
	h.run(h.m.loadGoalList(false))
	if h.m.goals.cursor != was {
		t.Errorf("the cursor was on row %d, is on %d", was, h.m.goals.cursor)
	}
}
