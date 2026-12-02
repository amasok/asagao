package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// Asana's reset (asagao reset, TUI I) leaves GitHub's cache and the links alone: a task's
// gid is the same after syncing again.
func TestAttackAsanaResetKeepsGitHub(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	w := readmodel.GitHubSave{
		Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "111"})},
		State: map[string]string{"pulls:o/r": "2026-12-02T09:00:00Z", "viewer_id": "U_me"},
	}
	if _, err := st.SaveGitHub(ctx, 0, w, ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkManual(ctx, "gh:PR_a", "222", "tui", ghNow); err != nil {
		t.Fatal(err)
	}
	if err := st.SetGitHubRefs(ctx, "gh:PR_a", ghVersion(t, st, "gh:PR_a"), []string{"111"}, false, "", ghNow); err != nil {
		t.Fatal(err)
	}
	gen, _ := st.GitHubGeneration(ctx)
	if _, err := st.Reset(ctx, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls"); n != 1 {
		t.Errorf("gh_pulls after the reset: %d", n)
	}
	if n := count(t, st, "SELECT count(*) FROM item_links WHERE state = 'active'"); n != 2 {
		t.Errorf("active links after the reset: %d", n)
	}
	if s, _ := st.GitHubState(ctx); s["viewer_id"] != "U_me" {
		t.Errorf("state after the reset: %v", s)
	}
	if g, _ := st.GitHubGeneration(ctx); g != gen {
		t.Errorf("generation moved: %d -> %d", gen, g)
	}
}

// What GitHub's users wrote (title, branch, login, a custom ID read from the text) comes
// out of the store without terminal control characters, whatever was written.
func TestAttackControlCharsAreReadSafe(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	const evil = "x\x1b]0;pwned\x07\x1b[31m\u009b2J\x00\x7f"
	p := pulled("PR_evil", ghNow, readmodel.PullRef{CustomID: "ENG-" + evil + "1"})
	p.Title, p.Author, p.HeadRef = evil+"title", evil+"login", evil+"branch"
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}}, ghNow); err != nil {
		t.Fatal(err)
	}
	bad := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return r == 0x1b || r == 0x07 || r == 0 || r == 0x7f || (r >= 0x80 && r <= 0x9f) })
	}
	var title, author, branch string
	if err := st.db.QueryRowContext(ctx, "SELECT title, author, head_ref FROM gh_pulls WHERE id = 'gh:PR_evil'").Scan(&title, &author, &branch); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{title, author, branch} {
		if bad(s) {
			t.Errorf("control characters read back: %q", s)
		}
	}
	open, err := st.GitHubOpenRefs(ctx)
	if err != nil || len(open) != 1 || len(open[0].Refs) != 1 {
		t.Fatalf("open = %+v, %v", open, err)
	}
	if bad(open[0].Refs[0].CustomID) {
		t.Errorf("control characters in a custom ID: %q", open[0].Refs[0].CustomID)
	}
}
