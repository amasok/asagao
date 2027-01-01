package app

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #285: a part of the write taken out with its reason (a change into a milestone
// that would drop the start date in Asana) is not told as deleted in Asana, and does not
// undo what the push sent.
func TestPushNowDropWithdrawnIsNotDeleted(t *testing.T) {
	p := &fakePusher{}
	rep := newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	sent := rep.Sent
	rep.Drop([]readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindUpdateTask,
		Reason: "the task has a start date in Asana", Payload: map[string]any{"resource_subtype": "milestone"}}})
	if rep.Dropped || !rep.Withdrawn || rep.Sent != sent {
		t.Fatalf("withdrawn: %+v (sent before %v)", rep, sent)
	}
	// a delete taken back (#341) did not reach Asana at all
	p.res.Discarded = []readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindDeleteTask,
		Reason: "a subtask is under it again", Payload: map[string]any{"name": "親"}}}
	rep = newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	if rep.Dropped || !rep.Withdrawn || rep.Sent {
		t.Fatalf("withdrawn delete: %+v", rep)
	}
	// nor did a move under a task Asana did not take
	old := p.res.Discarded
	p.res.Discarded = []readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindSetParent,
		Reason: readmodel.DiscardReasonParentNotMade(i18n.En, "親"), Payload: map[string]any{"parent": "local:1"}}}
	rep = newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	if rep.Dropped || !rep.Withdrawn || rep.Sent {
		t.Fatalf("withdrawn move: %+v", rep)
	}
	// one taken back before, not told yet, is not this delete's
	old = append(old, p.res.Discarded...)
	p.res.Discarded = nil
	rep = newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	rep.Drop(old)
	if rep.Dropped || rep.Withdrawn || !rep.Sent {
		t.Fatalf("deleted again after a withdrawn delete: %+v", rep)
	}
	// the same shape deleted in Asana is a drop
	rep = newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	rep.Drop([]readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindUpdateTask,
		Reason: readmodel.DiscardReasonDeletedInAsana(i18n.Ja, "404"), Payload: map[string]any{"resource_subtype": "milestone"}}})
	if !rep.Dropped || rep.Withdrawn || rep.Sent {
		t.Fatalf("deleted: %+v", rep)
	}
}
