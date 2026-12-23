package tui

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// A long text in the window, the screen made tiny and large again: nothing is drawn wider
// than the screen, the text is whole, and it is sent as written.
func TestGitHubCommentAttackTinyScreens(t *testing.T) {
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{})
		h.openGitHubProject("acme/1")
		h.key("c")
		text := strings.Repeat("長いコメントです。", 400) + "\n\n```\n\tcode\n```\n最後"
		h.send(tea.PasteMsg{Content: text})
		for _, size := range [][2]int{{30, 10}, {20, 6}, {10, 4}, {1, 1}, {160, 40}} {
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			out := h.m.render()
			if size[0] < 30 {
				continue // (too small to draw anything of use: only that it does not stop)
			}
			for i, line := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(line); w > size[0] {
					t.Errorf("%s %v: line %d is %d wide", keymap, size, i, w)
				}
			}
		}
		h.key("enter")
		q := githubComments(t, st)
		if len(q) != 1 || !strings.Contains(q[0].Body, "最後") || strings.Count(q[0].Body, "長いコメントです。") != 400 {
			t.Errorf("%s: queued %d (%s)", keymap, len(q), h.m.status)
		}
	}
}

// The item goes (a sync) while the comment is written: nothing is queued, and what was
// typed is kept in a file.
func TestGitHubCommentAttackItemGoneWhileWritten(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	h.key("c")
	h.typeText("消える前に書いた")
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("DELETE FROM gh_project_items"); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	if q := githubComments(t, st); len(q) != 0 {
		t.Fatalf("queued %d", len(q))
	}
	_, rest, ok := strings.Cut(h.m.status, "内容は ")
	path, _, _ := strings.Cut(rest, " に残しました")
	b, err := os.ReadFile(path)
	if !ok || err != nil || string(b) != "消える前に書いた" {
		t.Errorf("said %q (%v)", h.m.status, err)
	}
	_ = os.Remove(path)
}

// A comment dropped from the unsent tab leaves the item's comments, is never pushed, and
// its record has no marker.
func TestGitHubCommentAttackDropped(t *testing.T) {
	h, st := detailJa(t, 160, 40)
	h.openGitHubProject("acme/1")
	h.key("c")
	h.typeText("やめるコメント")
	h.key("enter")
	q := githubComments(t, st)
	if len(q) != 1 || len(h.m.githubUnsentTalk("gh:PVTI_1", 60)) != 1 {
		t.Fatalf("queued %d", len(q))
	}
	h.openTab(sectionUnsent)
	h.key("d", "down", "enter")
	if len(githubComments(t, st)) != 0 {
		h.key("y")
	}
	if n := len(githubComments(t, st)); n != 0 {
		t.Fatalf("not dropped: %d\n%s", n, h.screen())
	}
	if ops, err := st.PendingGitHubOps(context.Background()); err != nil || len(ops) != 0 {
		t.Errorf("%+v %v", ops, err)
	}
	if n := len(h.m.githubUnsentTalk("gh:PVTI_1", 60)); n != 0 {
		t.Errorf("%d still shown in the comments", n)
	}
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var records int
	if err := db.QueryRow("SELECT count(*) FROM discarded_changes WHERE payload LIKE '%asagao:send%'").Scan(&records); err != nil || records != 0 {
		t.Errorf("%d records hold the marker (%v)", records, err)
	}
}
