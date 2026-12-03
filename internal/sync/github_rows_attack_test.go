package sync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// queueGitHubRow keeps a GitHub project item in st and queues one change of its field.
func queueGitHubRow(t *testing.T, st *store.Store) int64 {
	t.Helper()
	ctx := context.Background()
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", Number: 1, Title: "p", CanUpdate: true}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "o/r", Number: 1, Title: "t",
			Values: map[string]ghmodel.FieldValue{"F_s": {Option: "O_a"}}}}}}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, now); err != nil {
		t.Fatal(err)
	}
	q, err := st.QueueGitHubFields(ctx, []readmodel.GitHubFieldWrite{{Item: "gh:PVTI_1", Project: "gh:PVT_1", Field: "F_s", FieldName: "Status",
		Type: outbox.FieldSingleSelect, Value: "O_b", Display: "B", ItemName: "t", By: "tui", Viewer: "U_me"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	return q[0].ID
}

func githubRow(t *testing.T, st *store.Store, id int64) *store.Op {
	t.Helper()
	op, err := st.GetOp(context.Background(), id)
	if err != nil {
		t.Fatalf("GitHub's entry %d is gone: %v", id, err)
	}
	return op
}

// Asana's push, in every shape (a push alone, a whole sync), leaves GitHub's entry as it
// was (pending, never tried, never sent to Asana), and only Asana's entries are counted as
// what is left of Asana's push.
func TestAttackAsanaPushLeavesGitHubRows(t *testing.T) {
	ws, _, s, st := setupPush(t)
	ctx := context.Background()
	id := queueGitHubRow(t, st)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "renamed"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Sent != 1 || res.Remaining != 0 { // GitHub's entry is not Asana's to send
		t.Fatalf("push %+v %v", res, err)
	}
	op := githubRow(t, st, id)
	if op.State != store.OpPending || op.Attempts != 0 || op.Place != outbox.PlaceGitHub || op.Verify {
		t.Errorf("GitHub's entry after Asana's push: %+v", op)
	}
	for _, c := range ws.calls {
		if strings.Contains(c, "PVTI") || strings.Contains(c, "gh:") {
			t.Errorf("Asana was asked about GitHub: %s", c)
		}
	}
	// Asana's push with nothing of Asana's queued does nothing at all.
	before := len(ws.calls)
	if res, err := s.Push(ctx); err != nil || res.Sent != 0 || res.Failed != 0 || len(ws.calls) != before {
		t.Errorf("push of nothing: %+v %v, %d calls", res, err, len(ws.calls)-before)
	}
	if op := githubRow(t, st, id); op.State != store.OpPending || op.Attempts != 0 {
		t.Errorf("GitHub's entry %+v", op)
	}
}
