package app_test

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #315 (design.md 10 章の 5): a send of a task that may be in Asana settles it first
// (Desk.Settle inside the send): the settling's row (maybe_cleared) has no lane, the send's
// own row (send) has the call's.
func TestDeskSendSettleThenSendLane(t *testing.T) {
	e := newSendEnv(t)
	e.ctx = desk.WithLane(e.ctx, "prj-c")
	a := e.task(desk.NewTask{Name: "親"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(a, sentLink{state: "maybe", since: since, target: `{"project":"p1","section":"s1"}`, values: `{"name":"親"}`})
	base, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)
	var from int64
	if len(base) > 0 {
		from = base[0].ID
	}
	// not found in Asana: settled as local, then sent
	_, err = e.desk().Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居"}, &fakeChecker{})
	e.must(err)
	rows, err := e.st.DeskActivity(e.ctx, from, 0)
	e.must(err)
	var cleared, sends int
	for _, r := range rows {
		switch r.Action {
		case string(desk.ActionMaybeCleared):
			cleared++
			if r.Lane != "" {
				t.Errorf("the settling's row has a lane: %+v", r)
			}
		case string(desk.ActionSend):
			sends++
			if r.Lane != "prj-c" {
				t.Errorf("the send's row lacks the call's lane: %+v", r)
			}
		}
	}
	if cleared == 0 || sends == 0 {
		t.Fatalf("cleared=%d sends=%d rows=%+v", cleared, sends, rows)
	}
}
