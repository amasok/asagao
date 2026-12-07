package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The groups of printAnnounced are told by the number of DiscardGroup, in the order of the
// headings, in whichever language is the default; a group with nothing in it has no heading.
func TestPrintAnnouncedGroupsAttack(t *testing.T) {
	prev := i18n.Default()
	t.Cleanup(func() { i18n.SetDefault(prev) })
	// Listed in the reverse of the printed order.
	ds := []readmodel.Discard{
		{Kind: outbox.KindCreateTask, TaskName: "ReturnedTask", Summary: "x", Reason: readmodel.DiscardReasonRejected, DiscardedAt: "2026-11-13T01:00:00Z"},
		{Kind: outbox.KindUpdateTask, TaskName: "DeletedTask", Summary: "y", Reason: "deleted", DiscardedAt: "2026-11-13T01:00:00Z"},
	}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		i18n.SetDefault(l)
		var b bytes.Buffer
		printAnnounced(&b, ds)
		out := b.String()
		d, r := strings.Index(out, "DeletedTask"), strings.Index(out, "ReturnedTask")
		hd, hr := strings.Index(out, format.DiscardNotice(l)+":"), strings.Index(out, format.DiscardReturnedNotice(l)+":")
		if hd < 0 || hr < 0 || !(hd < d && d < hr && hr < r) {
			t.Errorf("%v: order wrong (%d %d %d %d):\n%s", l, hd, d, hr, r, out)
		}
		if strings.Contains(out, format.DiscardChangedNotice(l)) {
			t.Errorf("%v: empty group has a heading:\n%s", l, out)
		}
	}
	i18n.SetDefault(i18n.En)
	var b bytes.Buffer
	printAnnounced(&b, nil)
	if b.Len() != 0 {
		t.Errorf("nothing to tell, but printed %q", b.String())
	}
}
