package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The dry run's reading (PlanGitHubSend) is the send's (Issue #142): the same subtasks in
// the same order and depths, the same comments kept; Check sees it in the send's
// transaction, and its refusal queues nothing.
func TestPlanGitHubSendIsTheSends(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	mk := func(parent, name string) string {
		s, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: parent, Name: name}, desk.ByTUI, testNow)
		must(t, err)
		return s
	}
	a := mk(g, "子A")
	mk(g, "子B")
	mk(a, "孫A1")
	_, err := st.DeskAddComment(ctx, a, "残す", desk.ByTUI, testNow)
	must(t, err)
	type line struct {
		name  string
		depth int
	}
	lines := func(subs []readmodel.DeskSubtask) []line {
		var out []line
		for _, s := range subs {
			out = append(out, line{s.Name, s.Depth})
		}
		return out
	}
	var built []line
	send := readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, marker string) (string, string, error) {
			built = lines(subs)
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}
	plan, err := st.PlanGitHubSend(ctx, send)
	must(t, err)
	want := []line{{"子A", 0}, {"孫A1", 1}, {"子B", 0}}
	if got := lines(plan.Subtasks); !slices.Equal(got, want) || plan.Already || plan.Root.GID != g || len(plan.Comments) != 1 {
		t.Fatalf("plan %+v %v", plan, got)
	}

	refused := errors.New("not what was shown")
	var seen readmodel.GitHubSendPlan
	send.Check = func(p readmodel.GitHubSendPlan) error { seen = p; return refused }
	if _, err := st.QueueGitHubSend(ctx, send, testNow); !errors.Is(err, refused) {
		t.Fatalf("a refused check: %v", err)
	}
	if got := lines(seen.Subtasks); !slices.Equal(got, want) || len(seen.Comments) != 1 {
		t.Errorf("the check saw %+v", seen)
	}
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	if len(ops) != 0 {
		t.Fatalf("queued %+v", ops)
	}
	if r, err := st.DeskTaskRecord(ctx, g); err != nil || r.SentTo != "" {
		t.Errorf("taken %+v %v", r, err)
	}

	send.Check = func(readmodel.GitHubSendPlan) error { return nil }
	res, err := st.QueueGitHubSend(ctx, send, testNow)
	must(t, err)
	if !slices.Equal(built, want) || len(res.KeptLocal) != 1 {
		t.Errorf("sent %v kept %v", built, res.KeptLocal)
	}
	plan, err = st.PlanGitHubSend(ctx, send)
	must(t, err)
	if !plan.Already {
		t.Errorf("sent, planned again %+v", plan)
	}
}

// The dry run of a task maybe a draft of a project GitHub no longer has writes nothing (the
// send lets it go), and refuses what the send refuses.
func TestPlanGitHubSendWritesNothing(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	w := projectWrite("amasok/2", "PVT_2")
	w.Project.CanUpdate = true
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "amasok/2"}, Projects: []readmodel.GitHubProjectWrite{w}})
	draft := deskTaskToSend(t, st)
	maybeOnGitHub(t, st, draft, "")
	send := readmodel.GitHubSend{TaskGID: draft, Project: "gh:PVT_2", Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			return root.Name, marker, nil
		}}
	if _, err := st.PlanGitHubSend(ctx, send); !errors.Is(err, readmodel.ErrDeskMaybeOnGitHub) {
		t.Errorf("maybe in PVT_1, planned to PVT_2: %v", err)
	}
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "amasok/2"},
		Projects: []readmodel.GitHubProjectWrite{{Spec: "amasok/1", Missing: "not_found"}}})
	if _, err := st.PlanGitHubSend(ctx, send); err != nil {
		t.Fatalf("its project gone: %v", err)
	}
	if state, _ := sendRow(t, st, draft); state != "maybe" {
		t.Errorf("the dry run let it go: %s", state)
	}
}
