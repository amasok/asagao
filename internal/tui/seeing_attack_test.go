package tui

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	model "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Attacks on the third stage of the verbs keymap (Issue #326).

// attackPress presses key without running what it asks for.
func (h *harness) attackPress(key string) tea.Cmd {
	msg := tea.KeyPressMsg{Code: []rune(key)[0], Text: key}
	if key == "enter" {
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	_, cmd := h.m.Update(msg)
	return cmd
}

func attackViews(t *testing.T, h *harness) []readmodel.SavedView {
	t.Helper()
	vs, err := h.m.deps.Views.LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func attackViewNames(t *testing.T, h *harness) []string {
	t.Helper()
	var out []string
	for _, v := range attackViews(t, h) {
		out = append(out, v.Name)
	}
	return out
}

// inside reports what of the screen does not fit w×height ("" when all does).
func (h *harness) inside(w, height int) string {
	lines := strings.Split(h.m.render(), "\n")
	if len(lines) > height {
		return fmt.Sprintf("%d lines of %d", len(lines), height)
	}
	for i, l := range lines {
		if n := ansi.StringWidth(l); n > w {
			return fmt.Sprintf("line %d is %d wide of %d: %q", i, n, w, ansi.Strip(l))
		}
	}
	return ""
}

// Every screen of the stage, over narrow and low terminals: nothing panics, nothing is
// wider than the terminal.
func TestAttackSeeingSizes(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても長い名前", 12)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		t.Run(fmt.Sprint(l), func(t *testing.T) {
			t.Parallel()
			var views []readmodel.SavedView
			for i := range 20 {
				views = append(views, readmodel.SavedView{Project: seeWeb, Name: fmt.Sprintf("%02d%s", i, strings.Repeat("長", 38))})
			}
			d, _ := seeDeps(t)
			d.Views = viewsFile(t, views...)
			st := seeStore(t)
			ctx := context.Background()
			if err := st.UpsertTasks(ctx, []model.Task{{GID: "longt", Name: long, DueOn: "2026-12-31", Assignee: &model.Ref{GID: "sato", Name: long},
				Memberships: []model.Membership{{Project: &model.Ref{GID: seeWeb}, Section: &model.Ref{GID: "doing"}}},
				CreatedAt:   boardNow, ModifiedAt: boardNow}}); err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertTags(ctx, []model.Tag{{GID: "7777", Name: long}}); err != nil {
				t.Fatal(err)
			}
			h := verbsOn(t, st, l, settings.KeymapVerbs, 160, 50, d)
			sizes := [][2]int{{30, 6}, {40, 8}, {60, 10}, {60, 24}, {90, 12}, {99, 24}, {100, 9}, {100, 30}, {129, 20}, {130, 15}, {160, 5}, {200, 60}}
			check := func(state string) {
				t.Helper()
				for _, s := range sizes {
					h.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
					if why := h.inside(s[0], s[1]); why != "" {
						t.Errorf("%s at %dx%d: %s", state, s[0], s[1], why)
					}
				}
				h.send(tea.WindowSizeMsg{Width: 160, Height: 50})
			}
			reset := func() {
				h.m.act, h.m.picker = nil, nil
				h.m.overlay = overlayNone
				h.m.status = ""
				h.m.focus = paneList
			}
			h.key("f")
			check("filter")
			h.key("/")
			h.typeText("長")
			check("filter searching")
			reset()
			h.key("v")
			check("show")
			h.key("s")
			for range 20 {
				h.key("k")
			}
			check("frame top")
			h.m.act.show.frame.cursor = 0
			h.key("enter")
			check("frame asking") // (dropped where it cannot be read)
			reset()
			h.key("v", "s")
			h.m.act.show.frame.cursor = 0
			h.key("e")
			check("frame renaming")
			h.key("esc")
			h.m.act.show.frame.cursor = 20
			h.key("enter")
			h.typeText(strings.Repeat("w", 40))
			check("frame new name")
			reset()
			h.key("v", "p")
			check("fields shown")
			h.key("tab")
			check("frame over fields")
			reset()
			for _, k := range []string{"1", "2", "3", "4"} {
				h.key("v", k)
				check("form " + k)
				reset()
			}
			h.key("v", "1")
			h.key("h")
			check("overview pane")
			h.key("e")
			check("write window")
			reset()
			h.key(" ", "p", "o")
			check("overview screen")
			reset()
			h.key(" ", "g", "g")
			check("goals")
			h.key("tab")
			check("portfolios")
		})
	}
}

// At whatever size the question of the overwrite is drawn, y overwrites only where the
// view it is about and the question can be read.
func TestAttackOverwriteAskedReadable(t *testing.T) {
	t.Parallel()
	for _, s := range [][2]int{{160, 40}, {100, 14}, {80, 10}, {60, 8}, {60, 6}, {40, 7}, {160, 7}, {130, 8}} {
		t.Run(fmt.Sprint(s), func(t *testing.T) {
			t.Parallel()
			h, _, _ := seeOn(t, i18n.Ja, 160, 40)
			h.key("v", "s")
			h.m.act.show.frame.cursor = 1
			h.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
			h.key("enter")
			screen := h.screen()
			read := h.m.act != nil && h.m.act.show.frame != nil && h.m.act.show.frame.asking != "" &&
				strings.Contains(screen, "期限切れボード") && strings.Contains(screen, "上書き")
			was := attackViews(t, h)[1]
			h.settle()
			h.key("y")
			wrote := attackViews(t, h)[1].Mode != was.Mode
			if wrote && !read {
				t.Errorf("overwritten without the question read:\n%s", screen)
			}
			if s == [2]int{160, 40} && !wrote {
				t.Errorf("y does not overwrite:\n%s", screen)
			}
		})
	}
}

// Another asagao changes views.toml while the frame is open: nothing of the others is lost,
// and what is gone is not written again.
func TestAttackViewsChangedOutside(t *testing.T) {
	t.Parallel()
	base := []readmodel.SavedView{{Project: seeWeb, Name: "担当者別", GroupBy: "assignee"},
		{Project: seeWeb, Name: "期限切れボード", Mode: "board", Status: "overdue"}}
	other := readmodel.SavedView{Project: seeWeb, Name: "よそで足した", Mode: "calendar"}
	for _, c := range []struct {
		name    string
		outside []readmodel.SavedView
		act     func(h *harness)
		want    []string
	}{
		{"overwrite a view deleted", []readmodel.SavedView{base[0], other}, func(h *harness) { h.key("enter", "y") }, []string{"担当者別", "よそで足した"}},
		{"rename a view deleted", []readmodel.SavedView{base[0], other}, func(h *harness) {
			h.key("e")
			h.send(ctrl('u'))
			h.typeText("新しい名")
			h.key("enter")
		}, []string{"担当者別", "よそで足した"}},
		{"delete a view deleted", []readmodel.SavedView{base[0], other}, func(h *harness) {
			h.key("d", "j", "enter")
		}, []string{"担当者別", "よそで足した"}},
		{"rename to a name taken outside", append(slices.Clone(base), other), func(h *harness) {
			h.key("e")
			h.send(ctrl('u'))
			h.typeText("よそで足した")
			h.key("enter")
		}, []string{"担当者別", "期限切れボード", "よそで足した"}},
		{"new with a name taken outside", append(slices.Clone(base), other), func(h *harness) {
			h.m.act.show.frame.cursor = 2
			h.key("enter")
			h.typeText("よそで足した")
			h.key("enter")
		}, []string{"担当者別", "期限切れボード", "よそで足した"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d, _ := seeDeps(t)
			file := viewsFile(t, base...)
			d.Views = file
			h := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, d)
			h.key("v", "s")
			h.m.act.show.frame.cursor = 1
			if err := file.SaveViews(c.outside); err != nil {
				t.Fatal(err)
			}
			c.act(h)
			if got := attackViewNames(t, h); !slices.Equal(got, c.want) {
				t.Fatalf("views %q, want %q (status %q)", got, c.want, h.m.status)
			}
			if vs := attackViews(t, h); vs[len(vs)-1].Mode != "calendar" {
				t.Fatalf("the other's view changed: %+v", vs[len(vs)-1])
			}
			if h.m.act != nil && h.m.act.show.frame != nil && h.m.act.show.frame.saving {
				t.Fatal("the frame waits for ever")
			}
		})
	}
}

// Keys pressed while the frame writes do nothing: one write.
func TestAttackFrameKeysWhileSaving(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "s")
	h.key("enter")
	h.typeText("一つ")
	first := h.attackPress("enter")
	var cmds []tea.Cmd
	for _, k := range []string{"enter", "y", "e", "d", "j", "q", "enter", "enter"} {
		cmds = append(cmds, h.attackPress(k))
	}
	for _, c := range cmds {
		h.run(c)
	}
	h.run(first)
	want := []string{"担当者別", "期限切れボード", "急ぎのカレンダー", "一つ"}
	if got := attackViewNames(t, h); !slices.Equal(got, want) {
		t.Fatalf("views %q", got)
	}
	if h.m.act != nil {
		t.Fatalf("the window stays:\n%s", h.screen())
	}
}

// What is typed with control characters is not saved, spaces around it are not kept.
func TestAttackViewNameOdd(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	h.key("v", "s", "enter")
	h.send(tea.KeyPressMsg{Code: 'x', Text: "a\x1b]0;x\x07\nb"})
	if n := h.m.act.show.frame.name; strings.ContainsAny(n, "\x1b\x07\n") {
		t.Fatalf("name %q", n)
	}
	h.send(ctrl('u'))
	h.typeText("　　")
	h.key("enter")
	if got := attackViewNames(t, h); len(got) != 3 {
		t.Fatalf("blank saved: %q", got)
	}
	h.send(ctrl('u'))
	h.typeText("　ＡＢＣ　")
	h.key("enter")
	if got := attackViewNames(t, h); len(got) != 4 || got[3] != "ＡＢＣ" {
		t.Fatalf("saved %q (status %q)", got, h.m.status)
	}
}

// f f before the window has read takes off what is on, and the late answer changes nothing.
func TestAttackFilterClearBeforeLoaded(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	all := h.listedGIDs()
	h.filterThree()
	h.key("esc")
	load := h.attackPress("f")
	h.key("f")
	h.run(load)
	if h.m.act != nil || !slices.Equal(h.listedGIDs(), all) {
		t.Fatalf("window %v, listed %v", h.m.act != nil, h.listedGIDs())
	}
}

// The count on the window's title is what the list behind has, in every form.
func TestAttackFilterCountFollows(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("v", "4", "f")
	h.chooseRow("自分")
	var shown []string
	for _, ts := range h.m.cal.tasks {
		for _, task := range ts {
			if task.Assignee == nil || task.Assignee.GID != "sato" {
				shown = append(shown, task.GID)
			}
		}
	}
	if len(shown) != 0 {
		t.Errorf("the calendar keeps others' tasks: %v", shown)
	}
}

// The weeks of the grid of every month of some years: Monday to Sunday, the whole month.
func TestAttackSeeingCalendarMonths(t *testing.T) {
	t.Parallel()
	for i := range 12 * 9 {
		month := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.Local).AddDate(0, i, 0)
		start, end := calendarRange(month)
		last := month.AddDate(0, 1, -1)
		days := daysBetween(dayOf(start), dayOf(end)) + 1
		if start.Weekday() != time.Monday || end.Weekday() != time.Sunday || start.After(month) || end.Before(last) ||
			days%7 != 0 || daysBetween(dayOf(start), dayOf(month)) > 6 || daysBetween(dayOf(last), dayOf(end)) > 6 {
			t.Errorf("%s: %s..%s", month.Format("2006-01"), start.Format(time.DateOnly), end.Format(time.DateOnly))
		}
	}
}

func (h *harness) attackListedNames() []string {
	var out []string
	for _, r := range h.m.list.all {
		if r.task != nil {
			out = append(out, r.task.Name)
		}
	}
	slices.Sort(out)
	return out
}

// The narrowings of a local project by who does its tasks.
func TestAttackFilterDesk(t *testing.T) {
	t.Parallel()
	d, _ := seeDeps(t)
	v := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 50, d)
	v.openDeskProject("作業メモ")
	wants := map[string][]string{"me": {"テストを足す", "仕様を確かめる", "文書を直す"}, "agent": {"API の移行案"}, "none": nil}
	for _, who := range deskAssigneeValues[1:] {
		want, ok := wants[who]
		if !ok {
			t.Errorf("%q: not checked", who)
		}
		v.key("f")
		v.m.actCursorTo("desk")
		for v.m.list.deskAssignee != who {
			v.key("l")
		}
		if got := v.attackListedNames(); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", who, got, want)
		}
		v.key("f")
	}
}

// On マイタスク, with words searched for and with a saved search shown, what every status
// lists, alone and with a tag (one that no task listed has is not offered).
func TestAttackFilterElsewhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		open func(h *harness)
		// the tasks of each status, and of each with #文言
		all, tagged [filterCount][]string
	}{
		"my tasks": {func(h *harness) { h.openMyTasks() },
			[filterCount][]string{filterOpen: {"login", "speed", "phone", "en"}, filterDueWeek: {"login", "speed", "phone"}, filterCompleted: {"size", "plan", "ja"},
				filterAll: {"login", "speed", "phone", "size", "plan", "en", "ja"}},
			[filterCount][]string{filterOpen: {"login"}, filterDueWeek: {"login"}, filterCompleted: {"size", "plan", "ja"}, filterAll: {"login"}}},
		"query": {func(h *harness) {
			h.key("/")
			h.typeText("ログ")
			h.key("enter")
		}, [filterCount][]string{filterOpen: {"login"}, filterDueWeek: {"login"}, filterAll: {"login"}},
			[filterCount][]string{filterOpen: {"login"}, filterDueWeek: {"login"}, filterAll: {"login"}}},
		"saved search": {open: func(h *harness) { h.run(h.m.applySavedSearch("急ぎの未割り当て")) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, _ := seeDeps(t)
			v := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 50, d)
			c.open(v)
			for f := range filterCount {
				for _, tag := range []string{"", "#文言", "#急ぎ"} {
					v.key("f")
					v.m.actCursorTo(seeStatus)
					for v.m.list.filter != f {
						v.key("l")
					}
					v.m.list.tagFilters = nil
					v.run(v.m.filtered(true))
					offered := slices.ContainsFunc(v.m.actRows(), func(r windowRow) bool { return strings.HasSuffix(ansi.Strip(r.label), tag) })
					if tag != "" && offered {
						v.chooseRow(tag)
					}
					want := c.all[f]
					if tag == "#文言" {
						want = c.tagged[f]
					}
					if got := v.listedGIDs(); !slices.Equal(got, want) {
						t.Errorf("status %v %s: %v, want %v", f, tag, got, want)
					}
					if tag == "#急ぎ" && offered {
						t.Errorf("status %v: #急ぎ is offered, of no task listed", f)
					}
					v.key("esc")
				}
			}
		})
	}
}

// Every row of f and v, on every entry of the sidebar, can be chosen and turned: nothing
// panics and nothing is queued.
func TestAttackSeeingEveryRow(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 40)
	for i := range len(h.m.scopes) {
		for _, window := range []string{"f", "v"} {
			for row := range 30 {
				for _, k := range []string{"enter", "left", "right"} {
					h.m.act, h.m.picker, h.m.overlay = nil, nil, overlayNone
					h.run(h.m.moveScope(i - h.m.scopeCursor))
					h.m.focus = paneList
					h.key(window)
					if h.m.act == nil || row >= len(h.m.actRows()) {
						continue
					}
					h.m.act.cursor = row
					switch k {
					case "enter":
						h.key(k)
					case "left":
						h.send(tea.KeyPressMsg{Code: tea.KeyLeft})
					default:
						h.send(tea.KeyPressMsg{Code: tea.KeyRight})
					}
					h.screen()
				}
			}
		}
	}
	h.wantQueued("the rows of f and v")
}

// Asana refusing (403, 429, 500) leaves the overview as the cache has it, with the reason,
// and a local project or a GitHub Project asks nothing.
func TestAttackOverviewRefused(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			h, st, _ := seeOn(t, i18n.Ja, 160, 50)
			srv := fakeasana.New(t)
			srv.Error("/", status, "no \x1b]0;x\x07 way")
			api := asana.NewClient(srv.Client())
			api.BaseURL, api.MaxRetries = srv.URL, 0
			goOnline(h.m, &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14, LazyProjects: true}})
			h.key("h")
			s := h.screen()
			if !strings.Contains(s, "トップページの案が 1 週間遅れています") || h.m.ov.why == "" {
				t.Errorf("why %q:\n%s", h.m.ov.why, s)
			}
			if strings.Contains(h.m.render(), "\x1b]0;") {
				t.Error("the error's control characters reach the screen")
			}
			before := len(srv.Paths())
			h.openDeskProject("作業メモ")
			h.key("h")
			h.openGitHubProject("acme/1")
			h.key("h")
			if got := srv.Paths()[before:]; len(got) != 0 {
				t.Errorf("asked for a local or GitHub project: %v", got)
			}
		})
	}
}

// The answer for a project left behind is not shown on the one the cursor is on.
func TestAttackOverviewLateAnswer(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	h.key("h")
	old := h.m.ov.seq
	h.openDeskProject("作業メモ")
	h.key("h")
	h.send(overviewAskedMsg{seq: old, err: fmt.Errorf("late")})
	h.send(overviewReadMsg{seq: old, read: 1 << 20, data: &overviewData{o: readmodel.ProjectOverview{Name: "x"}, counted: true, done: 77, total: 99}})
	if h.m.ov.why != "" || h.m.ov.data == nil || h.m.ov.data.done == 77 {
		t.Errorf("why %q, data %+v", h.m.ov.why, h.m.ov.data)
	}
}

// e's window on a local project and a GitHub Project writes nothing to Asana.
func TestAttackWriteProjectElsewhere(t *testing.T) {
	t.Parallel()
	h, _, _ := seeOn(t, i18n.Ja, 160, 50)
	for _, open := range []func(){func() { h.openDeskProject("作業メモ") }, func() { h.openGitHubProject("acme/1") }} {
		for _, k := range []string{"s", "b", "i", "enter"} {
			open()
			h.key("h", "e", k)
			h.m.act, h.m.picker = nil, nil
			if h.m.prompt.mode != promptNone {
				t.Errorf("%s: a prompt opened", k)
				h.key("esc")
			}
		}
	}
	h.wantQueued("e elsewhere")
}

// Goals under each other, one under itself, and a chain far deeper than the screen: each
// is listed once.
func TestAttackGoalCycles(t *testing.T) {
	t.Parallel()
	d, _ := seeDeps(t)
	st := seeStore(t)
	ctx := context.Background()
	var goals []model.Goal
	for i := range 40 {
		goals = append(goals, model.Goal{GID: fmt.Sprint(100 + i), Name: fmt.Sprintf("深%02d\x1b]0;x\x07", i)})
	}
	if err := st.ReplaceGoals(ctx, "w1", goals); err != nil {
		t.Fatal(err)
	}
	under := func(gid string) []model.GoalRelationship {
		return []model.GoalRelationship{{ResourceSubtype: "subgoal", SupportingResource: &model.SupportingWork{GID: gid, ResourceType: "goal", Name: "x"}}}
	}
	for i := range 40 {
		to := 100 + i + 1
		switch i {
		case 9: // 100..109 a circle
			to = 100
		case 10: // under itself
			to = 110
		case 39:
			continue
		}
		if err := st.SaveGoal(ctx, goals[i], under(fmt.Sprint(to)), boardNow); err != nil {
			t.Fatal(err)
		}
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 90, 20, d)
	h.key(" ", "g", "g")
	rows := h.m.goalEntries()
	seen := map[string]int{}
	for _, r := range rows {
		seen[r.gid]++
	}
	if len(rows) != 40 || len(seen) != 40 {
		t.Fatalf("%d rows of %d goals", len(rows), len(seen))
	}
	for range 45 {
		h.key("j")
		if why := h.inside(90, 20); why != "" {
			t.Fatal(why)
		}
		if strings.Contains(h.m.render(), "\x1b]0;") {
			t.Fatal("a goal's control characters reach the screen")
		}
	}
}

// o does not open an address of Asana's answer that is not Asana's.
func TestAttackGoalPageURL(t *testing.T) {
	t.Parallel()
	var opened []string
	d, _ := seeDeps(t)
	d.OpenURL = func(u string) error { opened = append(opened, u); return nil }
	h := verbsOn(t, seeStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, d)
	h.key(" ", "g", "g", "tab")
	for _, bad := range []string{"https://evil.example/x", "file:///etc/passwd", "javascript:alert(1)", "https://app.asana.com.evil.example/",
		"https://app.asana.com@evil.example/", "http://app.asana.com/0/portfolio/1", "https://app.asana.com/0/a;rm", "https://app.asana.com/0/a\x1b[31m"} {
		h.m.goals.pfs[0].PermalinkURL = bad
		h.m.goals.cursor = 0
		h.key("o")
		if len(opened) != 0 {
			t.Fatalf("%q opened %q", bad, opened)
		}
	}
}
