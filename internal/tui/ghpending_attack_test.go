package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Which entries mark a GitHub item's field as not sent yet (Issue #387): those waiting or
// being sent, no other state.
func TestGitHubPendingFieldsByState(t *testing.T) {
	m := &Model{}
	for _, st := range outbox.States {
		m.outboxView.ops = append(m.outboxView.ops, outbox.Op{Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_1",
			State: st, Payload: map[string]any{"field": string(st)}})
	}
	got := m.githubPendingFields("gh:PVTI_1")
	if len(got) != 2 || !got[string(outbox.StatePending)] || !got[string(outbox.StateSending)] {
		t.Errorf("pending fields = %v, want those of pending and sending", got)
	}
}
