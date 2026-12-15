package app_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A reservation left without its gid is not matched with a local-only task that only
// quotes the proposal's end line in its middle: only the last line counts.
func TestProposalsReconcileFooterQuotedAttack(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一"}`, `{"kind":"subtask","name":"二"}`))
	tp, err := e.proposals().Read(e.ctx, id, 0, false)
	e.must(err)
	quote := fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 2 から (2026-12-01)", id)
	e.task(desk.NewTask{ParentGID: "1001", Name: "引用", NotesMD: "メモ:\n" + quote + "\n(引用)"})
	e.now = e.now.Add(time.Hour)
	e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
		return append(l, readmodel.AgentChatApplied{N: 2, Hash: tp.Items[1].Hash, At: e.now.Add(-time.Hour).UTC().Format(time.RFC3339)}), nil
	}))
	got, err := e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	if len(got.Items[1].Applied) != 0 || got.Items[1].Applying {
		t.Errorf("2 taken for made by a quote: %+v", got.Items[1])
	}
}
