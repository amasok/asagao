package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// githubComments are the comments on GitHub in the outbox, as the push reads them.
func githubComments(t *testing.T, st *store.Store) []outbox.GitHubAddComment {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubAddComment
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubAddComment {
			p, err := outbox.PayloadOf[outbox.GitHubAddComment](op)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
	}
	return out
}

// wantOn checks that what is on the screen has every one of want, and never the marker.
func (h *harness) wantOn(what string, want ...string) {
	h.t.Helper()
	s := h.screen()
	for _, w := range want {
		if !strings.Contains(s, w) {
			h.t.Errorf("%s lacks %q:\n%s", what, w, s)
		}
	}
	if strings.Contains(s, "asagao:send") {
		h.t.Errorf("%s shows the marker:\n%s", what, s)
	}
}

// c on an issue, in the list, on the board and in the detail, opens the window that says
// where the comment goes and who sees it; enter queues it on that item alone, and it is
// shown last in the item's comments until it is sent.
func TestGitHubCommentFromTheTUI(t *testing.T) {
	for where, open := range map[string]func(h *harness){
		"list":   func(*harness) {},
		"board":  func(h *harness) { h.key("v", "2") },
		"detail": func(h *harness) { h.key("enter") },
	} {
		t.Run(where, func(t *testing.T) {
			h, st := detailJa(t, 160, 40)
			h.openGitHubProject("acme/1")
			open(h)
			h.key("c")
			if !h.m.githubCommenting() {
				t.Fatalf("c opened no window (%s)", h.m.status)
			}
			h.wantOn("the window", "コメント", "GitHub  acme/web#142", "この Issue を見られる人の全員に見えます", "enter 送る", "shift+enter 改行", "esc やめる")
			if s := h.screen(); strings.Contains(s, tCommentToAsana.In(i18n.Ja)) || strings.Contains(s, markLocal+" "+tCommentToLocal.In(i18n.Ja)) {
				t.Errorf("the window has Asana's tabs:\n%s", s)
			}
			h.typeText("再現しました @me")
			h.key("enter")
			q := githubComments(t, st)
			if len(q) != 1 || q[0].To() != "acme/web#142" || q[0].By != desk.ByTUI || outbox.GitHubEditableBody(q[0].Body, q[0].Marker) != "再現しました @me" {
				t.Fatalf("queued %+v (%s)", q, h.m.status)
			}
			if !strings.Contains(h.m.status, "acme/web#142 にコメントしました") {
				t.Errorf("said %q", h.m.status)
			}
			h.showTab(tabTalk)
			s := ansi.Strip(strings.Join(entryLines(h.m.talkEntries(60)), "\n"))
			if !strings.Contains(s, "では読むところから。") || !strings.HasSuffix(strings.TrimSpace(s), "再現しました @me") || !strings.Contains(s, tDetailUnsent.In(i18n.Ja)) ||
				strings.Contains(s, "asagao:send") {
				t.Errorf("会話:\n%s", s)
			}
			if n := h.m.commentCount(); n != 5 {
				t.Errorf("%d comments, want 5", n)
			}
		})
	}
}

// commentOnGitHub writes a comment on the first item of acme/1, not sent.
func (h *harness) commentOnGitHub() {
	h.t.Helper()
	h.openGitHubProject("acme/1")
	h.key("c")
	h.typeText("手元でも再現しました。")
	h.key("enter")
}

func entryLines(es []talkEntry) []string {
	var out []string
	for _, e := range es {
		out = append(append(out, e.head), e.body...)
	}
	return out
}

// A draft has no comments: no window, and why. The keys are told on an issue and a pull
// request only.
func TestGitHubCommentOnDraft(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	if f := h.footer(); !strings.Contains(f, "c コメント") {
		t.Errorf("on an issue: %s", f)
	}
	h.m.selectInList("gh:PVTI_2")
	h.run(h.m.loadDetail("gh:PVTI_2"))
	if f := h.footer(); strings.Contains(f, "c コメント") {
		t.Errorf("on a draft: %s", f)
	}
	h.key("c")
	if h.m.writing() || h.m.status != "下書きにはコメントを書けません。Issue にすると書けます" {
		t.Errorf("window %v, said %q", h.m.writing(), h.m.status)
	}
	h.m.selectInList("gh:PVTI_3")
	h.run(h.m.loadDetail("gh:PVTI_3"))
	h.key("c")
	h.wantOn("on a pull request", "GitHub  acme/web#131", "この PR を見られる人の全員に見えます")
	h.key("esc")
	if q := githubComments(t, st); len(q) != 0 {
		t.Errorf("queued %+v", q)
	}
}

// With items marked, c writes on the item under the cursor alone.
func TestGitHubCommentWithMarks(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	h.key("V")
	h.m.selectInList("gh:PVTI_3")
	h.key("V")
	if len(h.m.markedTasks()) != 2 {
		t.Fatalf("%d marked", len(h.m.markedTasks()))
	}
	h.m.selectInList("gh:PVTI_3")
	h.key("c")
	h.typeText("見ました")
	h.key("enter")
	if q := githubComments(t, st); len(q) != 1 || q[0].To() != "acme/web#131" {
		t.Errorf("queued %+v (%s)", q, h.m.status)
	}
	if n := len(h.m.markedTasks()); n != 2 {
		t.Errorf("%d marked after it, want 2", n)
	}
}

// The tab of the changes not sent says where the comment goes; it cannot be rewritten
// there, and d drops it.
func TestGitHubCommentUnsentTab(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	h.key("c")
	h.typeText("やめるコメント")
	h.key("enter")
	h.openTab(sectionUnsent)
	h.wantOn("未送信", "コメント → acme/web#142", "GitHub Projects を読めるようにする")
	h.key("e")
	if h.m.status != tUnsentNoFix.In(i18n.Ja) {
		t.Errorf("e said %q", h.m.status)
	}
	h.key("d", "down", "enter")
	if q := githubComments(t, st); len(q) != 0 {
		h.key("y")
		if q = githubComments(t, st); len(q) != 0 {
			t.Errorf("not dropped: %+v (%s)\n%s", q, h.m.status, h.screen())
		}
	}
}

// What cannot be sent is not lost: it is kept in a file, and said.
func TestGitHubCommentRefusedIsKept(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	h.key("c")
	h.m.prompt.area.SetValue(strings.Repeat("長", outbox.MaxGitHubNotes+1))
	h.key("enter")
	if q := githubComments(t, st); len(q) != 0 {
		t.Fatalf("queued %d", len(q))
	}
	_, rest, ok := strings.Cut(h.m.status, "内容は ")
	path, _, _ := strings.Cut(rest, " に残しました")
	b, err := os.ReadFile(path)
	if !ok || err != nil || len([]rune(string(b))) != outbox.MaxGitHubNotes+1 {
		t.Errorf("said %q (%v)", h.m.status, err)
	}
	leftIsSaid(t, h)
	_ = os.Remove(path)
}

// Details fetched, then made old by a comment sent, are asked for again at once, not after
// the 5 minutes an unanswered ask waits.
func TestGitHubCommentSentFetchesDetailsAgain(t *testing.T) {
	now := testNow
	p := &countingProvider{}
	h, st, gen := ghAttackHarness(t, p, &now, nil)
	ctx := context.Background()
	h.openGitHubProject("amasok/1")
	h.key("enter")
	if n := p.asked("gh:PVTI_1"); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	if err := st.SaveGitHubItemDetails(ctx, gen, "PVTI_1", ghmodel.ItemDetails{Body: "b"}, now); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadDetail("gh:PVTI_1"))
	h.key("c")
	h.typeText("x")
	h.key("enter")
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil || len(ops) != 1 {
		t.Fatalf("%+v %v", ops, err)
	}
	if err := st.GitHubCommentMade(ctx, ops[0].ID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	h.run(h.m.loadDetail("gh:PVTI_1"))
	if n := p.asked("gh:PVTI_1"); n != 2 {
		t.Errorf("asked %d times, want 2", n)
	}
	h.run(h.m.loadDetail("gh:PVTI_1"))
	if n := p.asked("gh:PVTI_1"); n != 2 {
		t.Errorf("asked %d times for an ask not answered, want 2", n)
	}
}

// Every size keeps the window whole and says where the comment goes, in both sets of keys
// and languages.
func TestGitHubCommentWindowSizes(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
			for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}, {40, 14}} {
				h, _ := detailOn(t, l, keymap, 160, 40, Deps{})
				h.openGitHubProject("acme/1")
				h.key("c")
				h.typeText("abc")
				h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				h.wantOn(keymap, "#142", "abc")
				for i, line := range strings.Split(h.m.render(), "\n") {
					if w := ansi.StringWidth(line); w > size[0] {
						t.Errorf("%s %v: line %d is %d wide", keymap, size, i, w)
					}
				}
				h.key("esc")
				if keymap == settings.KeymapVerbs && !h.m.writing() {
					t.Error("esc threw away what was typed at once")
				}
			}
		}
	}
}

// The approval of an agent's comment shows where it goes, who sees it and all of its text;
// the marker is never on the screen, also among the agent's values after a change.
func TestApprovalShowsGitHubComment(t *testing.T) {
	st, _ := githubSeedWith(t, true)
	const id = "apv_gggggggggggggggggggg"
	uc := onStore(st, Deps{}).App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	clock := func() time.Time { return testNow }
	agentCall(t, st, id, func(ctx context.Context) error {
		_, err := uc.GitHubComments(clock, "mcp:claude").
			Add(ctx, "gh:PVTI_1", "一行目\n\n最後の行", func(string) error { return nil })
		return err
	})
	h := storeHarness(t, st, 160, 60)
	h.openApprovals()
	h.key("enter")
	h.wantOn("the approval", "コメント → amasok/asagao#142", "見られる人の全員に見えます", "一行目", "最後の行", "mcp:claude")

	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	apv := uc.Approvals(nil, clock)
	sc, err := apv.Prepare(tui, id)
	if err != nil {
		t.Fatal(err)
	}
	op := sc.Entries[0].Op
	shown := app.EditDoc{"body": outbox.GitHubEditableBody(outbox.FieldStr(op, "body"), outbox.FieldStr(op, "marker"))}
	if _, err := apv.Edit(tui, app.ShownOf(sc), 1, shown, app.EditDoc{"body": "人が直した本文"}); err != nil {
		t.Fatal(err)
	}
	h = storeHarness(t, st, 160, 60)
	h.openApprovals()
	h.key("enter")
	h.m.apv.screen.showAgent = true
	h.wantOn("the changed one", "人が直した本文", "amasok/asagao#142", "一行目")
}
