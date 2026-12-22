package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A local-only task's pull requests (Issue #263 段 2, design 4.1・4.2, 8 章 11): the
// list's mark, the detail's section with "＋ PR を結び付ける", and none of it without
// GitHub or (the row to link) while the task is being sent.

func TestDeskTaskPulls(t *testing.T) {
	st := fixtureStore(t)
	keepTUIPull(t, st)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	g := ai.task(desk.NewTask{Name: "ログイン画面の直し"})
	if err := st.SetPullLink(context.Background(), readmodel.ManualLink{Pull: "gh:PR_7", Task: g, Actor: "mcp:claude-code", Agent: true}, testNow); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 140, 70)
	h.openDeskProject(desk.DefaultProjectName(i18n.Ja))
	if b, ok := h.m.list.pulls[g]; !ok || !strings.HasPrefix(b.Text(), markPull+" 要修正") {
		t.Fatalf("no mark on the local-only row: %+v\n%s", b, h.screen())
	}
	if s := h.screen(); !strings.Contains(s, "PR 要修正") { // (no brackets, Issue #290)
		t.Fatalf("the mark is not drawn:\n%s", s)
	}
	h.key("tab")
	if s := h.screen(); !strings.Contains(s, "⌂ ローカルだけ") {
		t.Errorf("the detail does not say it is local:\n%s", s)
	}
	h.showTab(tabPulls)
	s := h.screen()
	for _, want := range []string{"プルリクエスト (1)", "o/r#7 決済", "(AI が結んだ)", "＋ PR を結び付ける"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in the local-only task's detail:\n%s", want, s)
		}
	}
	// unlinked from the TUI, and linked again by hand
	if !h.reachItem(itemPull) {
		t.Fatalf("no pull request row:\n%s", h.screen())
	}
	h.key("enter")
	h.pickLabel("結び付けを外す")
	if s := h.screen(); strings.Contains(s, "プルリクエスト (") || !strings.Contains(s, "＋ PR を結び付ける") {
		t.Fatalf("after unlinking:\n%s", s)
	}
	if _, ok := h.m.list.pulls[g]; ok {
		t.Fatal("the list still has the mark after unlinking")
	}
	if !h.reachItem(itemAddPull) {
		t.Fatalf("no row to link:\n%s", h.screen())
	}
	h.key("enter")
	h.typeText("o/r#7")
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "プルリクエスト (1)") || strings.Contains(s, "(AI が結んだ)") {
		t.Fatalf("after linking by hand:\n%s", s)
	}

	// Being sent: the section, without the row to link.
	sending := *h.m.detail.task
	sending.SendingTo = "local:0000000000000001"
	h.send(detailLoadedMsg{seq: h.m.detail.seq, gid: g, d: &sending, pulls: h.m.detail.pulls})
	s = h.screen()
	if !strings.Contains(s, "プルリクエスト (1)") || strings.Contains(s, "PR を結び付ける") {
		t.Errorf("a task being sent:\n%s", s)
	}
}

func TestDeskTaskPullsWithoutGitHub(t *testing.T) {
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	g := ai.task(desk.NewTask{Name: "ログイン画面の直し"})
	h := deskHarness(t, st, 140, 70)
	h.openDeskProject(desk.DefaultProjectName(i18n.Ja))
	if len(h.m.list.pulls) != 0 {
		t.Errorf("marks without GitHub: %v", h.m.list.pulls)
	}
	h.key("tab")
	if h.m.detailGID() != g {
		t.Fatalf("the detail is of %q", h.m.detailGID())
	}
	if s := h.screen(); strings.Contains(s, "PR を結び付ける") || strings.Contains(s, "プルリクエスト") {
		t.Fatalf("GitHub shown while not in use:\n%s", s)
	}
}
