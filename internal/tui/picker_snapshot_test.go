package tui

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
)

var updatePickerSnapshot = flag.Bool("update-picker-snapshot", false, "rewrite testdata/picker_snapshot.golden")

// chooserRun is a chooser opened on a store of its own, and what it reached outside: the
// pages opened, the texts edited, what was posted to the fake Asana.
type chooserRun struct {
	*harness
	seen *[]string
	fake *templateFake
	more func(h *harness) string // what else is told of where a choice led (nil: nothing)
}

// chooserCase is a chooser of the snapshot: its name, and what opens it.
type chooserCase struct {
	name string
	open func(t *testing.T, l i18n.Lang) chooserRun
}

// openedChooser opens the TUI over st, on t1 of the project p1, and then the chooser.
func openedChooser(t *testing.T, l i18n.Lang, st *store.Store, open func(h *harness)) chooserRun {
	t.Helper()
	var seen []string
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lang: l, BackupDir: t.TempDir(),
		OpenURL: func(u string) error { seen = append(seen, "browser "+u); return nil },
		CopyText: func(_ context.Context, s string) (string, error) {
			seen = append(seen, "copied "+s)
			return "copy", nil
		},
		RunEditor: fakeEditor(t, func(s string) string {
			seen = append(seen, "editor "+s)
			return s
		}),
		Searches: savedSearchFile(t, readmodel.SavedSearch{Name: "今週", DueBefore: "+7d"}, readmodel.SavedSearch{Name: "契約", Query: "契約"}),
	})
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 50})
	h.run(h.m.Init())
	h.key("h")
	h.openScopeOf("p1")
	if h.selected() != "t1" {
		t.Fatalf("on %q, not t1", h.selected())
	}
	open(h)
	return chooserRun{harness: h, seen: &seen}
}

// chooserStore is a store with what the choosers are about.
func chooserStore(t *testing.T) *store.Store {
	t.Helper()
	st, ctx := fixtureStore(t), context.Background()
	addFixtureExtras(t, st)
	keepTUIPull(t, st)
	me := &asana.Ref{GID: "me", Name: "Me"}
	for _, err := range []error{
		st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "家"}}),
		st.ReplaceStories(ctx, "t1", []asana.Story{{GID: "c-me", Type: "comment", Text: "自分の文", CreatedBy: me, CreatedAt: testNow}}, testNow),
		st.ReplaceAttachments(ctx, "t1", []asana.Attachment{{GID: "a1", Name: "見積.pdf"}, {GID: "a2", Name: "図面.pdf"}}),
		st.ReplaceProjectCustomTypes(ctx, "p1", []asana.CustomType{{GID: "ct1", Name: "バグ", StatusOptions: []asana.CustomTypeStatusOption{
			{GID: "cs1", Name: "対応中", CompletionState: "Incomplete"}, {GID: "cs2", Name: "修正済み", CompletionState: "Complete"}}}}),
		st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, true)),
		st.ReplaceTimeEntries(ctx, "t1", []asana.TimeEntry{{GID: "te1", DurationMinutes: 30, EnteredOn: "2026-11-10", Assignee: me}}, testNow),
		st.UpsertTasks(ctx, []asana.Task{{GID: "t6", Name: "見積の承認", ResourceSubtype: "approval", ApprovalStatus: "pending", Assignee: me}}),
		st.ReplaceDependencies(ctx, "t1", []asana.TaskRef{{GID: "t2", Name: "転居届を出す"}}, []asana.TaskRef{{GID: "t3", Name: "電気の契約"}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// detailOf is the task g as the detail has it.
func (h *harness) detailOf(g string) readmodel.TaskDetail {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), g)
	if err != nil {
		h.t.Fatal(err)
	}
	return *d
}

// choosing reports whether the chooser open has these items, by their labels, and no other.
func (h *harness) choosing(labels ...string) bool {
	return h.m.picker != nil && slices.EqualFunc(h.m.picker.items, labels, func(it pickerItem, label string) bool { return it.label == label })
}

// titled reports whether the chooser open has the title t, whatever is said in it: of
// which task, for how many.
func (h *harness) titled(t i18n.Text) bool {
	if h.m.picker == nil {
		return false
	}
	words := titleBlank.Split(t.In(h.m.lang), -1)
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile("^" + strings.Join(words, ".*") + "$").MatchString(h.m.picker.title)
}

// titleBlank is where a title says something of its own.
var titleBlank = regexp.MustCompile(`%(\[\d+\])?[a-z]`)

// chooseItem chooses the i-th item of the chooser open, as enter does.
func chooseItem(m *Model, i int) {
	m.picker.cursor = i
	m.handlePickerKey(tea.KeyPressMsg{Code: tea.KeyEnter})
}

// choosersOpened opens each chooser the snapshot has, by its name.
func choosersOpened() []chooserCase {
	type opener = func(t *testing.T, l i18n.Lang) chooserRun
	on := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun { return openedChooser(t, l, chooserStore(t), open) }
	}
	inDetail := func(open func(h *harness, d *readmodel.TaskDetail)) opener {
		return on(func(h *harness) {
			h.key("enter")
			if !h.m.inDetail() || h.m.detail.task.GID != "t1" {
				h.t.Fatal("not in the detail of t1")
			}
			open(h, h.m.detail.task)
		})
	}
	online := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			f := &templateFake{gets: map[string]int{}}
			srv := httptest.NewServer(f)
			t.Cleanup(srv.Close)
			st := chooserStore(t)
			r := openedChooser(t, l, st, func(h *harness) {
				api := asana.NewClient(srv.Client())
				api.BaseURL, api.MaxRetries = srv.URL, 0
				goOnline(h.m, &sync.Syncer{API: api, Store: st})
				open(h)
			})
			r.fake = f
			return r
		}
	}
	tag := func(h *harness) readmodel.TagCount {
		h.m.list.tagFilters = []namedGID{{gid: "g1", name: "買い物"}, {gid: "g2", name: "手続き系"}}
		return readmodel.TagCount{GID: "g1", Name: "買い物", Color: "red", Total: 1}
	}
	timeOf := func(h *harness, i ...int) {
		h.run(h.m.loadTimeEntries(h.detailOf("t1").TaskSummary, false))
		for _, i := range i {
			chooseItem(h.m, i)
		}
	}
	// what is over another store than chooserStore
	over := func(store func(t *testing.T) *store.Store, open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun { return openedChooser(t, l, store(t), open) }
	}
	inDesk := func(h *harness, l i18n.Lang, open func(h *harness)) chooserRun {
		h.m.lang = l
		open(h)
		return chooserRun{harness: h}
	}
	notes := func(open func(h *harness, memo string)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			_, _, memo := assigneeDesk(t, st)
			h := deskHarness(t, st, 140, 50)
			h.openDeskProject("調べもの")
			return inDesk(h, l, func(h *harness) { open(h, memo) })
		}
	}
	// the calendar of p1, on a day of two tasks
	twoThatDay := func(t *testing.T) *store.Store {
		st := chooserStore(t)
		p1, s2 := &asana.Ref{GID: "p1"}, &asana.Ref{GID: "s2"}
		if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "t4", Name: "ガスの契約", DueOn: "2026-11-20",
			Assignee: &asana.Ref{GID: "u2", Name: "Partner"}, Memberships: []asana.Membership{{Project: p1, Section: s2}}}}); err != nil {
			t.Fatal(err)
		}
		return st
	}
	onDay := func(h *harness) {
		h.m.mode, h.m.cal.day = viewCalendar, time.Date(2026, 11, 20, 0, 0, 0, 0, testNow.Location())
		h.run(h.m.loadTasks())
		if n := len(h.m.cal.tasks["2026-11-20"]); n != 2 {
			h.t.Fatalf("%d tasks that day", n)
		}
	}
	// the chooser of フィールドを編集 for the marked tasks, and value chosen in it
	editing := func(h *harness, value string, marked ...string) {
		h.markRows(marked...)
		h.byName("edit_fields")
		h.chooseValue(value)
	}
	tagged := func(h *harness, name string) int {
		return slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.label == name })
	}
	followedStore := func(t *testing.T) *store.Store {
		st := chooserStore(t)
		if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "t1", Name: "ソファを買う", Followers: []asana.Ref{{GID: "u2", Name: "Partner"}},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
			t.Fatal(err)
		}
		return st
	}
	grouped := func(by string, open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun { return inDesk(nestedHarness(t, by), l, open) }
	}
	items := func(open func(h *harness)) opener {
		return func(t *testing.T, l i18n.Lang) chooserRun {
			h, _, _ := newGitHubHarnessWith(t, 140, 50, true)
			h.openGitHubProject("amasok/1")
			return inDesk(h, l, open)
		}
	}
	options := []readmodel.FieldOption{{FieldGID: "cf", FieldName: "作業ステータス", Option: "未着手", Tasks: 1},
		{FieldGID: "cf", FieldName: "作業ステータス", Option: "進行中", Tasks: 2}, {FieldGID: "f2", FieldName: "優先度", Option: "高", Tasks: 1}}
	narrowed := func(h *harness) {
		h.m.list.fieldFilters = []fieldFilter{{field: "f2", fieldName: "優先度", value: "高"}, {field: "cf", fieldName: "作業ステータス", value: "進行中"}}
	}
	return append([]chooserCase{
		{"a section", on(func(h *harness) { h.m.openSectionPicker() })},
		{"a section for the marked", on(func(h *harness) { h.markRows("t1", "t2", "t4"); h.key("m", "m") })},
		{"a local section for the marked", func(t *testing.T, l i18n.Lang) chooserRun {
			h, _, _, _ := linkHarness(t)
			return inDesk(h, l, func(h *harness) { h.markRows("t1", "t2"); h.key("m", "m") })
		}},
		{"a section of my tasks", over(func(t *testing.T) *store.Store {
			st, ctx := chooserStore(t), context.Background()
			if err := st.ReplaceMyTaskSections(ctx, "w1", []asana.Section{{GID: "m1", Name: "今日やる"}, {GID: "m2", Name: "あとで"}}); err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", Assignee: &asana.Ref{GID: "me", Name: "Me"},
				Workspace: &asana.Ref{GID: "w1"}, AssigneeSection: model.OptionalRef{Set: true, Ref: &asana.Ref{GID: "m2"}},
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
				t.Fatal(err)
			}
			return st
		}, func(h *harness) { h.m.openMySectionPicker(h.detailOf("t1").TaskSummary) })},
		{"an assignee", on(func(h *harness) { h.run(h.m.openAssigneePicker()) })},
		{"an assignee for the marked", on(func(h *harness) { h.markRows("t1", "t4"); h.key("s", "a") })},
		{"a local assignee", notes(func(h *harness, memo string) { h.m.selectInList(memo); h.run(h.m.openAssigneePicker()) })},
		{"a local assignee for the marked", notes(func(h *harness, memo string) {
			spec := h.taskGIDNamed("仕様を確かめる")
			h.markRows(spec, memo)
			h.key("s", "a")
		})},
		{"a due date", on(func(h *harness) { h.run(h.m.openDuePicker()) })},
		{"a due date for the marked", on(func(h *harness) { h.markRows("t1", "t3"); h.key("s", "s") })},
		{"a start date", on(func(h *harness) { h.run(h.m.openStartPicker(h.detailOf("t1"))) })},
		{"the value of a field", over(groupingStore, func(h *harness) { h.m.showFieldPicker(h.detailOf("t1").TaskSummary, h.field("cf")) })},
		{"the value of a field, or a new one", func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := setupFieldHarness(t, store.CFEnum)
			h.m.lang = l
			h.m.showFieldPicker(h.detailOf("t1").TaskSummary, h.field("cf"))
			return chooserRun{harness: h}
		}},
		{"a parent", on(func(h *harness) { h.run(h.m.openParentPicker()) })},
		{"a parent, or none", over(func(t *testing.T) *store.Store {
			st := chooserStore(t)
			if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "t1", Name: "ソファを買う", Parent: &asana.Ref{GID: "t2", Name: "転居届を出す"},
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
				t.Fatal(err)
			}
			return st
		}, func(h *harness) { h.run(h.m.openParentPicker()) })},
		{"the time entries", on(func(h *harness) { timeOf(h) })},
		{"what a local task waits for", notes(func(h *harness, _ string) { h.run(h.m.openDepsFilter()) })},
		{"the field to narrow by", over(groupingStore, func(h *harness) { h.run(h.m.openFieldOf()) })},
		{"what to group by", over(groupingStore, func(h *harness) { h.run(h.m.openGroupByPicker()) })},
		{"what to group by inside", over(groupingStore, func(h *harness) { h.run(h.m.openGroupByPicker()); chooseItem(h.m, 0) })},
		{"what to group a local project by", notes(func(h *harness, _ string) { h.run(h.m.openGroupByPicker()) })},
		{"what to group a GitHub Project by", func(t *testing.T, l i18n.Lang) chooserRun {
			h, _, _ := newGitHubHarness(t, 140, 50)
			h.openGitHubProject("amasok/1")
			return inDesk(h, l, func(h *harness) { h.run(h.m.openGroupByPicker()) })
		}},
		{"the tasks of a day", over(twoThatDay, func(h *harness) { onDay(h); h.m.openDayPicker() })},
		{"the task of a day to move", over(twoThatDay, func(h *harness) { onDay(h); h.run(h.m.pickDayMove()) })},
		{"the attachments", online(func(h *harness) { // (which one is told by what is asked of Asana)
			d := h.detailOf("t1")
			h.run(h.m.openAttachments(&d))
		})},
		{"what to copy", over(func(t *testing.T) *store.Store {
			st := chooserStore(t)
			if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: copyTaskGID, Name: "見積もり [v2]", PermalinkURL: copyTaskURL,
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}}}); err != nil {
				t.Fatal(err)
			}
			return st
		}, func(h *harness) { h.m.selectInList(copyTaskGID); h.run(h.m.openCopyMenu()) })},
		{"what to copy, without a URL", on(func(h *harness) { h.run(h.m.openCopyMenu()) })},
		{"the type of a task", on(func(h *harness) { h.m.openSubtypePicker(h.detailOf("t1")) })},
		{"the status of a custom type", on(func(h *harness) {
			h.m.openSubtypePicker(h.detailOf("t1"))
			h.pickLabel("バグ")
			h.m.openCustomStatusPicker(h.detailOf("t1"))
		})},
		{"the status of an approval", on(func(h *harness) { h.m.openApprovalPicker(h.detailOf("t6").TaskSummary) })},
		{"a task waited for", inDetail(func(h *harness, d *readmodel.TaskDetail) {
			h.m.openDependencyActions(d.TaskSummary, d.Dependencies[0], false)
		})},
		{"a task that waits", inDetail(func(h *harness, d *readmodel.TaskDetail) {
			h.m.openDependencyActions(d.TaskSummary, d.Dependents[0], true)
		})},
		{"a task to wait for", on(func(h *harness) { h.run(h.m.openDependencyTargets(h.detailOf("t1").TaskSummary, false, "")) })},
		{"a task to block, searched", on(func(h *harness) {
			h.run(h.m.openDependencyTargets(h.detailOf("t1").TaskSummary, true, "契約"))
		})},
		{"a comment", inDetail(func(h *harness, d *readmodel.TaskDetail) { h.m.openCommentActions(d.Stories[0]) })},
		{"an attachment", inDetail(func(h *harness, d *readmodel.TaskDetail) { h.m.openAttachmentActions(d.Attachments[1]) })},
		{"delete a comment?", inDetail(func(h *harness, d *readmodel.TaskDetail) { h.m.confirmDeleteItem(d, "delete-comment", "c-me") })},
		{"delete an attachment?", inDetail(func(h *harness, d *readmodel.TaskDetail) { h.m.confirmDeleteItem(d, "delete-attachment", "a2") })},
		{"clear a detached value?", func(t *testing.T, l i18n.Lang) chooserRun {
			h, st, plan := placedFieldsHarness(t)
			h.m.lang = l
			if err := st.ReplaceProjectCustomFields(context.Background(), "p1", placedFieldSettings(false, false)[:0]); err != nil {
				t.Fatal(err)
			}
			h.run(h.m.loadTasks())
			h.openPlacedDetail(plan, itemDetachedField, "優先度")
			h.key("enter")
			return chooserRun{harness: h}
		}},
		{"unlink a pull request?", inDetail(func(h *harness, _ *readmodel.TaskDetail) {
			h.showTab(tabPulls)
			if !h.reachItem(itemPull) {
				h.t.Fatal("no pull request")
			}
			h.key("d")
		})},
		{"delete a brief?", func(t *testing.T, l i18n.Lang) chooserRun {
			h := overviewHarness(t, briefStoreWith(t, &asana.ProjectBrief{GID: "b1", Title: "目的", Text: "年内"}), func(s string) string { return s })
			h.m.lang = l
			h.do("overview")
			h.m.confirmDeleteBrief()
			return chooserRun{harness: h}
		}},
		{"delete a task?", on(func(h *harness) { h.run(h.m.confirmDeleteTask()) })},
		{"delete an Asana subtask?", on(func(h *harness) {
			d := h.detailOf("t2")
			h.m.updateLocalLink(linkAskMsg{task: d.TaskSummary, plan: readmodel.DeletePlan{Name: d.Name}})
		})},
		{"delete a section?", func(t *testing.T, l i18n.Lang) chooserRun {
			st := chooserStore(t)
			if err := st.ReplaceSections(context.Background(), "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}, {GID: "s3", Name: "保留"}}); err != nil {
				t.Fatal(err)
			}
			return openedChooser(t, l, st, func(h *harness) {
				h.key("v", "v") // (an empty section is a column of the board)
				if !h.m.boardActive() {
					h.t.Fatal("no board")
				}
				h.m.board.col = 2
				h.m.confirmDeleteSection()
			})
		}},
		{"the tags", on(func(h *harness) { h.run(h.m.openTagManager()) })},
		{"a tag", on(func(h *harness) { h.m.openTagActions(tag(h)) })},
		{"the color of a tag", on(func(h *harness) { h.m.openTagActions(tag(h)); chooseItem(h.m, 1) })},
		{"delete a tag?", on(func(h *harness) { h.m.openTagActions(tag(h)); chooseItem(h.m, 2) })},
		{"a time entry", on(func(h *harness) { timeOf(h, 1) })},
		{"delete a time entry?", on(func(h *harness) { timeOf(h, 1, 1) })},
		{"a pull request", inDetail(func(h *harness, _ *readmodel.TaskDetail) { h.m.openPullActions(0) })},
		{"a pull request to link again", func(t *testing.T, l i18n.Lang) chooserRun {
			st := chooserStore(t)
			if err := st.SetPullLink(context.Background(), readmodel.ManualLink{Pull: "gh:PR_7", Task: "t1", Actor: "mcp:claude", Agent: true, Remove: true}, testNow); err != nil {
				t.Fatal(err)
			}
			return openedChooser(t, l, st, func(h *harness) { h.key("enter"); h.m.openPullsRemoved() })
		}},
		{"take a field off a project?", on(func(h *harness) {
			h.run(h.m.loadProjectFields("p1"))
			chooseItem(h.m, slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return strings.HasSuffix(it.label, "見積") }))
		})},
		{"archive a project?", online(func(h *harness) { h.m.confirmArchive() })},
		{"archive a local project?", func(t *testing.T, l i18n.Lang) chooserRun {
			st := fixtureStore(t)
			p := newDeskWriter(t, st, "mcp:claude-code", testNow).project("作業メモ")
			h := deskHarness(t, st, 140, 50)
			h.m.lang = l
			h.openScopeOf(p)
			h.m.confirmArchive()
			return chooserRun{harness: h}
		}},
		{"reset?", on(func(h *harness) {
			if err := storeOf(h.m).UpdateTaskLocal(context.Background(), "t1", map[string]any{"name": "変えた"}, testNow); err != nil {
				h.t.Fatal(err)
			}
			h.run(h.m.startReset())
		})},
		{"delete a view?", func(t *testing.T, l i18n.Lang) chooserRun {
			h := viewsHarness(t, viewsStore(t), viewsFile(t, readmodel.SavedView{Project: "1001", Name: "A", Mode: "board"},
				readmodel.SavedView{Project: "1001", Name: "B", Status: "all"}))
			h.m.lang = l
			h.toViewFrame("B")
			h.key("d")
			return chooserRun{harness: h}
		}},
		{"the team of a new project", online(func(h *harness) {
			h.send(teamChoiceMsg{name: "新規", teams: []readmodel.TeamView{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}})
		})},
		{"a task template", online(func(h *harness) { h.run(h.m.startTaskFromTemplate()) })},
		{"a project template", online(func(h *harness) { h.run(h.m.startProjectFromTemplate()) })},
		{"a saved search", on(func(h *harness) { h.savedSearches() })},
		{"a saved search, one shown", on(func(h *harness) { h.savedSearches(); h.pickLabel("今週"); h.savedSearches() })},
		{"the fields of a task", over(bulkFieldStore, func(h *harness) { h.byName("edit_fields") })},
		{"the fields of the marked", over(bulkFieldStore, func(h *harness) { h.markRows("t1", "t2"); h.byName("edit_fields") })},
		{"completed or not", on(func(h *harness) { h.m.showDonePicker(h.detailOf("t1").TaskSummary, nil) })},
		{"completed or not, for the marked", over(bulkFieldStore, func(h *harness) { editing(h, editDone, "t1", "t2") })},
		{"a start date for the marked", over(bulkFieldStore, func(h *harness) { editing(h, editStart, "t1", "t2") })},
		{"a tag for the marked", on(func(h *harness) { editing(h, editTags, "t1", "t2") })},
		{"add or take off a tag", on(func(h *harness) { editing(h, editTags, "t1", "t2"); chooseItem(h.m, tagged(h, "買い物")) })},
		{"a follower for the marked", over(followedStore, func(h *harness) { h.markRows("t1", "t2"); h.run(h.m.bulkFollowers()) })},
		{"add or take off a follower", over(followedStore, func(h *harness) {
			h.markRows("t1", "t2")
			h.run(h.m.bulkFollowers())
			chooseItem(h.m, tagged(h, "Partner"))
		})},
		{"the value of a field for the marked", over(bulkFieldStore, func(h *harness) { editing(h, editField+"cf", "t1", "t2") })},
		{"the values of a field for the marked", over(bulkFieldStore, func(h *harness) { editing(h, editField+"lb", "t1", "t2") })},
		{"the values of a field for the marked, two put on", over(bulkFieldStore, func(h *harness) {
			editing(h, editField+"lb", "t1", "t2")
			chooseItem(h.m, 2)
			chooseItem(h.m, 0)
		})},
		{"delete the marked?", on(func(h *harness) { h.markRows("t1", "t4"); h.key("d") })},
		{"delete marked local tasks?", notes(func(h *harness, memo string) {
			h.markRows(h.taskGIDNamed("仕様を確かめる"), memo)
			h.key("d")
		})},
		{"the group to move to", grouped("field:cf", func(h *harness) { h.m.selectInList("t1"); h.key("m", "m") })},
		{"the group to move the marked to", grouped("field:cf", func(h *harness) { h.markRows("t1", "t2"); h.key("m", "m") })},
		{"the axis to move along", grouped("assignee,field:cf", func(h *harness) { h.m.selectInList("t1"); h.key("m", "m") })},
		{"the axis to move the marked along", grouped("assignee,field:cf", func(h *harness) { h.markRows("t1", "t2"); h.key("m", "m") })},
		{"the group to move an item of GitHub to", items(func(h *harness) { h.m.selectInList("gh:PVTI_1"); h.key("m", "m") })},
		{"the group to move marked items of GitHub to", items(func(h *harness) { h.markRows("gh:PVTI_1", "gh:PVTI_4"); h.key("m", "m") })},
		{"the fields of an item of GitHub", items(func(h *harness) { h.m.selectInList("gh:PVTI_1"); h.byName("edit_fields") })},
		{"the fields of marked items of GitHub", items(func(h *harness) { h.markRows("gh:PVTI_1", "gh:PVTI_4"); h.byName("edit_fields") })},
		{"the status of an item of GitHub", items(func(h *harness) { h.m.selectInList("gh:PVTI_1"); h.byName("edit_fields"); chooseItem(h.m, 0) })},
		{"the iteration of marked items of GitHub", items(func(h *harness) {
			h.markRows("gh:PVTI_1", "gh:PVTI_4")
			h.byName("edit_fields")
			chooseItem(h.m, 1)
		})},
		{"the tags of a task", on(func(h *harness) { h.run(h.m.openTagEditor()) })},
		{"the tags of a task, from the window of s", on(func(h *harness) { h.key("s"); h.run(h.m.openTagEditor()) })},
		{"the followers of a task", over(followedStore, func(h *harness) { h.run(h.m.openFollowers()) })},
		{"the projects of a task", over(func(t *testing.T) *store.Store {
			st := chooserStore(t)
			if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト", Members: []asana.Ref{{GID: "me"}}},
				{GID: "p2", Name: "旅行", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
				t.Fatal(err)
			}
			return st
		}, func(h *harness) { h.run(h.m.openProjects()) })},
		{"the members of a project", online(func(h *harness) { h.run(h.m.openMembers()) })},
		{"the fields of a project", on(func(h *harness) { h.run(h.m.loadProjectFields("p1")) })},
		{"the values of a field", over(bulkFieldStore, func(h *harness) { h.m.showFieldPicker(h.detailOf("t1").TaskSummary, h.field("lb")) })},
		{"the values of a field, or a new one", func(t *testing.T, l i18n.Lang) chooserRun {
			h, _ := setupFieldHarness(t, store.CFMultiEnum)
			h.m.lang = l
			h.m.showFieldPicker(h.detailOf("t1").TaskSummary, h.field("cf"))
			return chooserRun{harness: h}
		}},
		{"the tags to narrow by", on(func(h *harness) { h.run(h.m.openTagPicker()) })},
		{"the tags to narrow by, two put on", on(func(h *harness) { tag(h); h.run(h.m.openTagPicker()) })},
		{"the values to narrow by", over(groupingStore, func(h *harness) { narrowed(h); h.m.showFieldFilterPickerOf(options, "") })},
		{"the values of one field to narrow by", over(groupingStore, func(h *harness) { narrowed(h); h.m.showFieldFilterPickerOf(options[:2], "cf") })},
		{"the people to narrow by", on(func(h *harness) { h.run(h.m.openAssigneeFilterPicker()) })},
		{"the people to narrow by, one put on", on(func(h *harness) {
			h.m.list.assigneeFilters = []namedGID{{gid: "u2", name: "Partner"}}
			h.run(h.m.openAssigneeFilterPicker())
		})},
		{"what cards show", over(cardFieldStore, func(h *harness) { h.key("v", "v"); h.key("v", "p") })},
		{"what cards show, chosen, a width set", over(cardFieldStore, func(h *harness) {
			h.key("v", "v")
			h.m.board.colW = 30
			h.key("v", "p")
			h.cursorToCardField("due")
			h.key("enter")
		})},
		{"what cards show, in a view", func(t *testing.T, l i18n.Lang) chooserRun {
			h := viewsHarness(t, viewsStore(t), viewsFile(t, readmodel.SavedView{Project: "1001", Name: "全部", Status: "all"}))
			return inDesk(h, l, func(h *harness) { h.key("1"); h.key("v", "p") })
		}},
		{"what cards show, in a view of its own", func(t *testing.T, l i18n.Lang) chooserRun {
			h := viewsHarness(t, viewsStore(t), viewsFile(t, readmodel.SavedView{Project: "1001", Name: "全部", Status: "all"}))
			return inDesk(h, l, func(h *harness) {
				h.key("1")
				h.key("v", "p")
				h.cursorToCardField(cardFieldsOwnView)
				h.key("enter")
			})
		}},
	}, deskChoosers()...)
}

// keepOpen are the choosers that stay open when something is chosen, to choose more: space
// chooses there too.
var keepOpen = []string{
	"the values of a field for the marked", "the values of a field for the marked, two put on",
	"the tags of a task", "the tags of a task, from the window of s", "the followers of a task", "the projects of a task",
	"the members of a project", "the fields of a project", "the values of a field", "the values of a field, or a new one",
	"the tags to narrow by", "the tags to narrow by, two put on", "the values to narrow by", "the values of one field to narrow by",
	"the people to narrow by", "the people to narrow by, one put on",
	"what cards show", "what cards show, chosen, a width set", "what cards show, in a view", "what cards show, in a view of its own",
}

// Space chooses what enter does where the chooser stays open, and does nothing elsewhere.
func TestSpaceChoosesWhereTheChooserStays(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, c := range choosersOpened() {
		known[c.name] = true
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			enter, space := c.open(t, i18n.Ja), c.open(t, i18n.Ja)
			last := func(r chooserRun) { r.m.picker.cursor = nextChoosable(r.m.picker.items, len(r.m.picker.items)-1, -1) }
			last(enter)
			last(space)
			if space.m.picker.copying { // (with keys of its own: copy.go)
				return
			}
			space.m.status = ""
			before, open := space.after(), space.m.picker
			enter.key("enter")
			space.space()
			if slices.Contains(keepOpen, c.name) {
				if got, want := space.after(), enter.after(); got != want {
					t.Errorf("space does\n%s\nenter\n%s", got, want)
				}
			} else if got := space.after(); got != before || space.m.picker != open {
				t.Errorf("space does\n%s\nbefore\n%s", got, before)
			}
		})
	}
	for _, name := range keepOpen {
		if !known[name] {
			t.Errorf("no chooser is %q", name)
		}
	}
}

// what a run makes anew each time: local gids, the marks of what is sent to GitHub,
// temporary files
var (
	madeGID  = regexp.MustCompile(`\b((?:local|desk|gh:new|asagao:send):|marker":")[0-9a-z]{8,}`)
	madePath = regexp.MustCompile(`(/[^\s/"]+)+/(reset-\S+json)?`)
	// the day a project is made from a template on (Asana's side reads the computer's clock)
	postedDay = regexp.MustCompile(`"value":"\d{4}-\d\d-\d\d"`)
)

// madeFile is where the copy of a file attached is kept.
var madeFile = regexp.MustCompile(`"path":"[^"]*-`)

func hideMade(s string) string {
	return madeFile.ReplaceAllString(madeGID.ReplaceAllString(s, "$1…"), `"path":"…-`)
}

// look is the chooser open: its words and keys, the item the cursor is on, the window.
func (h *harness) look() string {
	var out strings.Builder
	p := h.m.picker
	fmt.Fprintf(&out, "cursor %d confirm %v\nkeys %q\n", p.cursor, h.m.confirming() == any(p), h.m.pickerFooter())
	for _, it := range p.items {
		fmt.Fprintf(&out, "item %q %q\n", it.label, it.hint)
	}
	fmt.Fprintf(&out, "%s\n", ansi.Strip(h.m.renderPickerOver("", windowRect{w: confirmWidth, maxH: 48}, 48)))
	return out.String()
}

// shownGIDs are the gids of tasks, those made anew each time hidden.
func shownGIDs(tasks []readmodel.TaskSummary) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, hideMade(t.GID))
	}
	return out
}

// after is where a choice led: the status, what is open next, what was written and sent.
func (r chooserRun) after() string {
	var out strings.Builder
	m := r.m
	say := func(name, format string, args ...any) {
		fmt.Fprintf(&out, "    %s: "+format+"\n", append([]any{name}, args...)...)
	}
	if m.status != "" {
		say("status", "%s", madePath.ReplaceAllString(m.status, "…/"))
	}
	if p := m.picker; p != nil {
		var labels []string
		for _, it := range p.items {
			labels = append(labels, it.label)
		}
		say("chooser", "%q cursor %d %q", p.title, p.cursor, labels)
	}
	if p := &m.prompt; p.mode != promptNone {
		title, typed := p.input.Prompt+p.input.Placeholder, p.input.Value()
		if m.commenting() { // (its window has no such line)
			title, typed = "", p.area.Value()
		}
		say("prompt", "%q %q notice %q", title, typed, p.notice)
	}
	if n := m.list; len(n.fieldFilters)+len(n.assigneeFilters) > 0 || n.tagsAll {
		say("narrowed", "fields %+v people %+v all the tags %v", n.fieldFilters, n.assigneeFilters, n.tagsAll)
	}
	if m.boardActive() || len(m.cardFieldsLocal)+len(m.list.viewCols) > 0 {
		_, own := m.viewItems()
		say("cards", "%q width %d, the project's %v, the view's own %v", m.shownItems(), m.board.colW, m.cardFields.items != nil, own)
	}
	if p := m.bulkAsk; p != nil {
		say("asked", "%q for %q of %q", p.title, shownGIDs(p.tasks), shownGIDs(p.all))
	}
	if m.list.deskDeps != "" {
		say("waits", "%s", m.list.deskDeps)
	}
	if m.act != nil {
		say("window", "frame %v", m.act.show != nil && m.act.show.frame != nil)
	}
	if m.showing(overlayPullReviews) {
		say("reviews", "%s %q", m.pullView.id, m.pullView.title)
	}
	d := ""
	if m.detail.task != nil {
		d = m.detail.task.GID
	}
	say("at", "%q overlay %v pane %d zoom %v detail %q stack %q", hideMade(m.currentScope().project), m.overlay != overlayNone, m.focus, m.zoom, hideMade(d), m.detail.stack)
	say("list", "%d rows, filter %d, tags %v", len(m.list.rows), m.list.filter, m.list.tagFilters)
	if m.list.saved != nil {
		say("saved search", "%s", m.list.saved.Name)
	}
	var pulls []string
	for _, p := range m.detail.pulls.Pulls {
		pulls = append(pulls, p.ID)
	}
	say("pulls", "%q, removed %d", pulls, len(m.detail.pulls.RemovedByAI))
	if m.detail.task != nil && len(m.detail.task.DetachedFields) > 0 {
		say("detached", "%d", len(m.detail.task.DetachedFields))
	}
	var names []string
	for _, sc := range m.scopes {
		if sc.kind == scopeProject {
			names = append(names, sc.name)
		}
	}
	say("projects", "%q", names)
	if vs := m.viewsHere(); len(vs) > 0 {
		names = nil
		for _, v := range vs {
			names = append(names, v.saved.Name)
		}
		say("views", "%q", names)
	}
	for _, op := range r.ops() {
		b, err := json.Marshal(op.Payload)
		if err != nil {
			r.t.Fatal(err)
		}
		say("queued", "%s", hideMade(fmt.Sprintf("%s %s %s", op.Kind, op.TaskGID, b)))
	}
	if r.seen != nil {
		for _, s := range *r.seen {
			say("outside", "%q", s)
		}
	}
	if r.fake != nil {
		r.fake.mu.Lock()
		defer r.fake.mu.Unlock()
		for _, p := range r.fake.posts {
			say("posted", "%s", postedDay.ReplaceAllString(strings.TrimSpace(p), `"value":"…"`))
		}
		for _, get := range slices.Sorted(maps.Keys(r.fake.gets)) {
			if strings.HasPrefix(get, "GET /attachments/") {
				say("fetched", "%s", get)
			}
		}
	}
	if r.more != nil {
		out.WriteString(r.more(r.harness))
	}
	return out.String()
}

// What is chosen for a part of the task shown looks it up when chosen: the detail gone
// meanwhile, nothing is written nor asked.
func TestChoicesLookUpTheDetail(t *testing.T) {
	t.Parallel()
	parts := []string{"a comment", "an attachment", "clear a detached value?", "a pull request", "a pull request to link again"}
	for _, c := range choosersOpened() {
		if !slices.Contains(parts, c.name) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := c.open(t, i18n.Ja)
			p := r.m.picker
			r.m.detail.task = nil
			for i, it := range p.items {
				if it.act == nil {
					continue
				}
				r.m.picker = p
				r.m.status = ""
				p.cursor = i
				if _, cmd := r.m.handlePickerKey(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || r.m.picker != nil || r.m.status != "" {
					t.Errorf("%q still does something: %v, %q", it.label, r.m.picker, r.m.status)
				}
			}
		})
	}
}

// Every chooser looks as it did, in both languages, and each of its items leads where it
// did (Issue #386): what a choice does is told by the item, not by its label.
func TestPickerSnapshot(t *testing.T) {
	t.Parallel()
	cases := choosersOpened()
	outs := make([]string, len(cases))
	t.Run("each", func(t *testing.T) {
		for i, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				var out strings.Builder
				n := 0
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					r := c.open(t, l)
					if r.m.picker == nil {
						t.Fatalf("nothing opened (%s)", r.m.status)
					}
					n = len(r.m.picker.items)
					for _, it := range r.m.picker.items {
						if it.act == nil && it.choosable() && it.label != tPickCancel.In(l) {
							t.Errorf("choosing %q does nothing", it.label)
						}
					}
					fmt.Fprintf(&out, "== %s (%v)\n%s", c.name, l, r.look())
				}
				for at := range n {
					if at > 2 && at < n-1 && n > 8 && !strings.HasPrefix(c.name, "the fields") { // (the colors: all alike)
						continue
					}
					r := c.open(t, i18n.Ja)
					it := r.m.picker.items[at]
					if !it.choosable() {
						continue
					}
					r.m.picker.cursor = at
					r.key("enter")
					fmt.Fprintf(&out, "-> %q\n%s", it.label, r.after())
					if k := r.m.prompt.mode; k != promptNone { // (what it is for is told by what it changes)
						typed := map[promptKind]string{promptDue: "2026-12-25", promptBulkStart: "2026-11-01", promptStart: "2026-11-01",
							promptTimeAdd: "1h30m 昨日", promptTimeEdit: "45m 昨日"}[k]
						if typed == "" {
							typed = "8"
						}
						r.typeOver(typed)
						r.key("enter")
						fmt.Fprintf(&out, "-> typed %q\n%s", typed, r.after())
					}
					if r.m.bulkAsk != nil {
						r.key("y")
						fmt.Fprintf(&out, "-> y\n%s", r.after())
					}
				}
				outs[i] = out.String()
			})
		}
	})
	if t.Failed() {
		return
	}
	got, path := strings.Join(outs, ""), filepath.Join("testdata", "picker_snapshot.golden")
	if *updatePickerSnapshot {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range min(len(gl), len(wl)) {
			if gl[i] != wl[i] {
				t.Fatalf("a chooser changed (-update-picker-snapshot rewrites it), line %d:\n got %s\nwant %s", i+1, gl[i], wl[i])
			}
		}
		t.Fatalf("%d lines, want %d", len(gl), len(wl))
	}
}
