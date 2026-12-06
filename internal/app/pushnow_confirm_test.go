package app

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #165: a confirmed change dropped by another process because Asana's value changed
// is read back from the store without BeforeChanged; its reason still says so.
func TestPushNowDropLaterBeforeChanged(t *testing.T) {
	p := &fakePusher{err: readmodel.ErrPushBusy, res: readmodel.PushResult{Busy: true}}
	rep := newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	rep.Drop([]readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindSetCustomField,
		Reason: readmodel.DiscardReasonBeforeChanged(i18n.Ja) + " Asana の「優先度」が「低」に変わっていたので送りませんでした"}})
	if !rep.Dropped || !rep.BeforeChanged || rep.Sent {
		t.Fatalf("after: %+v", rep)
	}
	// Another kind with the same words is not one.
	rep = newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"t1"}})
	rep.Drop([]readmodel.Discard{{TaskGID: "t1", Kind: outbox.KindUpdateTask, Reason: readmodel.DiscardReasonBeforeChanged(i18n.Ja)}})
	if !rep.Dropped || rep.BeforeChanged {
		t.Fatalf("update_task: %+v", rep)
	}
}
