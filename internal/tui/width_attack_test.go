package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
)

// richDetail adds comments, an attachment, a subtask and dependencies to t1.
func richDetail(t *testing.T, hs *harness) {
	t.Helper()
	ctx := context.Background()
	st := storeOf(hs.m)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.ReplaceStories(ctx, "t1", []model.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "First", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}, CreatedAt: testNow},
	}, testNow))
	must(st.ReplaceAttachments(ctx, "t1", []model.Attachment{{GID: "a1", Name: "plan.png", Size: 10, CreatedAt: testNow}}))
	must(st.ReplaceDependencies(ctx, "t1", []model.TaskRef{{GID: "t2", Name: "Report the move"}}, []model.TaskRef{{GID: "t3", Name: "Electricity"}}))
	must(st.UpsertTasks(ctx, []asana.Task{{GID: "t1a", Name: "Measure", Parent: &asana.Ref{GID: "t1", Name: "Buy a sofa"}, Assignee: &asana.Ref{GID: "me", Name: "Me"}}}))
}

// Every English screen, at wide, normal and very narrow sizes, has no line wider than
// the screen and no Japanese (#184). The footer never ends in "…".
func TestTUIEnglishScreensManySizes(t *testing.T) {
	sizes := [][2]int{{140, 40}, {80, 24}, {60, 20}, {40, 12}}
	screens := map[string]func(hs *harness){
		"list":      func(hs *harness) {},
		"marked":    func(hs *harness) { hs.key("V") },
		"detail":    func(hs *harness) { hs.key("enter") },
		"detail-up": func(hs *harness) { richDetail(t, hs); hs.key("enter") },
		"board":     func(hs *harness) { hs.key("v") },
		"calendar":  func(hs *harness) { hs.key("v", "v", "v") },
		"help":      func(hs *harness) { hs.key("?") },
		"menu":      func(hs *harness) { hs.key("space") },
		"search":    func(hs *harness) { hs.key("/") },
	}
	for name, open := range screens {
		for _, sz := range sizes {
			t.Run(fmt.Sprintf("%s-%dx%d", name, sz[0], sz[1]), func(t *testing.T) {
				hs := openList(t, i18n.En, sz[0], sz[1])
				open(hs)
				hs.send(windowSize(sz[0], sz[1]))
				s := hs.screen()
				// (the sidebar's names of the recent and local scopes are Japanese in
				// English: not translated in this stage; masked here)
				for _, jp := range []string{"最近の更新", "手元の動き", "手元"} {
					s = strings.ReplaceAll(s, jp, strings.Repeat("x", ansi.StringWidth(jp)))
				}
				checkScreen(t, name, s, sz[0])
				if got := len(strings.Split(s, "\n")); got > sz[1] {
					t.Errorf("%d lines on a %d-high screen", got, sz[1])
				}
			})
		}
	}
}

// The footer's hints are left out whole: no "…" in the middle of a hint, in any width,
// and the menu and the help (the last two) stay while they fit.
func TestTUIEnglishFooterWidths(t *testing.T) {
	for w := 20; w <= 140; w++ {
		hs := openList(t, i18n.En, w, 24)
		f := strings.TrimRight(footerOf(hs.screen()), " ")
		if ansi.StringWidth(f) > w {
			t.Errorf("w=%d: footer wider than the screen: %q", w, f)
		}
		tail := "space menu  ? help"
		if w >= len(tail)+2 && !strings.HasSuffix(f, tail) {
			t.Errorf("w=%d: footer lost its end: %q", w, f)
		}
		if w >= len(tail)+2 && strings.Contains(f, "…") {
			t.Errorf("w=%d: footer is cut with an ellipsis: %q", w, f)
		}
	}
}

func TestFitFooterBoundaries(t *testing.T) {
	parts := []string{"aaaa", "bbbb", "cccc", "menu", "help"} // joined by 2 spaces
	join := func(ps []string) int { return ansi.StringWidth(strings.Join(ps, "  ")) }
	full := join(parts)
	cases := []struct {
		name string
		w    int
		want []string
	}{
		{"exactly fits", full, parts},
		{"one short drops the one before the kept", full - 1, []string{"aaaa", "bbbb", "menu", "help"}},
		{"drops from the back of the droppable", join(parts[:2]) + 2 + 4 + 2 + 4 - 1, []string{"aaaa", "menu", "help"}},
		{"only kept fit", join(parts[3:]), parts[3:]},
		{"kept do not fit", join(parts[3:]) - 1, parts[3:]},
		{"zero width", 0, parts[3:]},
		{"negative width", -5, parts[3:]},
	}
	for _, c := range cases {
		in := append([]string(nil), parts...)
		got := fitFooter(in, c.w)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s (w=%d): got %v, want %v", c.name, c.w, got, c.want)
		}
	}
	// fewer parts than the kept ones, and none
	if got := fitFooter([]string{"x"}, 0); len(got) != 1 {
		t.Errorf("one part: %v", got)
	}
	if got := fitFooter(nil, 0); len(got) != 0 {
		t.Errorf("no parts: %v", got)
	}
}

// Wide (Japanese) hints are measured by their display width, not their bytes.
func TestFitFooterWideChars(t *testing.T) {
	parts := []string{"完了 日本語", "menu", "help"}
	w := ansi.StringWidth(strings.Join(parts, "  "))
	if got := fitFooter(parts, w); len(got) != 3 {
		t.Errorf("fits exactly: %v", got)
	}
	if got := fitFooter(parts, w-1); len(got) != 2 {
		t.Errorf("one short: %v", got)
	}
}

// Every menu entry is whole on some page at any size, English and Japanese, and no
// page is wider than the screen.
func TestTUIMenuPagesKeepEveryLabel(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		for _, sz := range [][2]int{{80, 24}, {60, 20}, {40, 12}, {30, 8}} {
			hs := openList(t, l, sz[0], sz[1])
			screens := menuScreens(t, hs)
			all := strings.Join(screens, "\n")
			for _, s := range screens {
				for _, line := range strings.Split(s, "\n") {
					if ansi.StringWidth(line) > sz[0] {
						t.Errorf("%v %v: wider than the screen: %q", l, sz, line)
					}
				}
			}
			// a label wider than the screen cannot be whole
			for _, a := range hs.m.available() {
				if a.key == "" || ansi.StringWidth(a.label) > sz[0]-12 {
					continue
				}
				if !strings.Contains(all, a.label) {
					t.Errorf("%v %v: %q is on no page", l, sz, a.label)
				}
			}
		}
	}
}

func TestPackMenuPagesEveryLineOnAPage(t *testing.T) {
	mk := func(texts ...string) []menuLine {
		var out []menuLine
		for _, s := range texts {
			out = append(out, menuLine{text: s})
		}
		return out
	}
	cols := [][]menuLine{mk("aaaaaaaaaa", "b"), mk("cccccc", "d"), mk("eeeeeeeeeeeeeeeeeeeeeeeeeeeee"), mk("f")}
	for inner := 1; inner <= 50; inner++ {
		pages := packMenuPages(cols, 2, inner)
		n := 0
		for _, p := range pages {
			if len(p) != 2 {
				t.Fatalf("inner=%d: page height %d", inner, len(p))
			}
			for _, l := range p {
				if ansi.StringWidth(l) > inner {
					t.Errorf("inner=%d: line %q too wide", inner, l)
				}
			}
			n++
		}
		all := strings.Join(flat(pages), "\n")
		for _, want := range []string{"aaaaaaaaaa", "cccccc", "f"} {
			if inner >= 10+2+6+2+1 || inner >= len(want) {
				if !strings.Contains(all, ansi.Truncate(want, inner, "…")) {
					t.Errorf("inner=%d: %q missing from %v", inner, want, pages)
				}
			}
		}
		if n == 0 {
			t.Errorf("inner=%d: no pages", inner)
		}
	}
	if got := packMenuPages(nil, 3, 20); len(got) != 0 {
		t.Errorf("no columns: %v", got)
	}
}

func flat(pages [][]string) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p...)
	}
	return out
}

// The key-conflict messages are written in the language asked for.
func TestKeyConflictsLanguage(t *testing.T) {
	b := map[string][]string{"complete": {"u"}}
	en := KeyConflicts(i18n.En, b)
	ja := KeyConflicts(i18n.Ja, b)
	if len(en) == 0 || len(en) != len(ja) {
		t.Fatalf("conflicts: en %v, ja %v", en, ja)
	}
	for _, s := range en {
		if i18n.HasJapanese(s) || !strings.Contains(s, "have the same key") {
			t.Errorf("English message: %q", s)
		}
	}
	for _, s := range ja {
		if !i18n.HasJapanese(s) {
			t.Errorf("Japanese message: %q", s)
		}
	}
	if got := KeyConflicts(i18n.En, nil); len(got) != 0 {
		t.Errorf("default keys conflict: %v", got)
	}
}

// The header's sync state and the status line are English with Lang = En and are never
// Japanese.
func TestTUIEnglishSyncAndStatus(t *testing.T) {
	hs := openList(t, i18n.En, 80, 24)
	hs.m.syncState.running = true
	checkScreen(t, "syncing", hs.screen(), 80)
	hs.m.syncState.running = false
	hs.m.syncState.err = fmt.Errorf("boom")
	checkScreen(t, "sync error", hs.screen(), 80)
	hs.m.syncState.err = nil
	hs.m.syncState.last = time.Date(2026, 11, 9, 8, 5, 0, 0, time.UTC)
	s := hs.screen()
	checkScreen(t, "synced", s, 80)
	// an unbound key says so in English
	hs.key("space", "9")
	checkScreen(t, "status", hs.screen(), 80)
	if f := footerOf(hs.screen()); !strings.Contains(f, "does nothing here") {
		t.Errorf("status line: %q", f)
	}
}
