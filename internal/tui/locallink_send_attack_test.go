package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Sending, deleting and restoring a local project that lists Asana tasks by reference
// (Issue #313 段 3, design.md 8・9 章), and the where of local projects.

func (a *linkAtk) inSidebar() {
	h := a.h
	for i, s := range h.m.scopes {
		if s.project == a.p {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			return
		}
	}
	h.t.Fatalf("no sidebar entry for %s", a.p)
}

func addProjectOps(h *harness, task string) int {
	n := 0
	for _, op := range h.opsOf(outbox.KindAddProject) {
		if strings.Contains(op, task) {
			n++
		}
	}
	return n
}

func TestLinkAttackSendToggleAndIncludeLinks(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(fmt.Sprint("include=", include), func(t *testing.T) {
			a := linkAttackHarness(t, "t3") // t3 is not in the cache any more
			h := a.h
			if err := a.st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
				t.Fatal(err)
			}
			if err := a.st.ReplaceTeams(context.Background(), "w1", []asana.Team{{GID: "tm2", Name: "開発"}}); err != nil {
				t.Fatal(err)
			}
			syncer, reqs := fakeTaskAsana(t, a.st)
			goOnline(h.m, syncer)
			a.inSidebar()
			h.key("m", "u")
			if h.m.picker == nil {
				t.Fatalf("m u in the sidebar: %q", h.m.status)
			}
			if h.m.picker.title != "Asana に上げますか？" {
				h.choose("開発") // the team
			}
			s := h.pickerText()
			if !strings.Contains(s, "3 件") && !strings.Contains(s, "参照") {
				t.Fatalf("the confirmation does not mention the references:\n%s", s)
			}
			if !strings.Contains(s, "外します") {
				t.Errorf("default is not 'taken off':\n%s", s)
			}
			if h.m.picker.cursor != 0 {
				t.Errorf("cursor on %d, want the cancel", h.m.picker.cursor)
			}
			if include {
				h.pickLabel("参照も")
				s = h.pickerText()
				if !strings.Contains(s, "入れます") && !strings.Contains(s, "見つかりません") {
					t.Fatalf("after the toggle:\n%s", s)
				}
				if !strings.Contains(s, "見つかりません") && !strings.Contains(s, "1 件") {
					t.Logf("no note of the missing one:\n%s", s)
				}
				// toggling twice goes back
				h.pickLabel("参照")
				if strings.Contains(h.pickerText(), "入れます") && !strings.Contains(h.pickerText(), "外します") {
					t.Fatalf("second toggle did not turn it off:\n%s", h.pickerText())
				}
				h.pickLabel("参照")
			}
			h.pickLabel("上げる")
			if !slices.Contains(reqs(), "POST /projects") {
				t.Fatalf("no project made: %v (status %q)", reqs(), h.m.status)
			}
			got := addProjectOps(h, "t2")
			if include && got == 0 {
				t.Errorf("IncludeLinks did not queue t2 into the new project; ops %v", h.opsOf(outbox.KindAddProject))
			}
			if !include && got != 0 {
				t.Errorf("t2 put in the new project without asking: %v", h.opsOf(outbox.KindAddProject))
			}
			if n := addProjectOps(h, "t3"); n != 0 {
				t.Errorf("a missing reference was put in the new project (%d)", n)
			}
			// either way the references are no longer listed in the local project (it was sent)
			if _, err := a.st.GetTask(context.Background(), "t2"); err != nil {
				t.Errorf("t2: %v", err)
			}
		})
	}
}

func TestLinkAttackSendWithoutLinksHasNoToggle(t *testing.T) {
	st := fixtureStore(t)
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 140, 40)
	memo, _ := deskNotes(t, st)
	h.run(h.m.loadScopes())
	for i, s := range h.m.scopes {
		if s.project == memo {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
		}
	}
	syncer, _ := fakeTaskAsana(t, st)
	goOnline(h.m, syncer)
	h.key("m", "u")
	if h.m.picker == nil || strings.Contains(h.pickerText(), "参照") {
		t.Errorf("a toggle for references where there are none:\n%s", h.pickerText())
	}
}

func TestLinkAttackDeleteProjectCountsAndRestoreSkips(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	a.inSidebar()
	h.key("d")
	if h.m.picker == nil {
		t.Fatalf("no confirmation: %q", h.m.status)
	}
	s := h.pickerText()
	if !strings.Contains(s, "並べた Asana のタスク 3 件") {
		t.Fatalf("the count of references is missing:\n%s", s)
	}
	if h.m.picker.cursor != 0 {
		t.Fatalf("default is not cancel")
	}
	h.choose("消す")
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != "" {
		t.Fatalf("t2 still listed after deleting the project")
	}
	a.noOutbox(t, "deleting a local project with references")
	for _, g := range []string{"t1", "t2", "t3"} {
		if _, err := a.st.GetTask(context.Background(), g); err != nil {
			t.Fatalf("deleting the project deleted Asana's %s: %v", g, err)
		}
	}
	// t2 gets listed in 20 other local projects: putting 窓口 back cannot list it again
	w := newDeskWriter(t, a.st, "tui", testNow)
	for i := 0; i < 20; i++ {
		p := w.project(fmt.Sprintf("他 %d", i))
		if _, err := w.d.LinkTasks(context.Background(), []string{"t2"}, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	h.run(h.m.loadScopes())
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskActivity {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
		}
	}
	for i := 0; i < len(h.m.list.rows); i++ {
		if ac := h.m.selectedDeskActivity(); ac != nil && strings.Contains(ac.Action, "delete_project") {
			break
		}
		h.key("j")
	}
	h.key("e")
	if h.m.picker == nil {
		t.Fatalf("no restore confirmation:\n%s", h.screen())
	}
	h.choose("戻す")
	// (the fixture's gids t1... are not Asana's numeric gids, so all of them are skipped;
	// what is checked: the skip is told, and nothing is listed past the cap)
	if !strings.Contains(h.m.status, "上限のため戻しませんでした") {
		t.Errorf("restore status does not say a reference was skipped: %q", h.m.status)
	}
	if got := linkSectionOf(t, a.st, a.p, "t2"); got != "" {
		t.Errorf("t2 listed again beyond the cap")
	}
	a.noOutbox(t, "restoring a project with references")
}

func TestLinkAttackWhereOfLocalProjectApart(t *testing.T) {
	a := linkAttackHarness(t)
	h := a.h
	names := func() []string { return h.listedNames() }
	has := func(n string) bool {
		for _, x := range names() {
			if strings.HasSuffix(x, n) {
				return true
			}
		}
		return false
	}
	if !has("転居届を出す") || !has("計測の手順を決める") {
		t.Fatalf("all: %v", names())
	}
	h.chooseWhere(whereAsana)
	if has("計測の手順を決める") || !has("転居届を出す") {
		t.Fatalf("asana only in a local project: %v", names())
	}
	h.chooseWhere(whereLocal)
	if !has("計測の手順を決める") || has("転居届を出す") || has("ソファを買う") {
		t.Fatalf("local only in a local project: %v", names())
	}
	// the Asana project is not narrowed by the local project's where
	h.openProject("p1")
	if h.m.shownWhere() != whereAll {
		t.Fatalf("the Asana project got the local project's where: %v", h.m.shownWhere())
	}
	if !has("電気の契約") {
		t.Fatalf("Asana project empty: %v", names())
	}
	h.chooseWhere(whereLocal)
	h.openDeskProject("窓口")
	if h.m.shownWhere() != whereLocal {
		t.Fatalf("the local project lost its where after visiting an Asana project: %v", h.m.shownWhere())
	}
	if has("転居届を出す") {
		t.Fatalf("references shown under local only: %v", names())
	}
	a.noOutbox(t, "where")
}
