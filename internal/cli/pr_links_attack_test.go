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

// Attack tests for `pr links` (Issue #266).

// A pull request not fetched yet shows "(not fetched)" / its id, is left out by --repo,
// and no control character reaches the table or the JSON.
func TestPRLinksPendingAndControlCharacters(t *testing.T) {
	prEnv(t)
	keepPull(t) // title and author-less strings with ESC are kept by keepPull's title
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LinkManual(ctx, "gh:PR_unfetched", "777", "mcp:claude", time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	f := fakegithub.New(t)

	out, err := runPR(t, f, "pr", "links")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "o/r#7") || !strings.HasPrefix(lines[1], "gh:PR_unfetched") ||
		!strings.Contains(lines[1], "(未取得)") || !strings.Contains(lines[1], "manual (mcp:claude)") {
		t.Fatalf("table:\n%s", out)
	}
	for _, l := range lines {
		if l != strings.TrimRight(l, " \t") {
			t.Errorf("trailing space: %q", l)
		}
	}
	t.Setenv("ASAGAO_LANG", "en")
	if out, err = runPR(t, f, "pr", "links"); err != nil || !strings.Contains(out, "(not fetched)") {
		t.Fatalf("English: %v\n%s", err, out)
	}

	// --repo leaves the pending one out
	out, err = runPR(t, f, "pr", "links", "--json", "--repo", "O/r")
	if err != nil {
		t.Fatal(err)
	}
	var got []readmodel.PullLinkPair
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if p.Pull.ID == "gh:PR_unfetched" {
			t.Errorf("pending pull with --repo: %+v", p)
		}
	}
	if len(got) != 1 {
		t.Errorf("--repo o/r pairs = %d", len(got))
	}

	// control characters of keepPull's title never reach either output
	for _, args := range [][]string{{"pr", "links"}, {"pr", "links", "--json"}} {
		o, err := runPR(t, f, args...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(o, "\x1b\x07\x00") || strings.Contains(o, "\\u001b") {
			t.Errorf("%v: control characters in\n%q", args, o)
		}
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub was asked %d times", len(f.Queries()))
	}
}

// Bad --repo values are refused without echoing them (no control characters out) and
// without reading the store's pairs; exactly 100 is fine.
func TestPRLinksRepoEdges(t *testing.T) {
	prEnv(t)
	keepPairs(t)
	f := fakegithub.New(t)
	for _, bad := range []string{"o/r\x1b[2J", "o/r#7", "", "o/r/x", " o/r"} {
		out, err := runPR(t, f, "pr", "links", "--repo", bad)
		if err == nil || strings.Contains(err.Error(), "\x1b") || strings.Contains(out, "o/r#7") {
			t.Errorf("%q: %v\n%s", bad, err, out)
		}
	}
	args := []string{"pr", "links", "--json"}
	for i := 0; i < 100; i++ {
		args = append(args, "--repo", "O/R")
	}
	if out, err := runPR(t, f, args...); err != nil || !strings.Contains(out, "gh:PR_7") {
		t.Errorf("100 --repo: %v\n%s", err, out)
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub was asked %d times", len(f.Queries()))
	}
}
