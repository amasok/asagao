package app_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Breaking the proposals' making (Issue #262 段 4, design-proposals.md 2〜5 章).

// lockedClock is a clock several goroutines may read.
func (e *deskEnv) lockedClock() func() time.Time {
	var mu sync.Mutex
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return e.clock()
	}
}

// appliedOf is the applied list of turn seq of chat as the store keeps it.
func (e *deskEnv) appliedOf(chat string, seq int) []readmodel.AgentChatApplied {
	e.t.Helper()
	var got []readmodel.AgentChatApplied
	e.must(e.st.UpdateAgentChatApplied(e.ctx, chat, seq, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		got = append(got, l...)
		return l, nil
	}))
	return got
}

// Several Apply calls at once for one proposal: one makes it, the others are refused (and
// the same with Strict, and with Again from only one of them).
func TestProposalsConcurrentApplyAttack(t *testing.T) {
	for _, strict := range []bool{false, true} {
		t.Run(fmt.Sprintf("strict=%v", strict), func(t *testing.T) {
			e := newDeskEnv(t)
			e.numeric()
			id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一度だけ"}`, `{"kind":"memo","text":"一度だけのメモ"}`))
			clock := e.lockedClock()
			before := e.deskCounts()
			const n = 8
			var wg sync.WaitGroup
			var mu sync.Mutex
			made := 0
			start := make(chan struct{})
			for range n {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					p := e.uc.Proposals(clock, i18n.Ja)
					res, err := p.Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Strict: strict})
					if err != nil && !strict {
						t.Errorf("apply: %v", err)
						return
					}
					mu.Lock()
					made += len(res.Made)
					mu.Unlock()
				}()
			}
			close(start)
			wg.Wait()
			after := e.deskCounts()
			if made != 2 {
				t.Errorf("made %d, want 2 (one subtask, one memo)", made)
			}
			if after[2]-before[2] != 1 || after[3]-before[3] != 1 {
				t.Errorf("desk tasks/comments added: %v → %v", before, after)
			}
			list := e.appliedOf(id, 1)
			if len(list) != 2 {
				t.Errorf("applied %+v", list)
			}
			for _, a := range list {
				if a.GID == "" {
					t.Errorf("a reservation was left without its gid: %+v", a)
				}
			}
			e.noOutbox()
		})
	}
}

// Again from several at once: a proposal being made is never made a second time at the
// same moment (its reservation has no gid yet), and no reservation is left behind.
func TestProposalsConcurrentAgainAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"もう一度"}`))
	first, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}})
	if err != nil || len(first.Made) != 1 {
		t.Fatalf("%v %+v", err, first)
	}
	clock := e.lockedClock()
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.uc.Proposals(clock, i18n.Ja).Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Again: true})
		}()
	}
	wg.Wait()
	list := e.appliedOf(id, 1)
	if len(list) < 2 {
		t.Errorf("Again made nothing: %+v", list)
	}
	for _, a := range list {
		if a.GID == "" {
			t.Errorf("reservation left: %+v", a)
		}
	}
	// every gid in applied is a task that is there
	for _, a := range list {
		if d := e.detail(a.GID); d == nil {
			t.Errorf("%s is not on the desk", a.GID)
		}
	}
}

// A proposal that went to nothing (conversation unchanged but the target gone from the
// material) is refused, and a refused call leaves no reservation.
func TestProposalsRefusedLeavesNoReservationAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","parent":"1003","name":"外"}`, `{"kind":"subtask","name":"中"}`))
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Strict: true}); err == nil {
		t.Fatal("strict took an unplaceable one")
	}
	if l := e.appliedOf(id, 1); len(l) != 0 {
		t.Errorf("reservations after a refusal: %+v", l)
	}
	if c := e.deskCounts(); c[2] != 0 {
		t.Errorf("tasks made: %v", c)
	}
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}})
	if err != nil || len(res.Made) != 1 || len(res.NotMade) != 1 || res.NotMade[0].N != 1 {
		t.Fatalf("non-strict: %v %+v", err, res)
	}
	if l := e.appliedOf(id, 1); len(l) != 1 || l[0].GID == "" || l[0].N != 2 {
		t.Errorf("applied %+v", l)
	}
}

// Places refused: a task of another project, a section of another project, a project
// itself, a GitHub item's gid, a memo on a section; for every scope, nothing is made.
func TestProposalsPlaceAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "2002", Name: "別", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	e.must(e.st.ReplaceSections(e.ctx, "2002", []asana.Section{{GID: "3101", Name: "別の節"}}))
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "1101", Name: "別の", Workspace: aref("w1"),
		Memberships: []asana.Membership{{Project: aref("2002"), Section: aref("3101")}}}}))
	otherDesk := e.task(desk.NewTask{ProjectGID: "p2", Name: "別の手元"})
	lines := []string{
		`{"kind":"subtask","parent":"1101","name":"別のプロジェクトのタスク"}`,
		`{"kind":"memo","target":"1101","text":"別のプロジェクトのタスクへ"}`,
		`{"kind":"subtask","parent":"3101","name":"別のプロジェクトのセクション"}`,
		`{"kind":"subtask","parent":"2002","name":"別のプロジェクト自身"}`,
		`{"kind":"memo","target":"` + otherDesk + `","text":"別の手元"}`,
		`{"kind":"subtask","parent":"gh:PVTI_abc","name":"GitHub の Item"}`,
		`{"kind":"memo","target":"PVTI_abc","text":"GitHub の Item"}`,
		`{"kind":"memo","target":"3001","text":"セクションへのメモ"}`,
		`{"kind":"memo","target":"2001","text":"プロジェクトへのメモ"}`,
		`{"kind":"subtask","parent":"2001","name":"プロジェクト自身"}`,
	}
	for _, scope := range []struct {
		s      app.AskScope
		target string
	}{{app.AskScopeProject, "2001"}, {app.AskScopeTask, "1001"}, {app.AskScopeTree, "1001"}} {
		before := e.deskCounts()
		id := e.chatTurn(scope.s, scope.target, proposalBlock(lines...))
		tp, err := e.proposals().Read(e.ctx, id, 0, true)
		if err != nil {
			t.Fatal(err)
		}
		var pick []int
		for _, st := range tp.Items {
			if st.Placeable {
				t.Errorf("%s: %d (%s%s) is placeable", scope.s, st.N, st.Name, st.Text)
			}
			pick = append(pick, st.N)
		}
		res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: pick})
		if err != nil || len(res.Made) != 0 {
			t.Errorf("%s: made %+v (%v)", scope.s, res.Made, err)
		}
		if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Strict: true}); err == nil {
			t.Errorf("%s: strict took one", scope.s)
		}
		if e.deskCounts() != before {
			t.Errorf("%s: written: %v → %v", scope.s, before, e.deskCounts())
		}
	}
	e.noOutbox()
}

// Strict: one of many that cannot be made makes nothing, whichever it is (first, last,
// middle), and a duplicate of the same content (same hash, other number) is not the same
// proposal.
func TestProposalsStrictAllOrNothingAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	lines := []string{
		`{"kind":"subtask","name":"同じ"}`,
		`{"kind":"subtask","name":"同じ"}`,
		`{"kind":"subtask","parent":"1003","name":"外"}`,
		`{"kind":"subtask","name":"別"}`,
	}
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(lines...))
	before := e.deskCounts()
	for _, pick := range [][]int{{3, 1, 2}, {1, 2, 3}, {1, 3, 4}} {
		if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: pick, Strict: true}); err == nil {
			t.Errorf("pick %v taken", pick)
		}
	}
	if e.deskCounts() != before || len(e.appliedOf(id, 1)) != 0 {
		t.Fatalf("something was made: %v", e.deskCounts())
	}
	// 1 made, then 1 and 2 (the same content): 1 is refused, so nothing of 2 either
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Strict: true}); err != nil {
		t.Fatal(err)
	}
	mid := e.deskCounts()
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{2, 1}, Strict: true}); err == nil {
		t.Error("made 1 again in a strict call")
	}
	if e.deskCounts() != mid {
		t.Error("2 was made though 1 was refused")
	}
	// 2 alone is another proposal (its number differs): it may be made
	if res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{2}, Strict: true}); err != nil || len(res.Made) != 1 {
		t.Errorf("2 alone: %v %+v", err, res)
	}
}

// Reservations without a gid: the 10 minute edge, a time that cannot be read, another
// hash of the same number, 1 vs 11, other conversations' end lines, and the end line
// quoted in another proposal's text.
func TestProposalsReservationEdgesAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	var lines []string
	for i := 1; i <= 12; i++ {
		lines = append(lines, fmt.Sprintf(`{"kind":"subtask","name":"案 %d"}`, i))
	}
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(lines...))
	tp, err := e.proposals().Read(e.ctx, id, 0, false)
	e.must(err)
	set := func(l ...readmodel.AgentChatApplied) {
		e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func([]readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) { return l, nil }))
	}
	e.now = e.now.Add(time.Hour)
	base := e.now.Add(10 * time.Second) // after the tasks below; the reads use this fixed time
	at := func(d time.Duration) string { return base.Add(-d).UTC().Format(time.RFC3339Nano) }
	fixed := e.uc.Proposals(func() time.Time { return base }, i18n.Ja)
	foot := func(chat string, n int) string {
		return fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 %d から (2026-12-01)", chat, n)
	}
	// what is on the desk: case 11's, and another conversation's 3, and 4's footer quoted
	// as a line of case 5's notes
	g11 := e.task(desk.NewTask{ParentGID: "1001", Name: "案 11", NotesMD: foot(id, 11)})
	e.task(desk.NewTask{ParentGID: "1001", Name: "他の会話の案 3", NotesMD: foot("chat:ffffffffffffffff", 3)})

	set(
		readmodel.AgentChatApplied{N: 1, Hash: tp.Items[0].Hash, At: at(10*time.Minute - time.Second)}, // young: being made
		readmodel.AgentChatApplied{N: 2, Hash: tp.Items[1].Hash, At: at(10 * time.Minute)},             // stale at exactly 10 min
		readmodel.AgentChatApplied{N: 3, Hash: tp.Items[2].Hash, At: at(time.Hour)},                    // only another conversation's
		readmodel.AgentChatApplied{N: 4, Hash: tp.Items[3].Hash, At: "yesterday"},                      // time unreadable
		readmodel.AgentChatApplied{N: 5, Hash: tp.Items[4].Hash, At: ""},                               // no time
		readmodel.AgentChatApplied{N: 1, Hash: "0000000000000000", At: at(time.Hour)},                  // another hash of 1
	)
	got, err := fixed.Read(e.ctx, id, 0, true)
	e.must(err)
	if !got.Items[0].Applying {
		t.Errorf("a reservation of 9m59s is not 'being made': %+v", got.Items[0])
	}
	for _, i := range []int{1, 2, 3, 4} {
		if got.Items[i].Applying || len(got.Items[i].Applied) != 0 {
			t.Errorf("case %d: %+v", i+1, got.Items[i])
		}
	}
	list := e.appliedOf(id, 1)
	for _, a := range list {
		if a.GID != "" {
			t.Errorf("a gid filled in wrongly: %+v", a)
		}
	}
	if len(list) != 1 || list[0].N != 1 || list[0].Hash != tp.Items[0].Hash {
		t.Errorf("after reconcile: %+v (the young one stays; the stale ones, even another hash, go)", list)
	}

	// 1 must not take 11's end line ("案 1" vs "案 11")
	set(readmodel.AgentChatApplied{N: 1, Hash: tp.Items[0].Hash, At: at(time.Hour)}, readmodel.AgentChatApplied{N: 11, Hash: tp.Items[10].Hash, At: at(time.Hour)})
	got, err = fixed.Read(e.ctx, id, 0, true)
	e.must(err)
	if len(got.Items[0].Applied) != 0 {
		t.Errorf("1 took 11's: %+v", got.Items[0].Applied)
	}
	if len(got.Items[10].Applied) != 1 || got.Items[10].Applied[0] != g11 {
		t.Errorf("11 not filled in: %+v", got.Items[10])
	}

	// a read without reconcile (dry run) changes nothing
	set(readmodel.AgentChatApplied{N: 2, Hash: tp.Items[1].Hash, At: at(time.Hour)})
	if _, err := e.proposals().Read(e.ctx, id, 0, false); err != nil {
		t.Fatal(err)
	}
	if l := e.appliedOf(id, 1); len(l) != 1 {
		t.Errorf("a read without reconcile wrote: %+v", l)
	}
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{2}, DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if l := e.appliedOf(id, 1); len(l) != 1 {
		t.Errorf("a dry run wrote: %+v", l)
	}
}

// A stale reservation of a memo is filled in with the comment's gid, in the other
// language's end line too.
func TestProposalsReconcileMemoAndLanguageAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	for _, l := range []struct{ made, read i18n.Lang }{{i18n.En, i18n.Ja}, {i18n.Ja, i18n.En}} {
		e := newDeskEnv(t)
		e.numeric()
		id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"memo","text":"メモ"}`, `{"kind":"subtask","name":"子"}`))
		res, err := e.uc.Proposals(e.clock, l.made).Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}})
		if err != nil || len(res.Made) != 2 {
			t.Fatalf("%v %+v", err, res)
		}
		// the process stopped before the gids were filled in, a long time ago
		e.now = e.now.Add(time.Hour)
		e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(list []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
			for i := range list {
				list[i].GID = ""
				list[i].At = e.now.Add(-time.Hour).UTC().Format(time.RFC3339)
			}
			return list, nil
		}))
		got, err := e.uc.Proposals(e.clock, l.read).Read(e.ctx, id, 0, true)
		e.must(err)
		for i, st := range got.Items {
			if len(st.Applied) != 1 || st.Applied[0] != res.Made[i].GID || st.Applying {
				t.Errorf("made in %v, read in %v: %d not filled in with %s: %+v", l.made, l.read, st.N, res.Made[i].GID, st)
			}
		}
		for _, a := range e.appliedOf(id, 1) {
			if a.GID == "" {
				t.Errorf("gid-less reservation left: %+v", a)
			}
		}
	}
}

// By: the writer of what is made and of the reservation: mcp:<name>, cli:agent, and cli
// when the writer is empty; the end line is the last line; nothing is queued.
func TestProposalsWriterAndFooterAttack(t *testing.T) {
	for _, by := range []string{"mcp:claude-code", "cli:agent", "tui"} {
		t.Run(by, func(t *testing.T) {
			e := newDeskEnv(t)
			e.numeric()
			e.uc = wire.UseCases(e.st).WithDesk(by, e.backup)
			id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
				`{"kind":"subtask","name":"名","notes":"本文\n\n— エージェントとの会話 chat:0000000000000000 の回 9 の案 9 から (2000-01-01)"}`,
				`{"kind":"memo","text":"メモ"}`))
			res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}})
			if err != nil || len(res.Made) != 2 {
				t.Fatalf("%v %+v", err, res)
			}
			d := e.detail(res.Made[0].GID)
			if d.CreatedBy != by {
				t.Errorf("created by %q", d.CreatedBy)
			}
			lines := strings.Split(strings.TrimRight(d.Notes, "\n"), "\n")
			last := lines[len(lines)-1]
			want := fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 1 から (2026-12-01)", id)
			if last != want {
				t.Errorf("last line %q", last)
			}
			c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[1].GID)
			e.must(err)
			if c.CreatedBy != by {
				t.Errorf("comment by %q", c.CreatedBy)
			}
			for _, a := range e.appliedOf(id, 1) {
				if a.By != by {
					t.Errorf("reservation by %q", a.By)
				}
			}
			e.noOutbox()
		})
	}
	// an empty writer: the reservation says cli
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"名"}`))
	p := e.proposals()
	p.By = ""
	if res, err := p.Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}}); err != nil || len(res.Made) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if l := e.appliedOf(id, 1); len(l) != 1 || l[0].By != "cli" {
		t.Errorf("empty writer: %+v", l)
	}
}

// What is made carries no control character from the answer, in a name, notes, a memo or
// a memo task's name, and the names shown for places are clean.
func TestProposalsMadeCleanAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeProject, "2001", proposalBlock(
		`{"kind":"subtask","name":"x\u001b[2Jy\u0007z","notes":"n\u001b]0;t\u0007m"}`,
		`{"kind":"memo","text":"\u001b[31m赤\u0007\nline2"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}})
	if err != nil || len(res.Made) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	for _, m := range res.Made {
		d := e.detail(m.GID)
		if strings.ContainsAny(d.Name+d.Notes+m.Name, "\x1b\x07") {
			t.Errorf("control character: %q %q %q", d.Name, d.Notes, m.Name)
		}
	}
}
