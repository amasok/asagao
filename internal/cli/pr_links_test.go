package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

// pr links (Issue #266, design 2 章, 7 章 3・4).

// keepPairs keeps PR_7 linked to prCLITask from its text (keepPull), and linked by hand to
// task 999 by an agent, then removed from task 888 by the TUI.
func keepPairs(t *testing.T) {
	t.Helper()
	keepPull(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	if err := st.LinkManual(ctx, "gh:PR_7", "999", "cli:agent", now); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkManual(ctx, "gh:PR_7", "888", "tui", now); err != nil {
		t.Fatal(err)
	}
	if err := st.UnlinkManual(ctx, "gh:PR_7", "888", "tui", now); err != nil {
		t.Fatal(err)
	}
}

func TestPRLinksJSON(t *testing.T) {
	prEnv(t)
	keepPairs(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "pr", "links", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got []readmodel.PullLinkPair
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	type k struct {
		task, link, actor string
		removed           bool
	}
	var keys []k
	for _, p := range got {
		keys = append(keys, k{p.Task, p.Link, p.Actor, p.Removed})
		if p.Pull.ID != "gh:PR_7" || p.Pull.Repo != "o/r" || p.Pull.Number != 7 || !p.Pull.External ||
			p.Pull.URL != "https://github.com/o/r/pull/7" || p.Pull.State != "open" {
			t.Errorf("pull %+v", p.Pull)
		}
	}
	want := []k{{prCLITask, "text", "", false}, {"888", "manual", "tui", true}, {"999", "manual", "cli:agent", false}}
	if len(keys) != len(want) || keys[0] != want[0] || keys[1] != want[1] || keys[2] != want[2] {
		t.Fatalf("pairs %v, want %v", keys, want)
	}
	for _, unwanted := range []string{"reviews", "threads", "\\u001b", "\x1b"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("%q in\n%s", unwanted, out)
		}
	}
	// the other case of the repository, repeated with another: the same
	out2, err := runPR(t, f, "pr", "links", "--json", "--repo", "O/R", "--repo", "x/y")
	if err != nil || out2 != out {
		t.Errorf("--repo O/R: %v\n%s", err, out2)
	}
	out, err = runPR(t, f, "pr", "links", "--json", "--repo", "x/y")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Errorf("--repo x/y: %v\n%s", err, out)
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub was asked %d times", len(f.Queries()))
	}
}

func TestPRLinksTable(t *testing.T) {
	prEnv(t)
	keepPairs(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "pr", "links")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "o/r#7") || !strings.Contains(lines[0], prCLITask) ||
		!strings.HasSuffix(lines[0], "text") || !strings.HasSuffix(lines[1], "manual (tui)  外した") ||
		!strings.HasSuffix(lines[2], "manual (cli:agent)") || !strings.Contains(lines[0], "  open  ") {
		t.Fatalf("table:\n%s", out)
	}
	t.Setenv("ASAGAO_LANG", "en")
	out, err = runPR(t, f, "pr", "links")
	if err != nil || !strings.Contains(out, "manual (tui)  removed") {
		t.Fatalf("English: %v\n%s", err, out)
	}
}

func TestPRLinksErrors(t *testing.T) {
	prEnv(t)
	keepPairs(t)
	f := fakegithub.New(t)
	out, err := runPR(t, f, "pr", "links", "--repo", "asagao")
	if err == nil || !strings.Contains(err.Error(), "--repo は owner/name の形で指定してください") || strings.Contains(out, "o/r#7") {
		t.Fatalf("bad --repo: %v\n%s", err, out)
	}
	args := []string{"pr", "links"}
	for i := 0; i < 101; i++ {
		args = append(args, "--repo", "o/r")
	}
	if out, err = runPR(t, f, args...); err == nil || !strings.Contains(err.Error(), "100") {
		t.Fatalf("101 --repo: %v\n%s", err, out)
	}
}

// Logged out, the links left are not shown (as task show).
func TestPRLinksLoggedOut(t *testing.T) {
	prEnv(t)
	keepPairs(t)
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.LogoutGitHub(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	f := fakegithub.New(t)
	out, err := runPR(t, f, "pr", "links", "--json")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("logged out --json: %v\n%s", err, out)
	}
	out, err = runPR(t, f, "pr", "links")
	if err != nil || strings.TrimSpace(out) != "結び付けはありません" {
		t.Fatalf("logged out: %v\n%s", err, out)
	}
}
