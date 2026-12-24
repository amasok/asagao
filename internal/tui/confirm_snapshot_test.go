package tui

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

var updateConfirmSnapshot = flag.Bool("update-confirm-snapshot", false, "rewrite testdata/confirm_snapshot.golden")

// confirmsAsked opens each question answered やめる, by its name.
func confirmsAsked() []struct {
	name string
	open func(m *Model)
} {
	task := readmodel.TaskSummary{GID: "t1", Name: "ソファを買う", NumSubtasks: 3}
	words := []app.WarnWord{{Word: "社外秘", Where: app.WarnInName}}
	project := func(m *Model, local bool) {
		m.scopes = []scope{{kind: scopeProject, project: "p9", name: "作業メモ", local: local}}
		m.scopeCursor = 0
	}
	sent := deskChoice{task: task, project: "p1", projectName: "新居", section: "s1", sectionName: "家具"}
	preview := func() *app.DeskSendPreview {
		return &app.DeskSendPreview{Tasks: make([]app.DeskPreviewTask, 3), WarnWords: words}
	}
	anchored := func(m *Model) {
		m.anchorView.data = readmodel.DeskAnchored{TaskGID: "t1", Name: "ソファを買う",
			Subtasks: []readmodel.TaskSummary{{GID: "desk:1", Name: "寸法を測る", ParentGID: "t1", NumSubtasks: 2}},
			Comments: []readmodel.DeskCommentRow{{GID: "desk:2", TextMD: "調べたこと", CreatedBy: "tui"}}}
	}
	return []struct {
		name string
		open func(m *Model)
	}{
		{"put a change back", func(m *Model) {
			m.showUndoConfirm(deskUndoAskMsg{c: deskChoice{act: readmodel.DeskActivity{Name: "下書き"}},
				changed: readmodel.DeskChanged{Fields: []readmodel.DeskChangedField{{Field: "due_on", Before: "2026-11-20", Now: "2026-11-21"},
					{Field: "notes", Later: true}}}})
		}},
		{"send a comment", func(m *Model) {
			m.showCommentSend(commentSendAskMsg{pv: &app.CommentSendPreview{GID: "desk:2", TaskName: "ソファを買う", Projects: []string{"新居"},
				Author: "tui", Text: strings.Repeat("行\n", 12), WarnWords: words}})
		}},
		{"delete a subtask of the ⌂ tab", func(m *Model) {
			anchored(m)
			m.anchorView.gid = "t1"
			m.showDeleteConfirm(deskDeleteAskMsg{c: deskChoice{task: m.anchorSubtask(m.anchorView.data.Subtasks[0]), inTab: true},
				rows: readmodel.DeskRows{Tasks: make([]readmodel.DeskTaskRow, 3)}})
		}},
		{"delete a comment of the ⌂ tab", func(m *Model) { anchored(m); m.anchorView.cursor = 1; m.confirmAnchorDelete() }},
		{"delete all of the ⌂ tab", func(m *Model) {
			anchored(m)
			m.showAnchorDeleteAll(anchorDeleteAskMsg{gid: "t1", data: m.anchorView.data})
		}},
		{"what to do with a comment only deletable", func(m *Model) {
			m.openCommentActions(readmodel.StoryView{GID: "desk:2", Type: "comment", Text: "調べたこと", CreatedBy: &readmodel.UserRef{Name: "mcp:claude-code"}})
		}},
		{"delete a comment", func(m *Model) { m.confirmDeleteItem(&readmodel.TaskDetail{}, "delete-comment", "c1") }},
		{"delete an attachment", func(m *Model) { m.confirmDeleteItem(&readmodel.TaskDetail{}, "delete-attachment", "a1") }},
		{"delete the marked tasks", func(m *Model) {
			del := &bulkDelete{skipped: []string{"GitHub 2 件"}}
			for i := range m.list.all {
				if t := m.list.all[i].task; t != nil && len(del.rows) < 2 {
					del.rows = append(del.rows, delRow{task: *t, subtasks: 1})
				}
			}
			m.showBulkDelete(bulkDeleteMsg{del: del})
		}},
		{"send to GitHub", func(m *Model) {
			c := sent
			c.gh = &deskGitHubChoice{project: "o/1", projectName: "Roadmap", repo: "o/r", status: "Todo"}
			m.showGitHubConfirm(c, &app.GitHubSendPreview{Due: "2026-11-20", WarnWords: words})
		}},
		{"send to Asana", func(m *Model) { m.showSendConfirm(sent, preview(), 4) }},
		{"send to Asana, comments and values", func(m *Model) {
			c, p := sent, preview()
			c.subProjects = "新居"
			p.Comments, p.SubtaskFieldsKept, p.CommentWarnWords = make([]app.DeskPreviewComment, 2), 1, words
			m.showSendConfirm(c, p, 0)
		}},
		{"send to Asana, not read", func(m *Model) { m.showSendConfirm(sent, nil, 0) }},
		{"take a lost reference off", func(m *Model) {
			for i := range m.list.rows {
				if t := m.list.rows[i].task; t != nil {
					missing := *t
					missing.Missing = true
					m.list.rows[i].task, m.list.cursor = &missing, i
					break
				}
			}
			m.focus = paneList
			m.startDeskCopy()
		}},
		{"copy to the desk", func(m *Model) {
			m.showCopyConfirm(deskCopyAskMsg{c: deskChoice{task: task}, d: &readmodel.TaskDetail{TaskSummary: task}, dest: "作業メモ"})
		}},
		{"copy or move to the desk", func(m *Model) {
			m.showCopyConfirm(deskCopyAskMsg{c: deskChoice{task: task}, d: &readmodel.TaskDetail{TaskSummary: task}, dest: "作業メモ", online: true})
		}},
		{"send a project", func(m *Model) {
			m.showProjectSendConfirm(deskChoice{local: "p9", localName: "作業メモ", teamName: "開発", task: task, comments: 2, links: 2, linksFound: 1,
				includeLinks: true, warn: words, warnComments: words})
		}},
		{"delete a local task", func(m *Model) {
			m.showDeleteConfirm(deskDeleteAskMsg{c: deskChoice{task: task}, rows: readmodel.DeskRows{Tasks: make([]readmodel.DeskTaskRow, 3)}})
		}},
		{"delete a local project", func(m *Model) {
			m.showDeleteConfirm(deskDeleteAskMsg{c: deskChoice{local: "p9", localName: "作業メモ", isProject: true},
				rows: readmodel.DeskRows{Tasks: make([]readmodel.DeskTaskRow, 3), Links: make([]readmodel.DeskLinkRow, 2)}})
		}},
		{"restore", func(m *Model) {
			m.showRestoreConfirm(deskRestoreAskMsg{c: deskChoice{act: readmodel.DeskActivity{Name: "下書き"}},
				rec: &app.DeskDeletedRecord{Kind: "task", Rows: readmodel.DeskRows{Tasks: make([]readmodel.DeskTaskRow, 2)}}, dest: "作業メモ"})
		}},
		{"clear a detached value", func(m *Model) { m.confirmClearDetached(readmodel.CustomFieldView{GID: "f9", Name: "優先度"}) }},
		{"take a reference off", func(m *Model) { m.confirmUnlink(task, "p9", "作業メモ") }},
		{"delete an Asana subtask", func(m *Model) {
			linkAskMsg{task: task, plan: readmodel.DeletePlan{Name: task.Name}}.handle(m)
		}},
		{"delete a brief", func(m *Model) {
			m.overviewView.data = &readmodel.ProjectOverview{Brief: &readmodel.ProjectBrief{}}
			m.overviewView.data.GID = "p1"
			m.confirmDeleteBrief()
		}},
		{"take a field off a project", func(m *Model) {
			m.toggleProjectField("p1", pickerItem{label: "[✓] 優先度", value: "f1", checked: true})
		}},
		{"archive a local project", func(m *Model) { project(m, true); m.confirmArchive() }},
		{"reset", func(m *Model) { m.showResetConfirm(0, 0, 0) }},
		{"reset, changes not sent", func(m *Model) { m.showResetConfirm(3, 42, 5) }},
		{"delete a tag", func(m *Model) {
			m.openTagActions(readmodel.TagCount{GID: "g1", Name: "bug", Total: 4})
			chooseItem(m, 2)
		}},
		{"delete a task", func(m *Model) {
			deletePlanMsg{task: task, plan: readmodel.DeletePlan{Name: task.Name, Subtasks: 3, Queued: 1}}.handle(m)
		}},
		{"delete a time entry", func(m *Model) {
			m.showTimeEntries(task, readmodel.TimeEntries{Entries: []readmodel.TimeEntryView{{GID: "e1"}}})
			chooseItem(m, 1)
			chooseItem(m, 1)
		}},
	}
}

// Every question looks and answers as it did: its words, its answers with the first one
// chosen, its keys, and that it is a confirmation (Issue #386).
func TestConfirmSnapshot(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, c := range confirmsAsked() {
			h := newHarness(t, 140, 40)
			h.m.lang = l
			c.open(h.m)
			p := h.m.picker
			if p == nil {
				t.Fatalf("%s: nothing is asked (%s)", c.name, h.m.status)
			}
			if h.m.confirming() != any(p) {
				t.Errorf("%s: not a confirmation", c.name)
			}
			fmt.Fprintf(&out, "== %s (%v)\ncursor %d\nkeys %q\n", c.name, l, p.cursor, h.m.pickerFooter())
			for _, it := range p.items {
				fmt.Fprintf(&out, "item %q %q\n", it.label, it.hint)
			}
			box := h.m.renderPickerOver("", windowRect{w: confirmWidth, maxH: 38}, 38)
			fmt.Fprintf(&out, "%s\n", ansi.Strip(box))
		}
	}
	path := filepath.Join("testdata", "confirm_snapshot.golden")
	if *updateConfirmSnapshot {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range min(len(gl), len(wl)) {
			if gl[i] != wl[i] {
				t.Fatalf("a question changed (-update-confirm-snapshot rewrites it), line %d:\n got %s\nwant %s", i+1, gl[i], wl[i])
			}
		}
		t.Fatalf("%d lines, want %d", len(gl), len(wl))
	}
}
