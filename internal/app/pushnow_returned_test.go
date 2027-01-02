package app

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #472: a create Asana refused, back on the desk, is not told as deleted in Asana,
// and the write was not sent; what could not go back with it is told apart.
func TestPushNowReturnedIsNotDeleted(t *testing.T) {
	create := readmodel.Discard{TaskGID: "local:1", Kind: outbox.KindCreateTask, Reason: readmodel.DiscardReasonRejected}
	tag := readmodel.Discard{TaskGID: "local:1", Kind: outbox.KindAddTag, Reason: readmodel.DiscardReasonNotKept(i18n.Ja, "子")}
	cancelled := create // by another process (Issue #480)
	cancelled.Reason = readmodel.DiscardReasonCancelled
	other := readmodel.Discard{TaskGID: "local:2", Kind: outbox.KindAddTag, Reason: readmodel.DiscardReasonNotKept(i18n.Ja, "別")}
	for _, c := range []struct {
		name              string
		ds                []readmodel.Discard
		returned, notKept bool
	}{
		{"back", []readmodel.Discard{create, other}, true, false},
		{"back without its tag", []readmodel.Discard{create, tag}, true, true},
		{"cancelled", []readmodel.Discard{cancelled}, true, false},
		{"another task's", []readmodel.Discard{other}, false, false},
	} {
		p := &fakePusher{res: readmodel.PushResult{Discarded: c.ds}}
		rep := newPushNow(&pushStore{}).Run(context.Background(), connectTo(p), PushTarget{TaskGIDs: []string{"local:1"}})
		if rep.Returned != c.returned || rep.NotKept != c.notKept || rep.Dropped || rep.Withdrawn || rep.Sent == c.returned || rep.Cancelled != (c.name == "cancelled") {
			t.Errorf("%s: %+v", c.name, rep)
		}
	}
}
