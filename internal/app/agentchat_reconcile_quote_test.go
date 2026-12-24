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
		return append(l, readmodel.AgentChatApplied{N: 2, Hash: tp.Items[1].Hash, By: deskBy, At: e.now.Add(-time.Hour - time.Minute).UTC().Format(time.RFC3339)}), nil
	}))
	got, err := e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	if len(got.Items[1].Applied) != 0 || got.Items[1].Applying {
		t.Errorf("2 taken for made by a quote: %+v", got.Items[1])
	}
}

// Nor with a local-only task or comment that has the end line as its last one but was
// written by another, or not while the proposal was being made (Issue #427); what was made
// is still found among them.
func TestProposalsReconcileOthersFooterAttack(t *testing.T) {
	for _, kind := range []string{"task", "comment"} {
		for _, tc := range []struct {
			name  string
			by    string
			after time.Duration // written this long after the reservation
			want  bool
		}{
			{"the user's", desk.ByTUI, time.Second, false},
			{"another agent's", "mcp:other", time.Second, false},
			{"before", deskBy, -time.Second, false},
			{"when it was no longer being made", deskBy, app.ProposalApplyingFor, false},
			{"what was made", deskBy, time.Second, true},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				e := newDeskEnv(t)
				e.numeric()
				id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一"}`))
				tp, err := e.proposals().Read(e.ctx, id, 0, false)
				e.must(err)
				at := e.now.Add(time.Hour)
				write := func(by string, when time.Time) string {
					d := e.uc.WithDesk(by, t.TempDir()).Desk(func() time.Time { return when })
					end := fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 1 から (2026-12-01)", id)
					var g string
					if kind == "task" {
						g, err = d.CreateTask(e.ctx, desk.NewTask{ParentGID: "1001", Name: "写し", NotesMD: "メモ\n\n" + end})
					} else {
						g, err = d.AddComment(e.ctx, "1001", "メモ\n\n"+end)
					}
					e.must(err)
					return g
				}
				g := write(tc.by, at.Add(tc.after))
				if tc.want { // a copy of it made a little later is not taken instead
					write(deskBy, at.Add(tc.after+time.Minute))
				}
				e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
					return append(l, readmodel.AgentChatApplied{N: 1, Hash: tp.Items[0].Hash, By: deskBy, At: at.UTC().Format(time.RFC3339Nano)}), nil
				}))
				e.now = at.Add(time.Hour)
				got, err := e.proposals().Read(e.ctx, id, 0, true)
				e.must(err)
				st := got.Items[0]
				if tc.want && (len(st.Applied) != 1 || st.Applied[0] != g) {
					t.Errorf("what was made (%s) not found: %+v", g, st)
				}
				if !tc.want && (len(st.Applied) != 0 || st.Applying) {
					t.Errorf("taken for made: %+v", st)
				}
			})
		}
	}
}
