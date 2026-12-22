package tui

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

var updateDetailSnapshot = flag.Bool("update-detail-snapshot", false, "rewrite testdata/detail_snapshot.golden")

// snapshotDetail is a task with something in every section of the detail (#217): the
// rendering, split into one function per section, draws the same lines and items.
func snapshotDetail() *readmodel.TaskDetail {
	comment := func(i int, by string) readmodel.StoryView {
		return readmodel.StoryView{GID: fmt.Sprintf("s%d", i), Type: "comment", Text: fmt.Sprintf("comment %d", i),
			CreatedBy: &readmodel.UserRef{GID: by, Name: "user " + by}, CreatedAt: "not a time",
			Reactions: []readmodel.Reaction{{EmojiBase: "👍", Count: 2}}}
	}
	d := &readmodel.TaskDetail{
		TaskSummary: readmodel.TaskSummary{
			GID: "t1", Name: "snapshot task", ResourceSubtype: "approval", ApprovalStatus: "changes_requested",
			DueOn: "2026-01-05", StartOn: "2026-01-02",
			Assignee:    &readmodel.UserRef{GID: "u1", Name: "Alice"},
			Memberships: []readmodel.MembershipView{{ProjectGID: "p1", ProjectName: "Proj", SectionName: "Doing"}, {ProjectGID: "p2", ProjectName: "Other", SectionName: "(no section)"}},
			Tags:        []string{"bug", "ui"}, NumLikes: 3, Liked: true,
			CustomFields: []readmodel.CustomFieldView{
				{GID: "f1", Name: "Priority", Display: "High", Editable: true},
				{GID: "f2", Name: "A very long field name", Display: "line1\nline2"},
				{GID: "f3", Name: "Empty", Editable: true},
			},
		},
		Notes:  "the notes\n\nsecond paragraph",
		Parent: &readmodel.TaskRef{GID: "t0", Name: "parent task"},
		Subtasks: []readmodel.TaskSummary{
			{GID: "c1", Name: "child one", Completed: true, NumSubtasks: 2},
			{GID: "c2", Name: "child two", Assignee: &readmodel.UserRef{Name: "Bob"}, DueOn: "2026-01-03", Pending: true},
		},
		Attachments: []readmodel.AttachmentView{
			{GID: "a1", Name: "pic.png", IsImage: true, Size: 2048, LocalPath: "/x/pic.png"},
			{GID: "a2", Name: "doc.pdf", Size: 0},
		},
		Followers:      []readmodel.UserRef{{Name: "Alice"}, {Name: "Bob"}},
		Dependencies:   []readmodel.DependencyView{{GID: "d1", Name: "waits on this"}},
		Dependents:     []readmodel.DependencyView{{GID: "d2", Name: "waited by", Completed: true}},
		DetachedFields: []readmodel.CustomFieldView{{GID: "f9", Name: "Gone", Display: "old"}},
	}
	for i := range 5 {
		by := "u2"
		if i%2 == 0 {
			by = "u1"
		}
		d.Stories = append(d.Stories, comment(i, by))
	}
	d.Stories = append(d.Stories, readmodel.StoryView{GID: "sys", Type: "system", Text: "changed"})
	d.Stories[4].Pending = true
	return d
}

func TestDetailSnapshot(t *testing.T) {
	h := newHarness(t, 140, 30)
	var out strings.Builder
	render := func(name string) { // every tab of it
		for _, tab := range h.m.detailTabs() {
			h.m.detail.tab = tab
			text := ansi.Strip(h.m.renderDetail(80))
			names, on := h.m.tabNames(true)
			fmt.Fprintf(&out, "=== %s: %s\n%s\n--- items\n", name, names[on], text)
			for _, it := range h.m.detail.items {
				fmt.Fprintf(&out, "%d %d %d\n", it.kind, it.sub, it.line)
			}
		}
		h.m.detail.tab = tabFields
	}
	h.m.detail.me = "u1"

	// the side pane, not focused: empty fields hidden, nothing selectable
	h.m.detail.task = snapshotDetail()
	h.m.focus, h.m.zoom = paneList, false
	render("asana, pane")

	// focused: every item, the cursor on the fifth
	h.m.focus = paneDetail
	h.m.detail.startOffered = true
	h.m.detail.cursor = 4
	render("asana, focused")

	// full screen, opened from a subtask: all comments, a cursor on a comment
	h.m.zoom = true
	h.m.detail.stack = []string{"t0", "t1"}
	h.m.detail.cursor = 30
	render("asana, zoomed")
	h.m.detail.stack = nil

	// what hangs on it on this computer: Asana's subtasks and comments are headed (Asana)
	h.m.detail.anchored = readmodel.DeskAnchored{TaskGID: "t1",
		Subtasks:      []readmodel.TaskSummary{{GID: "desk:00000000000000bb", Name: "local child", Place: gid.PlaceDesk}},
		Comments:      []readmodel.DeskCommentRow{{GID: "desk:00000000000000cc", TaskGID: "t1", TextMD: "local note", CreatedAt: "not a time", CreatedBy: "tui"}},
		CommentsTotal: 1}
	h.m.zoom = false
	h.m.detail.cursor = 0
	render("asana, anchored")
	h.m.detail.anchored = readmodel.DeskAnchored{}

	// a plain task never fetched: no notes, subtasks or comments
	plain := &readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: "t2", Name: "plain", Completed: true, StartOn: "2026-01-02"}}
	h.m.detail.task = plain
	h.m.focus, h.m.zoom = paneList, false
	h.m.detail.startOffered = false
	render("plain, pane")
	h.m.focus = paneDetail
	h.m.detail.cursor = 0
	render("plain, focused")

	// a custom type with a status, a milestone
	custom := &readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: "t3", Name: "custom", ResourceSubtype: "custom",
		CustomType: &readmodel.CustomTypeRef{GID: "ct", Name: "Bug"}, CustomTypeStatus: &readmodel.CustomTypeStatusView{GID: "cs", Name: "Fixed"}}}
	h.m.detail.task = custom
	h.m.focus = paneList
	render("custom, pane")
	h.m.detail.task = &readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: "t4", Name: "ms", ResourceSubtype: "milestone"}, DetailsFetchedAt: "x"}
	render("milestone, pane")

	// a local-only task: no Asana people, tags, files or dependencies
	desk := snapshotDetail()
	desk.GID, desk.Place = "desk:00000000000000aa", gid.PlaceDesk
	desk.Notes = "# local notes"
	for i := range desk.Stories {
		desk.Stories[i].CreatedBy = &readmodel.UserRef{Name: "tui"}
	}
	h.m.detail.task = desk
	h.m.focus = paneDetail
	h.m.detail.cursor = 2
	render("desk, focused")
	h.m.focus = paneList
	render("desk, pane")

	path := filepath.Join("testdata", "detail_snapshot.golden")
	if *updateDetailSnapshot {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != string(want) {
		t.Fatalf("the detail changed (go test ./internal/tui -run TestDetailSnapshot -update-detail-snapshot rewrites it):\n%s", got)
	}
}
