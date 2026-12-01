package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Fixes after the TUI's review of the local-only desk (Issue #99).

// A local project is grouped by its sections only: | offers セクション alone, a grouping
// stored for it (from before) is read as sections, and m moves to a section (not the
// assignee, which a local task cannot have).
func TestDeskGroupsBySectionsOnly(t *testing.T) {
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	ctx := context.Background()
	h := deskHarness(t, st, 160, 40)
	if err := h.m.deps.App.ViewState().SetGroupBy(ctx, memo, app.Grouping{Kind: app.GroupByAssignee}.Stored()); err != nil {
		t.Fatal(err)
	}
	h.openDeskProject("作業メモ")
	if g := h.m.list.grouping; g.Kind != groupSection {
		t.Errorf("a local project is grouped by %+v", g)
	}
	h.key("|")
	if p := h.m.picker; p == nil || p.kind != pickGroupBy || len(p.items) != 1 || p.items[0].label != "セクション" {
		t.Fatalf("| on a local project: %+v (%q)", p, h.m.status)
	}
	h.key("esc")
	h.selectTaskNamed("来週の発表")
	h.key("m")
	if p := h.m.picker; p == nil || p.kind != pickSection {
		t.Errorf("m on a local project: %+v (%q)", p, h.m.status)
	}
}

// A local project can be archived offline (write-flow: it is not in Asana): X is offered
// without "(オンライン)", its confirmation says nothing of Asana, and the project leaves
// the sidebar.
func TestDeskArchiveLocalProjectOffline(t *testing.T) {
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	if ids := h.availableIDs(); !slices.Contains(ids, "archive") {
		t.Fatalf("archive not offered on a local project: %v", ids)
	}
	h.key(" ")
	if s := h.screen(); !strings.Contains(s, "プロジェクトをアーカイブ") || strings.Contains(s, "アーカイブ（オンライン）") {
		t.Errorf("the menu:\n%s", s)
	}
	h.key("X")
	s := h.pickerText()
	if !strings.Contains(s, "「作業メモ」をアーカイブしますか？") || strings.Contains(s, "Asana で元に戻せます") || h.m.picker.cursor != 0 {
		t.Fatalf("confirm: %s", s)
	}
	h.choose("アーカイブする")
	if !strings.Contains(h.m.status, "アーカイブしました: 作業メモ") {
		t.Errorf("status %q", h.m.status)
	}
	p, err := st.DeskProject(context.Background(), memo)
	if err != nil || !p.Archived {
		t.Errorf("not archived: %+v %v", p, err)
	}
	for _, s := range h.m.scopes {
		if s.project == memo {
			t.Errorf("an archived local project is in the sidebar")
		}
	}
	if n := len(h.ops()); n != 0 {
		t.Errorf("archiving a local project queued %d", n)
	}
}

// A read of the sidebar or the detail started before the desk changed and answered after
// a newer one is dropped: an agent's project or name does not flicker away.
func TestDeskStaleReadsAreDropped(t *testing.T) {
	st := fixtureStore(t)
	memo, task := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("enter")
	if d := h.m.detail.task; d == nil || d.GID != task {
		t.Fatalf("detail %+v", d)
	}
	oldScopes, oldDetail := h.m.loadScopes(), h.m.loadDetail(task)
	staleScopes, staleDetail := oldScopes(), oldDetail()

	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.project("ブログ下書き")
	name := "#123 を直す手順（AI が直した）"
	if _, err := ai.d.UpdateTask(context.Background(), task, desk.TaskChanges{Name: &name}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadDetail(task))
	h.send(staleScopes)
	h.send(staleDetail)
	found := false
	for _, s := range h.m.scopes {
		found = found || s.local && s.name == "ブログ下書き"
	}
	if !found {
		t.Errorf("an older read of the sidebar took the new project away: %+v", h.m.scopes)
	}
	if d := h.m.detail.task; d == nil || d.Name != name {
		t.Errorf("an older read of the detail is shown: %+v", d)
	}
	if len(h.m.desk.acts) == 0 || h.m.desk.acts[0].TargetGID != task {
		t.Errorf("the activity went back: %+v", h.m.desk.acts)
	}
	_ = memo
}
