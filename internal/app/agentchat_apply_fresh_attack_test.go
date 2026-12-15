package app_test

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A proposal of another content with the same number is not the one applied (the answer
// read again gave it that number): it is not shown applied, and may be made.
func TestProposalsOtherHashSameNumberAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"今の案 1"}`))
	e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		return append(l, readmodel.AgentChatApplied{N: 1, Hash: "0123456789abcdef", GID: "desk:aaaaaaaaaaaaaaaa", By: "cli"}), nil
	}))
	tp, err := e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	if len(tp.Items[0].Applied) != 0 {
		t.Fatalf("another proposal's mark taken: %+v", tp.Items[0].Applied)
	}
	if res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Strict: true}); err != nil || len(res.Made) != 1 {
		t.Errorf("%v %+v", err, res)
	}
}

// The material is made again at each Apply, on the same Proposals too: a task taken out of
// the tree after it was read is no place any more (design-proposals.md 3 章).
func TestProposalsMaterialMadeAgainAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	child := e.task(desk.NewTask{ParentGID: "1001", Name: "手元の子"})
	id := e.chatTurn(app.AskScopeTree, "1001", proposalBlock(`{"kind":"subtask","parent":"`+child+`","name":"子の下"}`))
	p := e.proposals()
	tp, err := p.Read(e.ctx, id, 0, false)
	e.must(err)
	if !tp.Items[0].Placeable {
		t.Fatalf("not placeable at first: %+v", tp.Items[0])
	}
	e.must(e.desk().DeleteTask(e.ctx, child))
	before := e.deskCounts()
	res, err := p.Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}})
	if err != nil || len(res.Made) != 0 || len(res.NotMade) != 1 {
		t.Errorf("made into a place that is gone: %v %+v", err, res)
	}
	if e.deskCounts() != before {
		t.Errorf("written: %v → %v", before, e.deskCounts())
	}
}
