package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// reserveRaceStore runs before once, just before the first reservation write: another call
// getting in between the read of a turn and the reservation.
type reserveRaceStore struct {
	app.AgentChatStore
	before func()
	done   bool
}

func (r *reserveRaceStore) UpdateAgentChatApplied(ctx context.Context, id string, seq int,
	fn func([]readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error)) error {
	if !r.done {
		r.done = true
		r.before()
	}
	return r.AgentChatStore.UpdateAgentChatApplied(ctx, id, seq, fn)
}

// Another call reserves (no gid) or makes (a gid) the same proposal between the read and
// the reservation: nothing is made twice, and with Strict the whole call is refused.
func TestProposalsReserveRaceAttack(t *testing.T) {
	for _, c := range []struct {
		name       string
		gid        string
		again      bool
		strict     bool
		wantMade   int
		wantRefuse bool
	}{
		{"being made", "", false, false, 0, false},
		{"being made, strict", "", false, true, 0, true},
		{"being made, again", "", true, false, 0, false},
		{"made meanwhile", "desk:aaaaaaaaaaaaaaaa", false, false, 0, false},
		{"made meanwhile, strict", "desk:aaaaaaaaaaaaaaaa", false, true, 0, true},
		{"made meanwhile, again", "desk:aaaaaaaaaaaaaaaa", true, false, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newDeskEnv(t)
			e.numeric()
			id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"競合"}`, `{"kind":"subtask","name":"もう一つ"}`))
			tp, err := e.proposals().Read(e.ctx, id, 0, false)
			e.must(err)
			p := e.proposals()
			p.Chats = &reserveRaceStore{AgentChatStore: e.st, before: func() {
				e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
					return append(l, readmodel.AgentChatApplied{N: 1, Hash: tp.Items[0].Hash, GID: c.gid, By: "cli", At: e.now.UTC().Format("2006-01-02T15:04:05Z")}), nil
				}))
			}}
			before := e.deskCounts()
			res, err := p.Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Strict: c.strict, Again: c.again})
			if c.wantRefuse {
				if err == nil {
					t.Fatalf("strict call not refused: %+v", res)
				}
				if e.deskCounts() != before {
					t.Errorf("written: %v → %v", before, e.deskCounts())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// proposal 2 is made (or refused) on its own; proposal 1 is made only when allowed
			want := c.wantMade
			if !c.strict {
				want++ // 2
			}
			if len(res.Made) != want {
				t.Errorf("made %d, want %d: %+v", len(res.Made), want, res)
			}
			if got := e.deskCounts()[2] - before[2]; got != want {
				t.Errorf("tasks added %d, want %d", got, want)
			}
		})
	}
}
