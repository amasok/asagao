package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// keepTUIPull keeps pull request o/r#7 (by an outsider, changes requested, CI failed)
// linked to t1 from its text, with its details, and the texts GitHub sent carrying
// control characters.
func keepTUIPull(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := testNow
	p := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_7", Repo: "o/r", Number: 7, Title: "決済\x1b[31mの修正", Author: "stranger",
		AuthorAssociation: "CONTRIBUTOR", State: "open", ReviewDecision: "changes_requested", CI: "failure", Unresolved: 4,
		Reviews:  []ghmodel.Review{{Author: "bob", State: "changes_requested"}},
		Requests: []ghmodel.Request{{Login: "carol"}}, UpdatedAt: now.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: "t1"}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339),
		"synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}, State: state}, now); err != nil {
		t.Fatal(err)
	}
	open, err := st.GitHubOpenRefs(ctx)
	if err != nil || len(open) != 1 {
		t.Fatalf("open refs %+v %v", open, err)
	}
	if err := st.SetGitHubRefs(ctx, "gh:PR_7", open[0].Version, []string{"t1"}, false, "", now); err != nil {
		t.Fatal(err)
	}
	at := func(m int) time.Time { return now.Add(time.Duration(-m) * time.Minute) }
	thread := func(path string, m int, body string) ghmodel.Thread {
		return ghmodel.Thread{Path: path, Line: m, Comments: []ghmodel.Comment{{Author: "bob", AuthorAssociation: "MEMBER", Body: body, CreatedAt: at(m)}}}
	}
	d := ghmodel.Details{Threads: []ghmodel.Thread{
		thread("old.go", 50, "いちばん古い"),
		thread("pay/api.go", 1, "タイムアウトを\x1b]0;x\x07付けて\n2 行目"),
		thread("b.go", 2, "二つ目"),
		thread("c.go", 3, "三つ目"),
		{Path: "done.go", Resolved: true, Comments: []ghmodel.Comment{{Author: "bob", Body: "済み", CreatedAt: at(0)}}},
	}, Reviews: []ghmodel.ReviewBody{{Author: "bob", AuthorAssociation: "MEMBER", State: "changes_requested", SubmittedAt: at(5), Body: "直して\x1b[2Jください"}}}
	d.Threads[3].Comments[0].Author, d.Threads[3].Comments[0].AuthorAssociation = "eve", "CONTRIBUTOR" // c.go: an outsider's
	if err := st.SaveGitHubDetails(ctx, gen, p, d, now); err != nil {
		t.Fatal(err)
	}
}

// pullHarness is the TUI as cli gives it (it links as itself, desk.ByTUI), tall enough for
// the whole detail, on 新居プロジェクト's list.
func pullHarness(t *testing.T, st *store.Store) *harness {
	t.Helper()
	h := deskHarness(t, st, 140, 70)
	h.key("h", "j", "j", "j", "j", "l")
	return h
}

// reachItem moves the detail's cursor to the first item of kind.
func (h *harness) reachItem(kind itemKind) bool {
	h.t.Helper()
	h.key("g")
	for range 60 {
		if it := h.m.currentItem(); it != nil && it.kind == kind {
			return true
		}
		h.key("j")
	}
	return false
}

// The list's mark and the detail's section of a task's pull requests (design 7 章), the
// reviews read, unlinking and linking by hand, and no control character of GitHub's drawn.
func TestTaskPulls(t *testing.T) {
	st := fixtureStore(t)
	keepTUIPull(t, st)
	h := pullHarness(t, st)
	raw := h.m.render()
	if s := h.screen(); !strings.Contains(s, "[PR 要修正 外 4 CI失敗]") {
		t.Fatalf("no mark in the list:\n%s", s)
	}
	h.key("enter")
	raw += h.m.render()
	s := h.screen()
	for _, want := range []string{"プルリクエスト (1)", "GitHub · ", "o/r#7 決済[31mの修正", "オープン",
		"外の人の PR (@stranger)", "変更の依頼 @bob", "依頼中 @carol", "CI 失敗", "未解決のコメント 4",
		"pay/api.go:1  @bob  タイムアウトを]0;x付けて", "b.go:2", "c.go:3  [外の人] @eve", "ほか 1 件 (Enter → レビューを読む)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in the detail:\n%s", want, s)
		}
	}
	for _, not := range []string{"old.go", "done.go", "2 行目"} { // the 4th thread, a resolved one, a 2nd line
		if strings.Contains(s, not) {
			t.Errorf("%q in the detail:\n%s", not, s)
		}
	}

	if !h.reachItem(itemPull) {
		t.Fatalf("no pull request row:\n%s", h.screen())
	}
	h.key("enter")
	h.pickLabel("レビューを読む")
	raw += h.m.render()
	s = h.screen()
	for _, want := range []string{"o/r#7 のレビュー", "変更の依頼", "直して[2Jください", "old.go:50", "いちばん古い", "2 行目"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in the reviews:\n%s", want, s)
		}
	}
	if strings.Contains(s, "done.go") {
		t.Errorf("a resolved thread in the reviews:\n%s", s)
	}
	h.key("esc")
	if h.m.showing(overlayPullReviews) {
		t.Fatal("esc did not close the reviews")
	}
	for _, c := range []string{"\x1b[31mの", "\x1b]0;", "\x1b[2J", "\x07"} {
		if strings.Contains(raw, c) {
			t.Errorf("GitHub's control characters %q drawn", c)
		}
	}

	// Unlinked: the section is just the row to link one.
	h.reachItem(itemPull)
	h.key("enter")
	h.pickLabel("結び付けを外す")
	if s := h.screen(); strings.Contains(s, "プルリクエスト (") || strings.Contains(s, "AI が外した") || !strings.Contains(s, "＋ PR を結び付ける") {
		t.Fatalf("after unlinking:\n%s", s)
	}
	if _, ok := h.m.list.pulls["t1"]; ok {
		t.Fatal("the list still has the mark after unlinking")
	}
	// Linked again by hand (the pull request is kept: GitHub is not asked).
	if !h.reachItem(itemAddPull) {
		t.Fatalf("no row to link:\n%s", h.screen())
	}
	h.key("enter")
	h.typeText("o/r#7")
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "プルリクエスト (1)") || !strings.Contains(s, "o/r#7") {
		t.Fatalf("after linking:\n%s", s)
	}
	if b, ok := h.m.list.pulls["t1"]; !ok || !strings.HasPrefix(b.Text(), markPull+" 要修正") {
		t.Fatalf("the list's mark after linking: %+v", b)
	}
}

// What an agent unlinked is shown apart, and the TUI can link it again.
func TestTaskPullsRemovedByAI(t *testing.T) {
	st := fixtureStore(t)
	keepTUIPull(t, st)
	ctx := context.Background()
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_7", Task: "t1", Actor: "mcp:claude", Agent: true, Remove: true}, testNow); err != nil {
		t.Fatal(err)
	}
	h := pullHarness(t, st)
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "AI が外した結び付け (1)") || strings.Contains(s, "o/r#7") {
		t.Fatalf("detail:\n%s", s)
	}
	if !h.reachItem(itemPullsRemoved) {
		t.Fatal("no row of the removed links")
	}
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "mcp:claude が外した") {
		t.Fatalf("chooser:\n%s", s)
	}
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "プルリクエスト (1)") || strings.Contains(s, "AI が外した") {
		t.Fatalf("after linking again:\n%s", s)
	}
}

// Without GitHub, nothing of it is shown, even a link left from before.
func TestTaskPullsWithoutGitHub(t *testing.T) {
	st := fixtureStore(t)
	h := pullHarness(t, st)
	h.key("enter")
	if s := h.screen(); strings.Contains(s, "PR を結び付ける") || strings.Contains(s, "プルリクエスト") {
		t.Fatalf("GitHub shown while not in use:\n%s", s)
	}
}

// A GitHub login problem is said once a run.
func TestGitHubLoginSaidOnce(t *testing.T) {
	h := newHarness(t, 140, 30)
	res := readmodel.SyncResult{Providers: []readmodel.PlaceSyncResult{{Place: "github", Error: "x", LoginProblem: true}}}
	if got := h.m.githubLoginStatus(res); got != tGitHubLoginAgain.F(h.m.lang, "asagao auth login --provider github") {
		t.Fatalf("first = %q", got)
	}
	if got := h.m.githubLoginStatus(res); got != "" {
		t.Fatalf("second = %q", got)
	}
	if githubSynced(res) || !githubSynced(readmodel.SyncResult{Providers: []readmodel.PlaceSyncResult{{Place: "github"}}}) {
		t.Fatal("githubSynced")
	}
}
