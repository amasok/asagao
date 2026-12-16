package sync

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// #285: the milestone change a push takes out (Asana has a start date) is told as a
// withdrawal, with a reason, from the push's result and as read back from the store.
func TestAttackPushMilestoneIsWithdrawnNotDeleted(t *testing.T) {
	f, s, st := setupStart(t, map[string]any{"due_on": "2026-12-10", "resource_subtype": "default_task"})
	ctx := context.Background()
	s.now = func() time.Time { return now }
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"resource_subtype": "milestone"}, now); err != nil {
		t.Fatal(err)
	}
	f.task["start_on"] = "2026-12-01"
	res, err := s.Push(ctx)
	if err != nil || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	pend, _ := st.PendingDiscards(ctx)
	recent, _ := st.RecentDiscards(ctx, 10)
	all := append(append([]readmodel.Discard{}, res.Discarded...), pend...)
	all = append(all, recent...)
	if len(pend) != 1 || len(recent) != 1 {
		t.Fatalf("pending %+v recent %+v", pend, recent)
	}
	for _, d := range all {
		if !d.Withdrawn() || d.DeletedInAsana() || d.Reason == "" || format.DiscardGroup(d) != 3 {
			t.Errorf("not told as withdrawn: %+v (group %d)", d, format.DiscardGroup(d))
		}
	}
}
