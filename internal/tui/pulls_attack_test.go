package tui

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/termsafe"
)

// hostile is a text with every kind of thing a terminal must not be given: ESC (CSI, OSC),
// BEL, a C1 CSI (0x9b), bidi overrides and isolates, tag characters, and line breaks.
const hostile = "A\x1b[31mB\x1b]0;pwn\x07C\u009bD‮E⁦F\U000e0041G\r\nH\nI\x00J"

// keepHostilePull keeps o/r#9 linked to t1 with hostile strings everywhere GitHub gives text.
func keepHostilePull(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := testNow
	p := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_9", Repo: "o/r", Number: 9, Title: hostile, Author: hostile,
		AuthorAssociation: "CONTRIBUTOR", HeadRef: hostile, State: "open", ReviewDecision: "changes_requested", CI: "failure", Unresolved: 1,
		Reviews:  []ghmodel.Review{{Author: hostile, State: "changes_requested"}},
		Requests: []ghmodel.Request{{Login: hostile}}, UpdatedAt: now.Add(-time.Hour)},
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
	if err := st.SetGitHubRefs(ctx, "gh:PR_9", open[0].Version, []string{"t1"}, false, "", now); err != nil {
		t.Fatal(err)
	}
	d := ghmodel.Details{Threads: []ghmodel.Thread{
		{Path: hostile, Line: 3, Comments: []ghmodel.Comment{{Author: hostile, Body: "\n\n" + hostile + "\n" + hostile, CreatedAt: now}, {Author: hostile, Body: hostile, CreatedAt: now}}},
		{Path: "b.go", Comments: []ghmodel.Comment{{Author: "", Body: "", CreatedAt: now}}},
		{Path: "c.go"}, // a thread without any comment
	}, Reviews: []ghmodel.ReviewBody{{Author: hostile, State: "commented", SubmittedAt: now, Body: hostile}}}
	if err := st.SaveGitHubDetails(ctx, gen, p, d, now); err != nil {
		t.Fatal(err)
	}
}

// noUnsafe fails when what is drawn carries a control character a terminal would act on.
func noUnsafe(t *testing.T, what, raw string) {
	t.Helper()
	plain := ansi.Strip(raw)
	for _, bad := range []string{"\x1b]", "\x07", "\u009b", "‮", "⁦", "\U000e0041", "\x00", "\r"} {
		if strings.Contains(plain, bad) {
			t.Errorf("%s: %q drawn", what, bad)
		}
	}
	if !strings.Contains(raw, "\x1b[") && strings.ContainsRune(raw, 0x1b) {
		t.Errorf("%s: a lone ESC drawn", what)
	}
	if strings.Contains(raw, "\x1b]0;pwn") {
		t.Errorf("%s: an OSC sequence drawn", what)
	}
}

// The list's mark, the detail's section and the reviews' screen stay on their lines and
// draw no control character, whatever GitHub sent in titles, logins, paths, texts and
// branch names.
func TestTUIPullHostileTexts(t *testing.T) {
	st := fixtureStore(t)
	keepHostilePull(t, st)
	h := pullHarness(t, st)
	const w, ht = 140, 70
	check := func(what string) {
		t.Helper()
		raw := h.m.render()
		noUnsafe(t, what, raw)
		lines := strings.Split(ansi.Strip(raw), "\n")
		if len(lines) > ht {
			t.Errorf("%s: %d lines on a screen of %d", what, len(lines), ht)
		}
		for i, l := range lines {
			if ansi.StringWidth(l) > w {
				t.Errorf("%s: line %d is %d wide", what, i, ansi.StringWidth(l))
			}
		}
	}
	check("list")
	h.key("enter")
	check("detail")
	if !h.reachItem(itemPull) {
		t.Fatalf("no pull row:\n%s", h.screen())
	}
	// The row's text sits on one line: the title's lines are not split into rows of their own.
	s := h.screen()
	if !strings.Contains(s, "o/r#9") || !strings.Contains(s, "pwn") {
		t.Fatalf("the hostile pull request is not drawn (the test checks nothing):\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "H") || strings.TrimSpace(l) == "I" {
			t.Errorf("a line break in a GitHub text made a line of its own: %q", l)
		}
	}
	h.key("enter")
	check("actions")
	h.pickLabel("レビューを読む")
	check("reviews")
	for range 30 {
		h.key("j")
		check("reviews, scrolled")
	}
	h.key("esc")
	// A narrow screen too.
	h.send(tea.WindowSizeMsg{Width: 50, Height: 30})
	check2 := h.m.render()
	noUnsafe(t, "narrow", check2)
}

// The pending and the missing rows offer unlinking only, and pressing keys at them does not
// fall over; nor does Enter after the row went away.
func TestTUIPullPendingMissingAndStaleRows(t *testing.T) {
	ctx := context.Background()
	st := fixtureStore(t)
	keepHostilePull(t, st)
	gen, _ := st.GitHubGeneration(ctx)
	// missing: GitHub says it is gone.
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Missing: []string{"PR_9"}, State: map[string]string{}}, testNow); err != nil {
		t.Fatal(err)
	}
	// pending: linked by hand before it was ever fetched.
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_never", Task: "t1", Actor: "tui"}, testNow); err != nil {
		t.Skipf("cannot link an unfetched pull request in this store: %v", err)
	}
	h := pullHarness(t, st)
	h.key("enter")
	h.showTab(tabPulls)
	s := h.screen()
	if !strings.Contains(s, "見つかりません") {
		t.Errorf("no missing row:\n%s", s)
	}
	n := len(h.m.detail.pulls.Pulls)
	if n < 2 {
		t.Fatalf("%d pull rows, want a missing and a pending one:\n%s", n, s)
	}
	for i := 0; i < n; i++ {
		h.key("g")
		for range 60 {
			if it := h.m.currentItem(); it != nil && it.kind == itemPull && it.sub == i {
				break
			}
			h.key("j")
		}
		h.key("enter")
		labels := h.pickerLabels()
		p := h.m.detail.pulls.Pulls[i]
		if (p.Missing || p.Pending) && (len(labels) != 1 || labels[0] != "結び付けを外す") {
			t.Errorf("row %d (missing %v, pending %v): %v", i, p.Missing, p.Pending, labels)
		}
		h.key("esc")
	}
	// Stale index: every pull row gone, then the actions of an index that no longer exists.
	h.m.detail.pulls.Pulls = nil
	if cmd := h.m.openPullActions(0); cmd != nil || h.m.picker != nil {
		t.Errorf("actions of a row that is not there")
	}
	h.m.openPullActions(-1)
	h.m.openPullActions(1 << 20)
	h.key("g", "enter", "esc")
}

// With GitHub not in use there is no mark, section or row, whatever a stale link says; and
// the list is as before.
func TestTUIPullNothingWithoutGitHub(t *testing.T) {
	st := fixtureStore(t)
	h := pullHarness(t, st)
	if strings.Contains(h.screen(), "[PR") || len(h.m.list.pulls) != 0 {
		t.Errorf("a mark without GitHub:\n%s", h.screen())
	}
	h.key("enter")
	for _, bad := range []string{"プルリクエスト", "PR を結び付ける", "AI が外した"} {
		if strings.Contains(h.screen(), bad) {
			t.Errorf("%q without GitHub", bad)
		}
	}
	for _, tab := range h.m.detailTabs() { // (no tab of them, and no row in another)
		h.showTab(tab)
		if tab == tabPulls || strings.Contains(h.screen(), "PR を結び付ける") || strings.Contains(h.screen(), "プルリクエスト") {
			t.Errorf("a pull row without GitHub (tab %d):\n%s", tab, h.screen())
		}
	}
}

func TestOneLineIsOneLine(t *testing.T) {
	got := oneline.String(hostile)
	if strings.ContainsAny(got, "\r\n\t\x1b\x07\u009b‮⁦") || !utf8.ValidString(got) {
		t.Errorf("%q", got)
	}
	if !termsafe.Safe(got) {
		t.Errorf("not safe: %q", got)
	}
}
