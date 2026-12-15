package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Pull requests linked to desk tasks (Issue #263 段 1, design 2 章・5 章).

// deskForLinks is a store with a desk task (a project of its own), linkable.
func deskForLinks(t *testing.T) (*Store, string) {
	t.Helper()
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "PR を結ぶ"}, desk.ByTUI, testNow)
	must(t, err)
	return s, a
}

func linkRows(t *testing.T, s *Store, place, task string) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRowContext(context.Background(), `SELECT count(*) FROM item_links WHERE kind = 'ref' AND dst_place = ? AND dst_id = ?`,
		place, task).Scan(&n))
	return n
}

func shownPulls(t *testing.T, s *Store, task string) []string {
	t.Helper()
	m, err := s.TaskPulls(context.Background(), []string{task})
	must(t, err)
	var out []string
	for _, p := range m[task] {
		out = append(out, p.ID)
	}
	return out
}

// sendDeskToAsana sends desk task g to Asana as real, as a send that went does.
func sendDeskToAsana(t *testing.T, s *Store, g, real string) {
	t.Helper()
	ctx := context.Background()
	res, err := s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.TaskGID == res.TaskGID {
			must(t, s.CompleteCreate(ctx, op.ID, res.TaskGID, real, nil))
			return
		}
	}
	t.Fatalf("no create of %s", res.TaskGID)
}

// 8 章 1: a desk task is linked by hand (dst_place 'desk'), shown, and unlinked.
func TestDeskTaskPullLink(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true, Max: 20}, ghNow))
	if n := linkRows(t, s, "desk", a); n != 1 {
		t.Fatalf("desk rows = %d", n)
	}
	if got := shownPulls(t, s, a); len(got) != 1 || got[0] != "gh:PR_a" {
		t.Fatalf("shown %v", got)
	}
	if ok, err := s.PullLinked(ctx, "gh:PR_a", a); err != nil || !ok {
		t.Fatalf("PullLinked = %v %v", ok, err)
	}
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true, Remove: true}, ghNow))
	if got := shownPulls(t, s, a); len(got) != 0 {
		t.Fatalf("shown after unlink %v", got)
	}
	removed, err := s.PullsRemovedByAI(ctx, a)
	must(t, err)
	if len(removed) != 1 || removed[0].Task != a {
		t.Fatalf("removed by AI %+v", removed)
	}
}

// 8 章 8: a desk task takes 20 by hand, counted on its own gid.
func TestDeskTaskPullLinkMax(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	link := func(pull, task string) error {
		return s.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "mcp:x", Agent: true, Max: 2}, ghNow)
	}
	must(t, link("gh:PR_1", "777")) // an Asana task's do not count
	must(t, link("gh:PR_1", a))
	must(t, link("gh:PR_2", a))
	if err := link("gh:PR_3", a); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Fatalf("the third: %v", err)
	}
}

// 8 章 2: a desk task being sent, sent to Asana or to GitHub, or gone is refused, with
// nothing written.
func TestDeskTaskPullLinkRefused(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ name, state, place, dst string }{
		{"sending", "sending", "asana", "local:abc"},
		{"sent", "done", "asana", "777"},
		{"to GitHub", "done", "github", "gh:PVTI_x"},
		{"sending to GitHub", "sending", "github", "gh:new:x"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a := deskForLinks(t)
			_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
				VALUES('sent', 'desk', ?, ?, ?, ?)`, a, c.place, c.dst, c.state)
			must(t, err)
			for _, check := range []func() error{
				func() error { return s.DeskLinkTarget(ctx, a) },
				func() error {
					return s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow)
				},
				func() error {
					return s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui", Remove: true}, ghNow)
				},
			} {
				var sent *readmodel.DeskSentError
				if err := check(); !errors.As(err, &sent) || sent.SentTo != c.dst {
					t.Fatalf("got %v", err)
				}
			}
			if n := linkRows(t, s, "desk", a); n != 0 {
				t.Fatalf("rows = %d", n)
			}
		})
	}
	s, _ := deskForLinks(t)
	if err := s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: "desk:0123456789abcdef", Actor: "tui"}, ghNow); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a desk task not there: %v", err)
	}
	// maybe in Asana (照合待ち): still the desk's
	s, a := deskForLinks(t)
	setSent(t, s, a, sendMaybe, "", "2026-12-01T00:00:00Z")
	must(t, s.DeskLinkTarget(ctx, a))
}

// 8 章 3: the desk task was put in Asana between the check and the write: the write is
// refused, and leaves no row on the desk gid.
func TestDeskTaskPullLinkSentMeanwhile(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.DeskLinkTarget(ctx, a))
	sendDeskToAsana(t, s, a, "777")
	var sent *readmodel.DeskSentError
	err := s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true}, ghNow)
	if !errors.As(err, &sent) || sent.SentTo != "777" {
		t.Fatalf("got %v", err)
	}
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Fatalf("rows = %d", n)
	}
}

// 8 章 4・6: put in Asana, the desk task's links (by hand, read from the text, removed by
// an AI) move to the Asana task with their actors; a send that came back leaves them.
func TestDeskTaskLinksMoveWhenSent(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true}, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: a, Actor: "cli:agent", Agent: true, Remove: true}, ghNow))
	_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin)
		VALUES('ref', 'github', 'gh:PR_c', 'desk', ?, 'active', 'text')`, a)
	must(t, err)

	// sent, then discarded: it comes back, its links stay
	res, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.TaskGID == res.TaskGID {
			must(t, s.DiscardOp(ctx, op.ID))
		}
	}
	if n := linkRows(t, s, "desk", a); n != 3 {
		t.Fatalf("after coming back: desk rows = %d", n)
	}
	if got := shownPulls(t, s, a); len(got) != 2 {
		t.Fatalf("after coming back: shown %v", got)
	}

	sendDeskToAsana(t, s, a, "777")
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Fatalf("desk rows left: %d", n)
	}
	if got := shownPulls(t, s, "777"); len(got) != 2 {
		t.Fatalf("777 shows %v", got)
	}
	if st, by := manualRow(t, s, "gh:PR_a", "777"); st != "active" || by != "mcp:x" {
		t.Fatalf("PR_a %s by %s", st, by)
	}
	removed, err := s.PullsRemovedByAI(ctx, "777")
	must(t, err)
	if len(removed) != 1 || removed[0].Actor != "cli:agent" {
		t.Fatalf("removed by AI %+v", removed)
	}
}

// 8 章 5 (design 5.2): the Asana task it became had the pair already: the TUI's stays over
// an AI's; of two AIs', the newer; of the text, the Asana task's.
func TestDeskTaskLinksMergeWhenSent(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	later := ghNow.Add(60e9)
	// the TUI removed PR_a from 777; an AI linked it to the desk task later
	must(t, s.UnlinkManual(ctx, "gh:PR_a", "777", desk.ByTUI, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true}, later))
	// the TUI linked PR_b to the desk task; an AI removed it from 777 later
	must(t, s.LinkManual(ctx, "gh:PR_b", a, desk.ByTUI, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: "777", Actor: "mcp:x", Agent: true, Remove: true}, later))
	// two AIs: the desk's is newer
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_c", Task: "777", Actor: "mcp:x", Agent: true, Remove: true}, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_c", Task: a, Actor: "cli:agent", Agent: true}, later))

	sendDeskToAsana(t, s, a, "777")
	if st, by := manualRow(t, s, "gh:PR_a", "777"); st != "removed" || by != desk.ByTUI {
		t.Errorf("PR_a %s by %s", st, by)
	}
	if st, by := manualRow(t, s, "gh:PR_b", "777"); st != "active" || by != desk.ByTUI {
		t.Errorf("PR_b %s by %s", st, by)
	}
	if st, by := manualRow(t, s, "gh:PR_c", "777"); st != "active" || by != "cli:agent" {
		t.Errorf("PR_c %s by %s", st, by)
	}
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Errorf("desk rows left: %d", n)
	}
	if n := linkRows(t, s, "asana", "777"); n != 3 {
		t.Errorf("777 rows = %d", n)
	}
}

// 8 章 7: sent to GitHub, its links stay on the desk gid, shown nowhere and not fetched
// again; the dry run counts them before.
func TestDeskTaskLinksStayWhenSentToGitHub(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: a, Actor: "tui"}, ghNow))
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_b", Task: a, Actor: "tui", Remove: true}, ghNow))
	n, err := shownPullsOfTx(ctx, s.db, []string{a, "777"})
	must(t, err)
	if n != 1 {
		t.Fatalf("not carried = %d", n)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, a)
	must(t, err)
	if got := linkRows(t, s, "desk", a); got != 2 {
		t.Fatalf("rows = %d", got)
	}
	if got := shownPulls(t, s, a); len(got) != 0 {
		t.Fatalf("shown %v", got)
	}
	ids, err := s.GitHubPullsToRefetch(ctx)
	must(t, err)
	if len(ids) != 0 {
		t.Fatalf("refetched %v", ids)
	}
	if n, err := shownPullsOfTx(ctx, s.db, []string{a}); err != nil || n != 0 {
		t.Fatalf("counted %d %v", n, err)
	}
}

// 8 章 7b (by hand): deleted, its links are kept, not shown nor fetched; put back, shown.
func TestDeskTaskLinksDeletedAndRestored(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow))
	var kept readmodel.DeskRows
	_, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if got := linkRows(t, s, "desk", a); got != 1 {
		t.Fatalf("rows = %d", got)
	}
	if ids, err := s.GitHubPullsToRefetch(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("refetched %v %v", ids, err)
	}
	_, err = s.DeskRestore(ctx, kept, desk.ByTUI, testNow)
	must(t, err)
	if got := shownPulls(t, s, a); len(got) != 1 {
		t.Fatalf("shown after restore %v", got)
	}
	if ids, err := s.GitHubPullsToRefetch(ctx); err != nil || len(ids) != 1 {
		t.Fatalf("refetched %v %v", ids, err)
	}
}
