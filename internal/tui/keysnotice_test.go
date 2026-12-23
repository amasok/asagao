package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// startOn starts a TUI on st as asagao does, with no step after it.
func startOn(t *testing.T, st *store.Store, keymap string, w, height int, d Deps) *harness {
	t.Helper()
	d.Now = func() time.Time { return boardNow }
	d = onStore(st, d)
	d.Keymap = keymap // (after onStore, which settles the notice for the other tests)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: w, Height: height})
	h.run(h.m.Init())
	return h
}

// syncedBefore makes st one that a version from before verbs was the default synced.
func syncedBefore(t *testing.T, st *store.Store) *store.Store {
	t.Helper()
	if err := st.SetSyncState(t.Context(), "last_sync", "2026-12-20T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	return st
}

const noticeTitle = "キーが変わりました"

// Someone who used asagao before, and never changed how it looks, sees the notice once.
func TestKeysNoticeOnce(t *testing.T) {
	t.Parallel()
	st := syncedBefore(t, newStore(t))
	h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja})
	for _, want := range []string{noticeTitle, "s s 期日 ・ s a 担当者 (前の @)", "m u 上げる (~)", "v v 次の形", "必ず確かめます", "エージェントに頼む", `[ui] keymap = "classic"`, "esc 閉じる"} {
		if !strings.Contains(h.screen(), want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	h.key("a", "d", "q", "?", " ", "j", "/")
	if !h.m.keysWin || h.m.writing() || h.m.search.active || h.m.overlay != overlayNone {
		t.Fatalf("a key got through the notice:\n%s", h.screen())
	}
	// not closed: it comes again
	if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); !h.m.keysWin {
		t.Error("it did not come again, though it was never closed")
	}
	h.key("esc")
	if strings.Contains(h.screen(), noticeTitle) {
		t.Fatalf("esc left it open:\n%s", h.screen())
	}
	if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); h.m.keysWin {
		t.Error("it came a second time")
	}
	h.key("v", "b") // the layout saved again keeps it settled
	if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); h.m.keysWin || !h.m.hideSidebar {
		t.Errorf("after the layout changed: notice %v, sidebar hidden %v", h.m.keysWin, h.m.hideSidebar)
	}
}

// The notice says nothing of a key that [keys] uses for something else.
func TestKeysNoticeFollowsKeys(t *testing.T) {
	t.Parallel()
	d := Deps{Lang: i18n.Ja, KeyBindings: map[string][]string{"complete": {"d"}, "assignee": {"@"}}}
	h := startOn(t, syncedBefore(t, newStore(t)), settings.KeymapVerbs, 160, 40, d)
	screen := h.screen()
	if !h.m.keysWin || !strings.Contains(screen, "s s 期日") {
		t.Fatalf("no notice:\n%s", screen)
	}
	for _, not := range []string{"必ず確かめます", "渡すのは enter"} {
		if strings.Contains(screen, not) {
			t.Errorf("it says %q of a key bound to something else:\n%s", not, screen)
		}
	}
}

// Someone with local projects only was here before too.
func TestKeysNoticeLocalOnly(t *testing.T) {
	t.Parallel()
	st := newStore(t)
	newDeskWriter(t, st, desk.ByTUI, boardNow).project("作業メモ")
	if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); !h.m.keysWin {
		t.Error("no notice")
	}
}

// A new user never sees it: not at the first start, not after the first sync, in the TUI or
// before it was ever opened (asagao sync).
func TestKeysNoticeNotForNewUsers(t *testing.T) {
	t.Parallel()
	for name, syncFirst := range map[string]bool{"the TUI first": false, "asagao sync first": true} {
		st := newStore(t)
		synced := func(at time.Time) {
			if err := st.SetLastSyncAt(t.Context(), at, nil); err != nil {
				t.Fatal(err)
			}
		}
		if syncFirst {
			synced(boardNow)
			synced(boardNow.Add(time.Hour))
		}
		for i := range 2 {
			if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); h.m.keysWin {
				t.Errorf("%s: start %d shows it", name, i+1)
			}
			synced(boardNow.Add(2 * time.Hour))
		}
	}
}

// classic shows no window; it says at every start when its keys go away, and the notice
// comes when the user moves to verbs.
func TestClassicSaysWhenItEnds(t *testing.T) {
	t.Parallel()
	st := syncedBefore(t, boardStore(t))
	for range 2 {
		h := startOn(t, st, settings.KeymapClassic, 160, 40, Deps{Lang: i18n.Ja})
		if h.m.keysWin || !strings.Contains(h.screen(), "今までのキーは "+ClassicEnds+" でなくなります") {
			t.Fatalf("classic: window %v\n%s", h.m.keysWin, h.screen())
		}
		h.key("b") // (its layout is saved)
	}
	if h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja}); !h.m.keysWin {
		t.Error("verbs after classic: no notice")
	}
	h := startOn(t, st, settings.KeymapClassic, 160, 40, Deps{Lang: i18n.Ja, KeyBindings: map[string][]string{"sidebar": {"x"}}})
	if !strings.Contains(h.m.status, "sidebar") || !strings.Contains(h.m.status, ClassicEnds) {
		t.Errorf("with keys in conflict: %q", h.m.status)
	}
}

// What another process asks to open waits behind the notice, and what the command line
// asked for is opened under it.
func TestKeysNoticeAndOpen(t *testing.T) {
	t.Parallel()
	st := syncedBefore(t, boardStore(t))
	h := startOn(t, st, settings.KeymapVerbs, 160, 40, Deps{Lang: i18n.Ja, Start: StartAt{Project: "採用 2027"}})
	if !h.m.keysWin || h.m.currentScope().project != "hire" {
		t.Fatalf("notice %v, open %q", h.m.keysWin, h.m.currentScope().project)
	}
	reply := make(chan string, 1)
	h.send(Arrived(OpenRequest{From: desk.ByCLI, StartAt: StartAt{Project: "Web サイト改修"}}, reply))
	if h.m.currentScope().project != "hire" || h.m.arrive.held == nil {
		t.Fatalf("moved behind the notice to %q (held %v)", h.m.currentScope().project, h.m.arrive.held)
	}
	h.key("esc")
	if h.m.keysWin || h.m.arrive.askFor == nil {
		t.Errorf("closed: notice %v, asked %v", h.m.keysWin, h.m.arrive.askFor)
	}
}

// classic ends in v0.22.0, and the docs of both languages say so wherever they say when.
func TestClassicEndsInDocs(t *testing.T) {
	t.Parallel()
	if ClassicEnds != "v0.22.0" {
		t.Errorf("classic ends in %s", ClassicEnds)
	}
	for _, path := range []string{filepath.Join("..", "..", "docs", "tui.md"), filepath.Join("..", "..", "docs", "en", "tui.md")} {
		doc, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(doc), ClassicEnds); n != 3 {
			t.Errorf("%s says %s %d times, want 3 (the way back, the settings and their list)", path, ClassicEnds, n)
		}
	}
}

// Every size shows how to go back and how to close it.
func TestKeysNoticeSizes(t *testing.T) {
	t.Parallel()
	st := syncedBefore(t, newStore(t))
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, size := range [][2]int{{160, 40}, {90, 24}, {60, 40}, {50, 24}, {40, 24}, {60, 12}, {40, 10}} {
			h := startOn(t, st, settings.KeymapVerbs, size[0], size[1], Deps{Lang: l})
			s := h.screen()
			if !strings.Contains(s, "keymap") || !strings.Contains(s, "esc") || strings.Count(s, "\n")+1 != size[1] {
				t.Errorf("%v %v: %d lines\n%s", l, size, strings.Count(s, "\n")+1, s)
			}
			if size[1] > 12 && strings.Contains(s, "…\u0020│") {
				t.Errorf("%v %v: something is cut\n%s", l, size, s)
			}
		}
	}
}
