package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Many writers (two stores on one file, as two processes) link the 20th pull request to a
// task at the same time: never more than Max end up active; a refused one is the limit's
// error or a busy store, nothing else.
func TestSetPullLinkMaxConcurrent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	newFile(t, path)
	a, err := Open(ctx, path)
	must(t, err)
	defer a.Close()
	b, err := Open(ctx, path)
	must(t, err)
	defer b.Close()
	for i := range 18 {
		must(t, a.SetPullLink(ctx, readmodel.ManualLink{Pull: fmt.Sprintf("gh:PR_%d", i), Task: "111", Actor: "tui", Max: 20}, ghNow))
	}
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := a
			if i%2 == 1 {
				st = b
			}
			errs[i] = st.SetPullLink(ctx, readmodel.ManualLink{Pull: fmt.Sprintf("gh:PR_n%d", i), Task: "111", Actor: "mcp:x", Agent: true, Max: 20}, ghNow)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, readmodel.ErrPullLinkLimit):
		case strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy"):
			t.Logf("busy: %v", err)
		default:
			t.Errorf("unexpected: %v", err)
		}
	}
	if n := count(t, a, "SELECT count(*) FROM item_links WHERE origin = 'manual' AND state = 'active' AND dst_id = '111'"); n > 20 || n != 18+ok {
		t.Errorf("active = %d (succeeded %d)", n, ok)
	}
}

// The boundary: the 20th is linked, the 21st is not, relinking one already active is no new
// one, and a removed one comes back only while there is room.
func TestSetPullLinkMaxBoundary20(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	link := func(i int, actor string) error {
		return st.SetPullLink(ctx, readmodel.ManualLink{Pull: fmt.Sprintf("gh:PR_%d", i), Task: "111", Actor: actor, Agent: actor != "tui", Max: 20}, ghNow)
	}
	for i := range 20 {
		must(t, link(i, "mcp:x"))
	}
	for _, actor := range []string{"mcp:x", "tui"} {
		if err := link(20, actor); !errors.Is(err, readmodel.ErrPullLinkLimit) {
			t.Errorf("21st by %s: %v", actor, err)
		}
	}
	must(t, link(19, "mcp:x"))
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_0", Task: "111", Actor: "mcp:x", Agent: true, Remove: true}, ghNow))
	must(t, link(20, "mcp:x"))
	if err := link(0, "mcp:x"); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Errorf("a removed one back without room: %v", err)
	}
	if s, _ := manualRow(t, st, "gh:PR_0", "111"); s != "removed" {
		t.Errorf("refused link changed the row: %s", s)
	}
	// An unlink is never refused for the limit.
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_1", Task: "111", Actor: "tui", Remove: true}, ghNow))
}

// A refused link (limit, TUI's decision, old generation) keeps the fetched pull request
// out of the cache too.
func TestSetPullLinkRefusedWritesNothing(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	must(t, st.UnlinkManual(ctx, "gh:PR_n", "111", "tui", ghNow))
	fp := &readmodel.FetchedPull{Pull: pulled("PR_n", ghNow), Generation: 0}
	err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_n", Task: "111", Actor: "mcp:x", Agent: true, Max: 20, Fetched: fp}, ghNow)
	if !errors.Is(err, readmodel.ErrPullUnlinkedInTUI) {
		t.Fatal(err)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_pulls"); n != 0 {
		t.Errorf("a refused link kept %d pull requests", n)
	}
	for i := range 2 {
		must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: fmt.Sprintf("gh:PR_%d", i), Task: "222", Actor: "tui", Max: 2}, ghNow))
	}
	err = st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_n", Task: "222", Actor: "mcp:x", Agent: true, Max: 2, Fetched: fp}, ghNow)
	if !errors.Is(err, readmodel.ErrPullLinkLimit) || count(t, st, "SELECT count(*) FROM gh_pulls") != 0 {
		t.Errorf("limit: %v", err)
	}
}

// An agent's unlink of a pair the TUI linked fails whichever way it is asked, and an
// agent's unlink of a text-read pair hides it without touching what the TUI decided on
// other pairs. The TUI can always put it back.
func TestSetPullLinkAgentUnlinkTextPair(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	_, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pulled("PR_a", ghNow, readmodel.PullRef{TaskGID: "111"})}}, ghNow)
	must(t, err)
	must(t, st.SetGitHubRefs(ctx, "gh:PR_a", ghVersion(t, st, "gh:PR_a"), []string{"111"}, false, "", ghNow))
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); len(got) != 1 {
		t.Fatalf("text link: %v", got)
	}
	must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: "111", Actor: "mcp:x", Agent: true, Remove: true}, ghNow))
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); len(got) != 0 {
		t.Errorf("still shown: %v", got)
	}
	// The TUI links a second pair; the agent's removal of the first does not reach it.
	must(t, st.LinkManual(ctx, "gh:PR_a", "222", "tui", ghNow))
	if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: "222", Actor: "mcp:x", Agent: true, Remove: true}, ghNow); !errors.Is(err, readmodel.ErrPullLinkedInTUI) {
		t.Errorf("removed the TUI's link: %v", err)
	}
	must(t, st.LinkManual(ctx, "gh:PR_a", "111", "tui", ghNow))
	if got, _ := st.GitHubLinkedTasks(ctx, "gh:PR_a"); len(got) != 2 {
		t.Errorf("the TUI could not put it back: %v", got)
	}
}
