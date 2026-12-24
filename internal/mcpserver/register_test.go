package mcpserver

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/wire"
)

// New reads what the plan offers under the context it is given, the server's (Issue #220),
// not one of its own: under a cancelled one the store cannot be read, and what is offered
// is decided as when nothing is known (a refusal everywhere is not known: the tools are
// offered; the default workspace's is not readable: goals are not).
func TestNewReadsThePlanUnderItsContext(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	for _, f := range []string{plan.TimeTracking, plan.Sections, plan.Tags} {
		if err := st.RecordPlanRefusal(ctx, f, "w1", testNow); err != nil {
			t.Fatal(err)
		}
	}
	registered := func(ctx context.Context) []string {
		s := &Server{app: wire.AgentUseCases(st), Now: func() time.Time { return testNow }}
		s.New(ctx)
		return s.registered
	}
	byPlan := []string{"list_time_entries", "add_time_entry", "update_time_entry", "delete_time_entry",
		"create_section", "delete_section", "update_tag", "delete_tag"}

	tools := registered(ctx)
	for _, n := range byPlan {
		if slices.Contains(tools, n) {
			t.Errorf("%s offered after a 402 in every workspace", n)
		}
	}
	if !slices.Contains(tools, "list_goals") {
		t.Error("list_goals not offered: nothing refused it")
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	tools = registered(cancelled)
	for _, n := range byPlan {
		if !slices.Contains(tools, n) {
			t.Errorf("%s not offered under a cancelled context: the plan was read under another", n)
		}
	}
	if slices.Contains(tools, "list_goals") {
		t.Error("list_goals offered under a cancelled context: the plan was read under another")
	}
}
