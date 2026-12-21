package app_test

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #315 (openspec/changes/archive/2026-12-22-activity-lane design.md 4.3・10 章の 5): the rows the settling
// after a sync writes carry no lane, even when the entry point that settles has one; the
// entry point's own writes keep it.
func TestDeskSettleRowsHaveNoLane(t *testing.T) {
	e := newSendEnv(t)
	e.ctx = desk.WithLane(e.ctx, "prj-a")
	a := e.task(desk.NewTask{Name: "親"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(a, sentLink{state: "maybe", since: since, target: `{"project":"p1","section":"s1"}`, values: `{"name":"親"}`})
	e.sql(`UPDATE item_links SET returned_at = '2000-01-01T00:00:00Z' WHERE kind = 'sent' AND src_id = ?`, a)
	_, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{NotesMD: new("戻ってから書いた")})
	e.must(err)
	before, err := e.st.DeskActivity(e.ctx, 0, 0)
	e.must(err)
	if len(before) == 0 || before[0].Lane != "prj-a" || before[0].By == desk.BySystem {
		t.Fatalf("the entry point's write: %+v", before)
	}
	n, err := e.desk().Settle(e.ctx, &fakeChecker{real: "777"})
	e.must(err)
	if n == 0 {
		t.Fatal("nothing settled")
	}
	after, err := e.st.DeskActivity(e.ctx, before[0].ID, 0)
	e.must(err)
	if len(after) == 0 {
		t.Fatal("the settling wrote no row")
	}
	for _, r := range after {
		if r.Lane != "" {
			t.Fatalf("a settling row has a lane: %+v", r)
		}
	}
}
