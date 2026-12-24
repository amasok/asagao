package tui

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// deskLeft is what a choice about the desk led to, that the status does not tell: what the
// next chooser says, the local projects as they are, what hangs on t1, the newest changes.
// The things are told by their names: their gids are made anew each time.
func deskLeft(h *harness) string {
	h.t.Helper()
	var out strings.Builder
	say := func(name, format string, args ...any) {
		fmt.Fprintf(&out, "    %s: "+format+"\n", append([]any{name}, args...)...)
	}
	must := func(err error) {
		h.t.Helper()
		if err != nil {
			h.t.Fatal(err)
		}
	}
	if p := h.m.picker; p != nil {
		var hints []string
		for _, it := range p.items {
			hints = append(hints, it.hint)
		}
		say("it says", "%q %q %q hints %q", p.rows, p.body, p.foot, hints)
	}
	if h.m.prompt.mode == promptNewProject {
		say("a new project", "local %v", h.m.prompt.newProjectLocal)
	}
	ctx, q, st := context.Background(), h.m.deps.App.Query(), storeOf(h.m)
	tasksOf := func(project string) []string {
		ts, err := q.ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: project}, Where: app.WhereLocal})
		must(err)
		var names []string
		for _, t := range ts {
			at := ""
			for _, ms := range t.Memberships {
				at += "@" + ms.SectionName
			}
			names = append(names, fmt.Sprintf("%s%s due %s sending %v", t.Name, at, t.DueOn, t.SendingTo != ""))
		}
		return names
	}
	ps, err := q.DeskProjects(ctx)
	must(err)
	for _, p := range ps {
		ls, err := st.DeskLinksOf(ctx, p.GID)
		must(err)
		var links []string
		for _, l := range ls {
			links = append(links, l.TaskGID+"@"+l.SectionName)
		}
		say("local project", "%q sent %v tasks %q links %q", p.Name, p.Sent, tasksOf(p.GID), links)
	}
	if placed := tasksOf("p1"); len(placed) > 0 {
		say("placed", "%q", placed)
	}
	a, err := q.Anchored(ctx, "t1", 0)
	must(err)
	if !a.Empty() {
		var names, comments []string
		for _, t := range a.Subtasks {
			names = append(names, t.Name)
		}
		for _, c := range a.Comments {
			comments = append(comments, fmt.Sprintf("%s: %s (%s)", c.CreatedBy, c.TextMD, c.SendState()))
		}
		say("on t1", "%q %q", names, comments)
	}
	acts, err := q.DeskActivity(ctx, 0, 3)
	must(err)
	for _, act := range acts {
		say("changed", "%s %s by %s", act.Action, act.Name, act.By)
	}
	return out.String()
}

// deskChoosers are the choosers about the local-only data, about whom a question goes to
// and of the approvals' lane.
func deskChoosers() []chooserCase {
	ctx := context.Background()
	in := func(h *harness, l i18n.Lang, open func(h *harness)) chooserRun {
		h.t.Helper()
		h.m.lang = l
		if h.m.deps.RunEditor == nil {
			h.m.deps.RunEditor = fakeEditor(h.t, func(s string) string { return s })
		}
		open(h)
		return chooserRun{harness: h, more: deskLeft}
	}
	onTask := func(name string, do func(h *harness, t readmodel.TaskSummary)) func(h *harness) {
		return func(h *harness) {
			h.selectTaskNamed(name)
			do(h, *h.m.actionTask())
		}
	}
	const memo = "#123 を直す手順"
	// the local project 作業メモ
	notes := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
				t.Fatal(err)
			}
			deskNotes(t, st)
			h := deskHarness(t, st, 140, 50)
			h.openDeskProject("作業メモ")
			return in(h, l, open)
		}
	}
	send := func(h *harness, t readmodel.TaskSummary) { h.m.openSendDest(t, sendAsana) }
	// the tasks of p1, with local projects beside: 窓口, of several sections, lists t1 and t2
	linked := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			_, st, _, _ := linkHarness(t)
			w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
			w.project("受付")
			last := w.project("倉庫")
			for _, name := range []string{"棚", "床"} {
				w.section(last, name)
			}
			h := deskHarness(t, st, 140, 50)
			h.openScopeOf("p1")
			return in(h, l, open)
		}
	}
	// the list of 窓口 itself
	inLinked := func(missing string, open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h, st, _, _ := linkHarness(t)
			if missing != "" {
				if _, err := st.DeleteGoneTasks(ctx, []string{missing}); err != nil {
					t.Fatal(err)
				}
				h = deskHarness(t, st, 140, 50)
				h.openDeskProject("窓口")
			}
			w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
			w.project("受付")
			last := w.project("倉庫")
			w.section(last, "棚")
			w.section(last, "床")
			return in(h, l, open)
		}
	}
	copied := func(h *harness) { h.run(h.m.startDeskCopy()) }
	// a local-only task placed on p1, whose subtask has a value of its own
	placed := func(comments ...string) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			_, st, plan := placedFieldsHarness(t)
			w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
			sub := w.task(desk.NewTask{ParentGID: plan, Name: "寸法を測る"})
			if _, err := st.DeskSetField(ctx, sub, "pf1", "hi", desk.ByCLI, testNow.Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			for _, c := range comments {
				if _, err := w.d.AddComment(ctx, plan, c); err != nil {
					t.Fatal(err)
				}
			}
			h := deskHarness(t, st, 140, 50)
			h.openScopeOf("p1")
			return in(h, l, onTask("計測の手順を決める", func(h *harness, t readmodel.TaskSummary) { h.run(h.m.startTaskSend(&t, sendAny)) }))
		}
	}
	// the local project 作業メモ, that lists t2, sent to an Asana that keeps what it is asked
	project := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			for _, err := range []error{
				st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "家"}}),
				st.ReplaceTeams(ctx, "w1", []asana.Team{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			p, _ := deskNotes(t, st)
			if _, err := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour)).d.LinkTasks(ctx, []string{"t2"}, p, ""); err != nil {
				t.Fatal(err)
			}
			srv := fakeasana.New(t)
			srv.Me("me", "Me")
			srv.Data("POST /projects", `{"gid":"p77","name":"作業メモ","workspace":{"gid":"w1"}}`)
			srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					fakeasana.WriteData(w, `[]`)
				} else {
					fakeasana.WriteData(w, `{"gid":"s77","name":"x"}`)
				}
			})
			h := deskHarness(t, st, 140, 50)
			api := asana.NewClient(srv.Client())
			api.BaseURL, api.MaxRetries = srv.URL, 0
			goOnline(h.m, &sync.Syncer{API: api, Store: st})
			r := in(h, l, func(h *harness) {
				h.openDeskProject("作業メモ")
				h.run(h.m.startProjectSend(h.m.currentScope()))
				open(h)
			})
			r.more = func(h *harness) string {
				out := deskLeft(h)
				for _, req := range srv.Requests() {
					if req.Method != http.MethodGet {
						out += fmt.Sprintf("    asked: %s %s\n", req.String(), hideMade(strings.TrimSpace(string(req.Body))))
					}
				}
				return out
			}
			return r
		}
	}
	github := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := githubDeskHarnessRepos(t, true, []string{"amasok/asagao", "amasok/web"})
			return in(h, l, open)
		}
	}
	toGitHub := func(steps ...int) func(h *harness) {
		return func(h *harness) {
			h.m.openSendDest(*h.m.actionTask(), sendGitHub)
			for _, i := range append([]int{1}, steps...) {
				h.m.picker.cursor = i
				h.key("enter")
			}
		}
	}
	// the ⌂ tab of t1, on its item i
	anchored := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := anchoredHarness(t)
			h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return strings.Replace(s, "期限切れ", "期限切れでした", 1) })
			return in(h, l, func(h *harness) {
				h.selectTaskNamed("ソファを買う")
				h.openLocal()
				open(h)
			})
		}
	}
	// the newest change of the action, chosen from those of the desk
	act := func(h *harness, action desk.Action, name string) readmodel.DeskActivity {
		h.t.Helper()
		acts, err := h.m.deps.App.Query().DeskActivity(ctx, 0, 0)
		if err != nil {
			h.t.Fatal(err)
		}
		i := slices.IndexFunc(acts, func(a readmodel.DeskActivity) bool { return a.Action == string(action) && a.Name == name })
		if i < 0 {
			h.t.Fatalf("no %s of %s in %+v", action, name, acts)
		}
		return acts[i]
	}
	deskOf := func(h *harness) *app.Desk { return h.m.deps.App.Desk(h.m.deps.Now) }
	move := func(bulk bool, steps ...int) func(h *harness) {
		return func(h *harness) {
			if bulk {
				h.markRows(h.taskGIDNamed(memo), h.taskGIDNamed("来週の発表"))
			} else {
				h.selectTaskNamed(memo)
			}
			h.key("m", "p")
			for _, i := range steps {
				h.m.picker.cursor = i
				h.key("enter")
			}
		}
	}
	moving := func(open func(h *harness)) func(*testing.T, i18n.Lang) chooserRun {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			deskNotes(t, st)
			w := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
			w.project("受付")
			last := w.project("倉庫")
			w.section(last, "棚")
			w.section(last, "床")
			h := deskHarness(t, st, 140, 50)
			h.openDeskProject("作業メモ")
			return in(h, l, open)
		}
	}
	return []chooserCase{
		{"where to send a local task", notes(onTask(memo, send))},
		{"where to send a local task, GitHub too", github(func(h *harness) { h.m.openSendDest(*h.m.actionTask(), sendAny) })},
		{"which GitHub Project to send a local task to", github(func(h *harness) { h.m.openSendDest(*h.m.actionTask(), sendGitHub) })},
		{"the section to send a local task to", notes(onTask(memo, func(h *harness, t readmodel.TaskSummary) { send(h, t); chooseIt(h, 1) }))},
		{"send a local task?", notes(onTask("来週の発表", func(h *harness, t readmodel.TaskSummary) { send(h, t); chooseIt(h, 0) }))},
		{"send a local task with comments?", notes(onTask(memo, func(h *harness, t readmodel.TaskSummary) { send(h, t); chooseIt(h, 1); chooseIt(h, 1) }))},
		{"send a placed task, its subtasks' values too?", placed()},
		{"send a placed task, comments and values too?", placed("調べたこと")},
		{"copy an Asana task to the desk?", linked(func(h *harness) { h.m.selectInList("t3"); copied(h) })},
		{"copy or move an Asana task to the desk?", linked(func(h *harness) {
			syncer, _ := fakeTaskAsana(h.t, storeOf(h.m))
			goOnline(h.m, syncer)
			h.m.selectInList("t3")
			copied(h)
		})},
		{"copy a listed task?", inLinked("", func(h *harness) { h.selectTaskNamed("転居届を出す"); copied(h) })},
		{"take a lost reference off?", inLinked("t2", func(h *harness) { h.selectTaskNamed("転居届を出す"); copied(h) })},
		{"take a reference off?", inLinked("", onTask("転居届を出す", func(h *harness, t readmodel.TaskSummary) {
			sc := h.m.currentScope()
			h.m.confirmUnlink(t, sc.project, sc.name)
		}))},
		{"the local project to list a task in", linked(func(h *harness) { h.m.selectInList("t1"); h.run(h.m.startLink(*h.m.actionTask())) })},
		{"the local project to list the marked in", linked(func(h *harness) { h.markRows("t3", "t4"); h.run(h.m.startLink(*h.m.actionTask())) })},
		{"the section to list a task in", linked(func(h *harness) {
			h.m.selectInList("t1")
			h.run(h.m.startLink(*h.m.actionTask()))
			h.pickLabel("窓口")
		})},
		{"the team of a local project sent", project(func(h *harness) {})},
		{"send a local project?", project(func(h *harness) { chooseIt(h, 1) })},
		{"send a local project, what it lists too?", project(func(h *harness) { chooseIt(h, 0); chooseIt(h, len(h.m.picker.items)-1) })},
		{"delete a local task?", notes(onTask(memo, func(h *harness, t readmodel.TaskSummary) { h.run(h.m.confirmDeskDelete(deskChoice{task: t})) }))},
		{"delete a local project?", notes(func(h *harness) { h.run(h.m.deleteLocalProject()) })},
		{"put a deleted task back?", notes(func(h *harness) {
			for _, name := range []string{memo, "来週の発表"} {
				if _, err := deskOf(h).DeleteTask(ctx, h.taskGIDNamed(name)); err != nil {
					h.t.Fatal(err)
				}
			}
			h.run(h.m.restoreDeskDeleted(act(h, desk.ActionDeleteTask, memo)))
		})},
		{"put a change back?", notes(func(h *harness) {
			for i, name := range []string{memo, "来週の発表"} {
				due := fmt.Sprintf("2026-12-0%d", i+1)
				if _, err := deskOf(h).UpdateTask(ctx, h.taskGIDNamed(name), desk.TaskChanges{DueOn: &due}); err != nil {
					h.t.Fatal(err)
				}
			}
			h.run(h.m.undoChange(act(h, desk.ActionUpdateTask, memo)))
		})},
		{"where to make a project", notes(func(h *harness) { h.run(h.m.chooseNewProjectPlace()) })},
		{"where to make a project, online", notes(func(h *harness) {
			syncer, _ := fakeTaskAsana(h.t, storeOf(h.m))
			goOnline(h.m, syncer)
			h.run(h.m.chooseNewProjectPlace())
		})},
		{"a draft or an issue", github(toGitHub())},
		{"the Status of what is sent to GitHub", github(toGitHub(2))},
		{"send an issue to GitHub?", github(toGitHub(2, 1))},
		{"send a draft to GitHub?", github(toGitHub(0, 0))},
		{"the local project to move to", moving(move(false))},
		{"the local project to move the marked to", moving(move(true))},
		{"the section to move to", moving(move(false, 2))},
		{"the section to move the marked to", moving(move(true, 2))},
		{"send a comment to Asana?", anchored(func(h *harness) { h.key("G", "m") })},
		{"delete what hangs on a task: a subtask?", anchored(func(h *harness) { h.key("g", "j"); h.m.confirmAnchorDelete() })},
		{"delete what hangs on a task: a comment?", func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := anchoredHarness(t)
			for _, c := range []string{"自分のメモ", "もう一つ"} {
				if _, err := deskOf(h).AddComment(ctx, "t1", c); err != nil {
					t.Fatal(err)
				}
			}
			return in(h, l, func(h *harness) {
				h.selectTaskNamed("ソファを買う")
				h.openLocal()
				h.key("G", "k")
				h.m.confirmAnchorDelete()
			})
		}},
		{"delete all that hangs on a task?", func(t *testing.T, l i18n.Lang) chooserRun {
			h, w := anchoredHarness(t)
			w.task(desk.NewTask{Name: "ほかのタスクの下", ParentGID: "t2"})
			return in(h, l, func(h *harness) {
				h.run(h.m.loadTasks())
				data, err := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
				h.send(anchorDeleteAskMsg{gid: "t1", data: data, err: err})
			})
		}},
		{"whom to ask", func(t *testing.T, l i18n.Lang) chooserRun {
			e := newWatch(t, l, settings.KeymapVerbs, 140, true)
			e.watches(1, "claude-code", "app", time.Minute)
			e.watches(2, "codex", "app", 5*time.Minute)
			e.watches(3, "gemini", "docs", 9*time.Minute)
			e.watches(4, "reader", "app", 2*time.Minute, func(w *agentwatch.Watcher) { w.Takes = false })
			e.key("@", "t", "enter")
			return chooserRun{harness: e.harness, more: func(h *harness) string {
				w := h.m.askWin
				if w == nil {
					return "    asks: nobody, the window is closed\n"
				}
				return fmt.Sprintf("    asks: to %v %q lane %q, chosen %v, row %d\n", w.to.to, w.to.w.By, w.to.w.Lane, w.chosen, w.cursor)
			}}
		}},
		{"the lane of the approvals", func(t *testing.T, l i18n.Lang) chooserRun {
			h := laneHarness(t, laneStore(t), "prj-a")
			h.m.lang = l
			h.openApprovals()
			h.key("V", "f")
			return chooserRun{harness: h, more: func(h *harness) string {
				a := h.m.apv
				var opened string
				if a.cursor < len(a.items) {
					opened = a.items[a.cursor].ID
				}
				return fmt.Sprintf("    lane: %+v shows %q, on %q, chosen %d\n", a.filter, shownIDs(h), opened, len(a.picked))
			}}
		}},
	}
}

// chooseIt chooses the i-th item of the chooser open, and runs what it does.
func chooseIt(h *harness, i int) {
	h.t.Helper()
	if h.m.picker == nil || i >= len(h.m.picker.items) {
		h.t.Fatalf("no item %d to choose (%s)", i, h.m.status)
	}
	h.m.picker.cursor = i
	h.key("enter")
}
