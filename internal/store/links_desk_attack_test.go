package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of pull requests linked to desk tasks (Issue #263 段 1, design 2 章・5 章・8 章).

// sendDeskAllToAsana sends desk task g (with its subtasks) to Asana and completes every
// create, as real "r1", "r2", …; it gives the real gid of each desk task by its gid.
func sendDeskAllToAsana(t *testing.T, s *Store, g string) map[string]string {
	t.Helper()
	ctx := context.Background()
	_, err := s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
	must(t, err)
	local := map[string]string{} // the placeholder → the desk task
	rows, err := s.db.QueryContext(ctx, `SELECT src_id, dst_id FROM item_links WHERE kind = 'sent' AND src_place = 'desk' AND state = 'sending'`)
	must(t, err)
	for rows.Next() {
		var d, l string
		must(t, rows.Scan(&d, &l))
		local[l] = d
	}
	must(t, rows.Err())
	rows.Close()
	ops, err := s.ListOps(ctx)
	must(t, err)
	out := map[string]string{}
	for _, op := range ops {
		d, ok := local[op.TaskGID]
		if !ok || op.Kind != outbox.KindCreateTask {
			continue
		}
		real := fmt.Sprintf("r%d", len(out)+1)
		must(t, s.CompleteCreate(ctx, op.ID, op.TaskGID, real, nil))
		out[d] = real
	}
	if len(out) != len(local) {
		t.Fatalf("completed %v of %v", out, local)
	}
	return out
}

func sentState(t *testing.T, s *Store, g string) string {
	t.Helper()
	var st string
	must(t, s.db.QueryRow(`SELECT state FROM item_links WHERE kind = 'sent' AND src_place = 'desk' AND src_id = ?`, g).Scan(&st))
	return st
}

// 8 章 3 (the store's part): a task sent between the check and the write is refused again
// in the transaction, for each place it can have gone to, and nothing is written; the
// unlink of it is refused too, and a link it had before is not removed.
func TestAttackDeskLinkSentBetweenCheckAndWrite(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ name, place, dst, state, sentTo string }{
		{"sending", "asana", "local:abc", "sending", "local:abc"},
		{"sent", "asana", "888", "done", "888"},
		{"sending to GitHub", "github", "gh:new:abcdefghijklmnopqrstuv", "sending", "gh:new:abcdefghijklmnopqrstuv"},
		{"on GitHub", "github", "gh:PVTI_x", "done", "gh:PVTI_x"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a := deskForLinks(t)
			must(t, s.DeskLinkTarget(ctx, a)) // the check passed
			must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true}, ghNow))
			_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
				VALUES('sent', 'desk', ?, ?, ?, ?)`, a, c.place, c.dst, c.state)
			must(t, err)
			for _, w := range []readmodel.ManualLink{
				{Pull: "gh:PR_b", Task: a, Actor: "mcp:x", Agent: true},
				{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true, Remove: true},
			} {
				var sent *readmodel.DeskSentError
				if err := s.SetPullLink(ctx, w, ghNow); !errors.As(err, &sent) || sent.SentTo != c.sentTo {
					t.Fatalf("%+v: %v", w, err)
				}
			}
			if st, _ := manualRow(t, s, "gh:PR_a", a); st != "active" {
				t.Errorf("the unlink went through: %s", st)
			}
			if n := linkRows(t, s, "desk", a); n != 1 {
				t.Errorf("rows = %d", n)
			}
		})
	}
}

// A desk task gone (deleted) takes no link and no unlink; nothing is written under its gid
// or one never made, and a gid of the wrong shape is no desk task.
func TestAttackDeskLinkGone(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "tui"}, ghNow))
	_, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return nil })
	must(t, err)
	for _, g := range []string{a, "desk:ffffffffffffffff", "desk:", "desk:' OR 1=1 --"} {
		if err := s.DeskLinkTarget(ctx, g); !errors.Is(err, readmodel.ErrNotFound) {
			t.Errorf("%q target: %v", g, err)
		}
		for _, remove := range []bool{false, true} {
			err := s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_z", Task: g, Actor: "mcp:x", Agent: true, Remove: remove}, ghNow)
			if !errors.Is(err, readmodel.ErrNotFound) {
				t.Errorf("%q remove=%v: %v", g, remove, err)
			}
		}
		if n := linkRows(t, s, "desk", g); g != a && n != 0 {
			t.Errorf("%q has %d rows", g, n)
		}
	}
	if n := linkRows(t, s, "desk", a); n != 1 {
		t.Errorf("the deleted one's rows = %d (kept, not shown)", n)
	}
}

// 8 章 8: the limit is counted on the desk gid, apart for a subtask; a link removed, one
// read from the text and one of an Asana task do not count; one linked already is kept at
// the limit, and a link removed is linked again at it.
func TestAttackDeskLinkLimitPerGID(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "子"}, desk.ByTUI, testNow)
	must(t, err)
	link := func(pull, task string, remove bool) error {
		return s.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "mcp:x", Agent: true, Max: 3, Remove: remove}, ghNow)
	}
	for i := range 3 {
		must(t, link(fmt.Sprintf("gh:PR_%d", i), a, false))
	}
	if err := link("gh:PR_3", a, false); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Fatalf("the fourth: %v", err)
	}
	for i := range 3 { // the subtask has its own three, the same pull requests too
		must(t, link(fmt.Sprintf("gh:PR_%d", i), sub, false))
	}
	if err := link("gh:PR_3", sub, false); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Fatalf("the subtask's fourth: %v", err)
	}
	must(t, link("gh:PR_0", a, false)) // already there: kept at the limit
	must(t, link("gh:PR_1", a, true))
	must(t, link("gh:PR_3", a, false)) // room made
	if err := link("gh:PR_1", a, false); !errors.Is(err, readmodel.ErrPullLinkLimit) {
		t.Fatalf("a removed one back at the limit: %v", err)
	}
	// What is not by hand, or not the desk's, is not counted.
	_, err = s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin)
		VALUES('ref', 'github', 'gh:PR_t', 'desk', ?, 'active', 'text')`, sub)
	must(t, err)
	must(t, link("gh:PR_1", sub, true))
	must(t, link("gh:PR_9", sub, false))
	if err := link("gh:PR_10", "r1", false); err != nil {
		t.Fatalf("an Asana task's: %v", err)
	}
}

// The dry run's count (PlanGitHubSend): the shown links of the task and its subtasks (every
// depth), a pull request once however many of them it is linked to, none for what was
// removed, nor for a task outside it (an Asana task, another desk task, an unrelated
// subtask), and none once it is sent.
func TestAttackPlanGitHubSendPulls(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	mk := func(parent, name string) string {
		s, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: parent, Name: name}, desk.ByTUI, testNow)
		must(t, err)
		return s
	}
	a := mk(g, "子A")
	b := mk(g, "子B")
	a1 := mk(a, "孫A1")
	other := mk("", "別のタスク")
	otherSub := mk(other, "別の子")
	link := func(pull, task string, remove bool) {
		t.Helper()
		must(t, st.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "mcp:x", Agent: true, Remove: remove}, ghNow))
	}
	plan := func() int {
		t.Helper()
		p, err := st.PlanGitHubSend(ctx, readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Viewer: "U_1", By: desk.ByTUI,
			Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
				body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
				return root.Name, body, err
			}})
		must(t, err)
		return p.Pulls
	}
	if n := plan(); n != 0 {
		t.Fatalf("none linked: %d", n)
	}
	link("gh:PR_1", g, false)
	link("gh:PR_1", a, false) // the same pull request on a subtask: once
	link("gh:PR_1", a1, false)
	if n := plan(); n != 1 {
		t.Fatalf("one pull request on three tasks: %d", n)
	}
	link("gh:PR_2", a1, false) // a grandchild
	link("gh:PR_3", b, false)
	_, err := st.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin)
		VALUES('ref', 'github', 'gh:PR_4', 'desk', ?, 'active', 'text')`, b) // read from the text
	must(t, err)
	if n := plan(); n != 4 {
		t.Fatalf("with subtasks and the text's: %d", n)
	}
	link("gh:PR_5", g, false)
	link("gh:PR_5", g, true) // removed by hand
	link("gh:PR_6", "r1", false)
	link("gh:PR_7", other, false)
	link("gh:PR_8", otherSub, false)
	if n := plan(); n != 4 {
		t.Fatalf("removed and others' are counted: %d", n)
	}
	link("gh:PR_3", b, true)
	if n := plan(); n != 3 {
		t.Fatalf("after one removed: %d", n)
	}
	// Sent: the dry run reads nothing (Already); the links still show while it is made, and
	// once made they stay and are not shown.
	refRows := func(place string) int {
		return count(t, st, "SELECT count(*) FROM item_links WHERE kind = 'ref' AND dst_place = '"+place+"'")
	}
	deskBefore, asanaBefore := refRows("desk"), refRows("asana")
	sendToGitHub(t, st, g, "")
	if n := plan(); n != 0 {
		t.Fatalf("sent: %d", n)
	}
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			must(t, st.GitHubCreateMade(ctx, op.ID, ghmodel.Made{ID: "PVTI_new"}, testNow))
		}
	}
	if got := shownPulls(t, st, g); len(got) != 0 {
		t.Fatalf("shown after the send: %v", got)
	}
	if n := linkRows(t, st, "desk", g); n != 2 {
		t.Fatalf("rows of the task after the send = %d", n)
	}
	// Sent to GitHub nothing moves: the rows stay on the desk gids (an item has no pull
	// requests), none is made on an Asana gid, and nothing of them is shown or fetched.
	if n := refRows("desk"); n != deskBefore {
		t.Errorf("desk rows %d -> %d", deskBefore, n)
	}
	if n := refRows("asana"); n != asanaBefore {
		t.Errorf("asana rows %d -> %d", asanaBefore, n)
	}
	for _, task := range []string{g, a, b, a1, "gh:PVTI_new", "PVTI_new"} {
		if got := shownPulls(t, st, task); len(got) != 0 {
			t.Errorf("%s shows %v", task, got)
		}
	}
	// (PR_6 of an Asana task, PR_7 and PR_8 of other desk tasks are still fetched)
	ids, err := st.GitHubPullsToRefetch(ctx)
	must(t, err)
	for _, id := range ids {
		if id != "PR_6" && id != "PR_7" && id != "PR_8" {
			t.Errorf("refetched %s of the task sent to GitHub (%v)", id, ids)
		}
	}
	if len(ids) != 3 {
		t.Errorf("refetched %v", ids)
	}
}

// 8 章 4: a desk task maybe in Asana takes links; found there, they move with it; found not
// to be there, they stay.
func TestAttackDeskLinkMaybeInAsana(t *testing.T) {
	ctx := context.Background()
	for _, found := range []bool{true, false} {
		t.Run(fmt.Sprintf("found=%v", found), func(t *testing.T) {
			s, a := deskForLinks(t)
			_, err := s.DeskSendTask(ctx, sendInput(a), desk.ByTUI, testNow)
			must(t, err)
			// no trace of the send (an older process): it comes back, maybe in Asana
			_, err = s.db.ExecContext(ctx, "DELETE FROM outbox")
			must(t, err)
			n, err := s.SettleDeskSends(ctx, testNow.Add(time.Hour))
			must(t, err)
			if n == 0 {
				t.Fatal("nothing settled")
			}
			maybe, err := s.DeskMaybeSends(ctx)
			must(t, err)
			if len(maybe) != 1 || maybe[0].GID != a {
				t.Fatalf("not maybe in Asana (%s): %+v", sentState(t, s, a), maybe)
			}
			must(t, s.DeskLinkTarget(ctx, a))
			must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_a", Task: a, Actor: "mcp:x", Agent: true, Max: 20}, ghNow))
			if got := shownPulls(t, s, a); len(got) != 1 {
				t.Fatalf("shown %v", got)
			}
			real := ""
			if found {
				real = "888"
			}
			must(t, s.DeskSettleMaybe(ctx, a, readmodel.SentTask{GID: real}, desk.ByTUI, testNow))
			if found {
				if n := linkRows(t, s, "desk", a); n != 0 {
					t.Errorf("desk rows left: %d", n)
				}
				if got := shownPulls(t, s, "888"); len(got) != 1 {
					t.Errorf("888 shows %v", got)
				}
				var sent *readmodel.DeskSentError
				if err := s.DeskLinkTarget(ctx, a); !errors.As(err, &sent) || sent.SentTo != "888" {
					t.Errorf("found, linkable still: %v", err)
				}
			} else {
				if got := shownPulls(t, s, a); len(got) != 1 {
					t.Errorf("shown %v", got)
				}
				must(t, s.DeskLinkTarget(ctx, a))
			}
		})
	}
}

// 8 章 4: a subtask and a memo task are desk tasks to link; sending the parent to Asana
// moves a subtask's links to the Asana subtask, not to the parent's; the memo task, which
// stays on the desk, keeps its own.
func TestAttackDeskLinkSubtaskAndMemo(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	sub, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "子"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "残るコメント", desk.ByTUI, testNow)
	must(t, err)
	link := func(pull, task string) {
		t.Helper()
		must(t, s.DeskLinkTarget(ctx, task))
		must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "mcp:x", Agent: true, Max: 20}, ghNow))
	}
	link("gh:PR_p", a)
	link("gh:PR_s", sub)
	link("gh:PR_both", a)
	link("gh:PR_both", sub)

	in := sendInput(a)
	in.IncludeComments = false // the comment stays on the desk, in a memo task
	_, err = s.DeskSendTask(ctx, in, desk.ByTUI, testNow)
	must(t, err)
	// being sent: the subtask is not linkable either
	var sent *readmodel.DeskSentError
	if err := s.DeskLinkTarget(ctx, sub); !errors.As(err, &sent) {
		t.Fatalf("a subtask being sent: %v", err)
	}
	// complete the creates of the task and its subtask
	local := map[string]string{}
	rows, err := s.db.QueryContext(ctx, `SELECT src_id, dst_id FROM item_links WHERE kind = 'sent' AND src_place = 'desk' AND state = 'sending'`)
	must(t, err)
	for rows.Next() {
		var d, l string
		must(t, rows.Scan(&d, &l))
		local[d] = l
	}
	rows.Close()
	ops, err := s.ListOps(ctx)
	must(t, err)
	real := map[string]string{a: "r-parent", sub: "r-sub"}
	for _, op := range ops {
		for d, l := range local {
			if op.TaskGID == l && op.Kind == outbox.KindCreateTask {
				must(t, s.CompleteCreate(ctx, op.ID, l, real[d], nil))
			}
		}
	}
	var memo string
	if err := s.db.QueryRow(`SELECT gid FROM desk_tasks WHERE memo_for = ?`, a).Scan(&memo); err != nil {
		t.Fatalf("no memo task: %v", err)
	}
	link("gh:PR_m", memo) // the memo task is a desk task not sent
	if got := shownPulls(t, s, "r-parent"); len(got) != 2 {
		t.Errorf("the parent shows %v", got)
	}
	if got := shownPulls(t, s, "r-sub"); len(got) != 2 {
		t.Errorf("the subtask shows %v", got)
	}
	if n := linkRows(t, s, "desk", a) + linkRows(t, s, "desk", sub); n != 0 {
		t.Errorf("desk rows left: %d", n)
	}
	if got := shownPulls(t, s, memo); len(got) != 1 {
		t.Errorf("the memo task shows %v", got)
	}
	// the sent ones refuse
	for _, g := range []string{a, sub} {
		if err := s.DeskLinkTarget(ctx, g); !errors.As(err, &sent) {
			t.Errorf("%s after the send: %v", g, err)
		}
	}
}

// 8 章 5: two desk tasks sent as Asana tasks that have links already, and the same pull
// request linked to both (shared), land on their own tasks without losing a row or breaking
// the unique index; the Asana task's text link stays over the desk's.
func TestAttackDeskLinksSharedPullTwoTasks(t *testing.T) {
	ctx := context.Background()
	s, a := deskForLinks(t)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "もう一つ"}, desk.ByTUI, testNow)
	must(t, err)
	for _, g := range []string{a, b} {
		must(t, s.SetPullLink(ctx, readmodel.ManualLink{Pull: "gh:PR_x", Task: g, Actor: "mcp:x", Agent: true}, ghNow))
	}
	// the Asana task the first becomes had the pair from the text; so did the desk
	for _, d := range []string{"desk", "asana"} {
		dst := a
		if d == "asana" {
			dst = "r1"
		}
		_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin)
			VALUES('ref', 'github', 'gh:PR_x', ?, ?, 'active', 'text')`, d, dst)
		must(t, err)
	}
	ra := sendDeskAllToAsana(t, s, a)
	if ra[a] != "r1" {
		t.Fatalf("real gids %v", ra)
	}
	_, err = s.DeskSendTask(ctx, sendInput(b), desk.ByTUI, testNow)
	must(t, err)
	if n := linkRows(t, s, "asana", "r1"); n != 2 { // text + manual, no duplicate
		t.Errorf("r1 rows = %d", n)
	}
	if n := linkRows(t, s, "desk", a); n != 0 {
		t.Errorf("desk rows left: %d", n)
	}
	if got := shownPulls(t, s, "r1"); len(got) != 1 {
		t.Errorf("r1 shows %v", got)
	}
	// b is being sent: its link still shows on the desk gid, and stays one row
	if got := shownPulls(t, s, b); len(got) != 1 {
		t.Errorf("b being sent shows %v", got)
	}
}
