package tui

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
)

var updatePromptSnapshot = flag.Bool("update-prompt-snapshot", false, "rewrite testdata/prompt_snapshot.golden")

// promptCase is an input of the snapshot: what opens it, what is typed in it, and how many
// times tab leads to something else.
type promptCase struct {
	name  string
	typed string
	tabs  int
	open  func(t *testing.T, l i18n.Lang) chooserRun
}

// promptsOpened opens each input there is, by its name.
func promptsOpened() []promptCase {
	type opener = func(t *testing.T, l i18n.Lang) chooserRun
	over := func(store func(t *testing.T) *store.Store, open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun { return openedChooser(t, l, store(t), open) }
	}
	on := func(open func(h *harness)) opener { return over(chooserStore, open) }
	// with the local-only data, on t1 of p1
	onDesk := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			deskNotes(t, st)
			h := deskHarness(t, st, 140, 50)
			h.m.lang = l
			h.openScopeOf("p1")
			open(h)
			return chooserRun{harness: h, more: deskLeft}
		}
	}
	online := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			f := &templateFake{gets: map[string]int{}}
			srv := httptest.NewServer(f)
			t.Cleanup(srv.Close)
			r := on(func(h *harness) {
				api := asana.NewClient(srv.Client())
				api.BaseURL, api.MaxRetries = srv.URL, 0
				goOnline(h.m, &sync.Syncer{API: api, Store: storeOf(h.m)})
				open(h)
			})(t, l)
			r.fake = f
			return r
		}
	}
	github := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h, _, _ := newGitHubHarnessWith(t, 140, 50, true)
			h.openGitHubProject("amasok/1")
			h.m.lang = l
			open(h)
			return chooserRun{harness: h}
		}
	}
	text := func(tabs int) opener { // the text field PR of t1, from the window of s
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h := appendHarness(t)
			h.openPlacedDetail("t1", itemCustomField, "PR")
			h.m.lang = l
			h.appendTo("PR")
			h.typeText("前")
			h.key("enter")
			h.key("s")
			for _, r := range h.m.actRows() {
				if r.label == "PR" {
					h.key(r.key)
				}
			}
			for range tabs {
				h.key("tab")
			}
			return chooserRun{harness: h}
		}
	}
	ask := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			a, f := talkAgent(talkAnswer)
			h := verbsOn(t, talkStore(t), l, settings.KeymapVerbs, 140, 50, Deps{Agent: a})
			h.m.status = ""
			open(h)
			return chooserRun{harness: h, more: func(h *harness) string {
				var turns []string
				for _, t := range h.m.askView.turns {
					turns = append(turns, t.question)
				}
				return fmt.Sprintf("    asked: %d times, %q, scope %v\n", f.calls(), turns, h.m.askView.target.scope)
			}}
		}
	}
	last := func(h *harness) { chooseItem(h.m, len(h.m.picker.items)-1) }
	toType := func(h *harness) { h.pickLabel(tDueEnter.In(h.m.lang)) }
	summary := func(h *harness, g string) readmodel.TaskSummary { return h.detailOf(g).TaskSummary }
	return []promptCase{
		{"add a task to a project", "カーテンを買う 明日", 3, onDesk(func(h *harness) { h.key("a") })},
		{"add a task to my tasks", "カーテンを買う", 2, func(t *testing.T, l i18n.Lang) chooserRun {
			st := chooserStore(t)
			h := deskHarness(t, st, 140, 50)
			h.m.lang = l
			h.key("a")
			return chooserRun{harness: h, more: deskLeft}
		}},
		{"add a task to a local project", "カーテンを買う", 1, onDesk(func(h *harness) { h.openDeskProject("作業メモ"); h.key("a") })},
		{"add a subtask", "幅を測る 明日", 2, onDesk(func(h *harness) { h.run(h.m.startSubtask()) })},
		{"add a subtask under a local task", "幅を測る", 1, onDesk(func(h *harness) { h.openDeskProject("作業メモ"); h.run(h.m.startSubtask()) })},
		{"add a local subtask under a task", "幅を測る", 0, onDesk(func(h *harness) { h.run(h.m.openAnchorAdd("t1", "ソファを買う")) })},
		{"comment on a task", "見ました", 1, onDesk(func(h *harness) { h.key("c") })},
		{"comment on a local task", "見ました", 0, onDesk(func(h *harness) { h.openDeskProject("作業メモ"); h.key("c") })},
		{"comment on this computer", "見ました", 0, onDesk(func(h *harness) { h.run(h.m.openAnchorComment("t1", "ソファを買う")) })},
		{"comment on GitHub", "再現しました", 0, func(t *testing.T, l i18n.Lang) chooserRun {
			h := verbsOn(t, detailStore(t), l, settings.KeymapVerbs, 140, 50, Deps{})
			h.openGitHubProject("acme/1")
			h.key("c")
			return chooserRun{harness: h, more: func(h *harness) string {
				var out strings.Builder
				for _, c := range githubComments(h.t, storeOf(h.m)) {
					fmt.Fprintf(&out, "    on GitHub: %s %q\n", c.To(), hideMade(c.Body))
				}
				return out.String()
			}}
		}},
		{"rename a section", "寝具", 0, on(func(h *harness) { h.run(h.m.startRenameSection()) })},
		{"a new section", "寝具", 0, on(func(h *harness) { h.run(h.m.startNewSection()) })},
		{"a due date", "2026-12-25", 0, on(func(h *harness) { h.run(h.m.startDuePrompt(summary(h, "t1"))) })},
		{"a due date awaiting approval", "2026-12-25", 0, func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			agentCall(t, st, tuiApvID, func(ctx context.Context) error {
				return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
			})
			return openedChooser(t, l, st, func(h *harness) { h.run(h.m.startDuePrompt(summary(h, "t1"))) })
		}},
		{"a due date for the marked", "2026-12-25", 0, on(func(h *harness) {
			h.markRows("t1", "t3")
			h.key("s", "s")
			toType(h)
		})},
		{"a start date", "2026-11-18", 0, on(func(h *harness) { h.run(h.m.startStartPrompt(summary(h, "t1"))) })},
		{"a start date for the marked", "2026-11-01", 0, over(bulkFieldStore, func(h *harness) {
			h.m.showBulkStart([]readmodel.TaskSummary{summary(h, "t1"), summary(h, "t2")})
			toType(h)
		})},
		{"a number", "80000", 0, on(func(h *harness) { h.run(h.m.editCustomField(summary(h, "t1"), h.field("pf2"))) })},
		{"a number for the marked", "80000", 0, on(func(h *harness) {
			f := h.field("pf2")
			h.run(h.m.editMarkedField([]readmodel.TaskSummary{summary(h, "t1"), summary(h, "t2")}, []readmodel.CustomFieldView{f}, editField+f.GID))
		})},
		{"a text", "後", 3, text(0)},
		{"a text after another", "後", 2, text(1)},
		{"a new option", "中", 0, func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := setupFieldHarness(t, store.CFEnum)
			h.m.lang = l
			h.run(h.m.startNewOption(summary(h, "t1"), h.field("cf")))
			return chooserRun{harness: h}
		}},
		{"a tag", "急ぎ", 0, on(func(h *harness) { h.run(h.m.startNewTag(summary(h, "t1"))) })},
		{"rename a tag", "急ぎ", 0, on(func(h *harness) {
			h.run(h.m.startRenameTag(readmodel.TagCount{GID: "g1", Name: "買い物", Color: "red", Total: 1}))
		})},
		{"duplicate a task", "ソファを買う 2", 0, on(func(h *harness) { h.run(h.m.startDuplicate()) })},
		{"attach a file", "testdata/attachment.txt", 0, on(func(h *harness) { h.m.deps.CacheDir = h.t.TempDir(); h.run(h.m.startAttach()) })},
		{"a new project", "引っ越し", 0, online(func(h *harness) { h.m.desk.on = false; h.run(h.m.startNewProject()) })},
		{"a new project in Asana", "引っ越し", 0, onDesk(func(h *harness) { h.run(h.m.startNewProjectAt(false)) })},
		{"a new local project", "引っ越し", 0, onDesk(func(h *harness) { h.run(h.m.startNewProjectAt(true)) })},
		{"a project from a template", "引っ越し", 0, online(func(h *harness) {
			h.run(h.m.startProjectFromTemplate())
			if h.m.prompt.mode == promptNone {
				chooseItem(h.m, 0)
			}
		})},
		{"duplicate a project", "引っ越し", 0, online(func(h *harness) { h.run(h.m.startDuplicateProject()) })},
		{"search a task to wait for", "契約", 0, on(func(h *harness) { h.run(h.m.startDependencySearch(summary(h, "t1"), false)) })},
		{"search a task to block", "契約", 0, on(func(h *harness) { h.run(h.m.startDependencySearch(summary(h, "t1"), true)) })},
		{"record time", "1h30m 昨日", 0, on(func(h *harness) {
			h.run(h.m.loadTimeEntries(summary(h, "t1"), false))
			chooseItem(h.m, 0)
		})},
		{"change a time entry", "45m 2026-11-12", 0, on(func(h *harness) {
			h.run(h.m.loadTimeEntries(summary(h, "t1"), false))
			h.run(h.m.startTimeEdit(*h.m.selectedTask(), "te1"))
		})},
		{"link a pull request to the task selected", "o/r#7", 0, on(func(h *harness) {
			h.m.selectInList("t2")
			h.run(h.m.loadDetail("t2"))
			h.run(h.m.startLinkPull())
		})},
		{"link a pull request to the task shown", "o/r#7", 0, on(func(h *harness) {
			h.m.selectInList("t2")
			h.run(h.m.loadDetail("t2"))
			h.key("enter")
			h.showTab(tabPulls)
			if !h.reachItem(itemAddPull) {
				h.t.Fatal("no row to link one")
			}
			h.key("enter")
		})},
		{"a number of an item of GitHub", "5", 0, github(func(h *harness) {
			h.m.selectInList("gh:PVTI_1")
			h.byName("edit_fields")
			last(h)
		})},
		{"a number of marked items of GitHub", "8", 0, github(func(h *harness) {
			h.markRows("gh:PVTI_1", "gh:PVTI_4")
			h.byName("edit_fields")
			last(h)
		})},
		{"ask in your own words", "順番は？", 2, ask(func(h *harness) { h.key("@", "@") })},
		{"go on with a conversation", "もう少し詳しく", 1, ask(func(h *harness) { h.run(h.m.openAskWindow(h.askLogin(), "")); h.run(h.m.typeQuestion(askGoOnKey, "")) })},
		{"the name of a view again", " 今週 ", 0, func(t *testing.T, l i18n.Lang) chooserRun {
			h := viewsHarness(t, viewsStore(t), viewsFile(t, readmodel.SavedView{Project: "1001", Name: "全部", Status: "all"}))
			h.m.lang = l
			h.send(viewSavedMsg{project: "1001", name: "全部", kind: viewSaveNew, err: errors.New("there is one")})
			return chooserRun{harness: h}
		}},
	}
}

// promptNames are the names of every input (the promptName constants), but promptNone.
func promptNames(t *testing.T) []promptName {
	t.Helper()
	var out []promptName
	_, files := tuiFiles(t)
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			v, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := v.Type.(*ast.Ident); !ok || typ.Name != "promptName" || len(v.Values) != 1 {
				return true
			}
			s, err := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			if k := promptName(s); k != promptNone {
				if slices.Contains(out, k) {
					t.Fatalf("two inputs are named %q", k)
				}
				out = append(out, k)
			}
			return true
		})
	}
	if len(out) < 20 {
		t.Fatalf("only %d inputs found", len(out))
	}
	return out
}

// askLogin is what @ asks about on the task selected.
func (h *harness) askLogin() askTarget {
	h.key("@")
	w := h.m.askWin
	h.m.askWin = nil
	return w.target
}

// typeOver types s in the input open, in the place of what it has.
func (h *harness) typeOver(s string) {
	h.m.prompt.input.SetValue("")
	h.typeText(s)
}

// Every input looks as it did, in both languages; what is typed leads where it did, and so
// do nothing typed, esc and tab (Issue #386).
func TestPromptSnapshot(t *testing.T) {
	t.Parallel()
	cases := promptsOpened()
	outs, seen := make([]string, len(cases)), make([]promptName, len(cases))
	t.Run("each", func(t *testing.T) {
		for i, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				var out strings.Builder
				open := func(l i18n.Lang) chooserRun {
					t.Helper()
					r := c.open(t, l)
					if r.m.prompt.mode == promptNone {
						t.Fatalf("nothing opened (%s)", r.m.status)
					}
					return r
				}
				look := func(r chooserRun) {
					r.send(tea.WindowSizeMsg{Width: 100, Height: 30})
					for _, l := range strings.Split(r.screen(), "\n") {
						fmt.Fprintf(&out, "|%s\n", strings.TrimRight(l, " "))
					}
				}
				after := func(r chooserRun) {
					out.WriteString(r.after())
					if r.m.bulkAsk != nil {
						r.key("y")
						fmt.Fprintf(&out, "-> y\n%s", r.after())
					}
				}
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					r := open(l)
					fmt.Fprintf(&out, "== %s (%v)\n", c.name, l)
					look(r)
				}
				r := open(i18n.Ja)
				seen[i] = r.m.prompt.mode
				was := r.m.prompt.input.Value()
				r.typeOver(c.typed)
				r.key("enter")
				fmt.Fprintf(&out, "-> %q\n", c.typed)
				after(r)

				r = open(i18n.Ja)
				r.typeOver("")
				r.key("enter")
				out.WriteString("-> nothing typed\n")
				after(r)
				if was != "" {
					r = open(i18n.Ja)
					r.key("enter")
					fmt.Fprintf(&out, "-> as it was, %q\n", was)
					after(r)
				}

				r = open(i18n.Ja)
				r.typeOver(c.typed)
				for r.m.prompt.mode != promptNone {
					r.key("esc")
					fmt.Fprintf(&out, "-> esc\n%s", r.after())
				}
				for n := range c.tabs {
					r = open(i18n.Ja)
					r.typeOver(c.typed)
					for range n + 1 {
						r.key("tab")
					}
					fmt.Fprintf(&out, "-> tab %d\n", n+1)
					look(r)
					r.key("enter")
					after(r)
				}
				r = open(i18n.Ja)
				r.typeOver(c.typed)
				r.send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
				fmt.Fprintf(&out, "-> shift+tab\n%s", r.after())
				outs[i] = out.String()
			})
		}
	})
	if t.Failed() {
		return
	}
	for _, k := range promptNames(t) {
		if !slices.Contains(seen, k) {
			t.Errorf("the input %q is not opened", k)
		}
	}
	got, path := strings.Join(outs, ""), filepath.Join("testdata", "prompt_snapshot.golden")
	if *updatePromptSnapshot {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := range min(len(gl), len(wl)) {
		if gl[i] != wl[i] {
			t.Fatalf("an input changed (-update-prompt-snapshot rewrites it), line %d:\n got %s\nwant %s", i+1, gl[i], wl[i])
		}
	}
	if len(gl) != len(wl) {
		t.Fatalf("%d lines, want %d", len(gl), len(wl))
	}
}
