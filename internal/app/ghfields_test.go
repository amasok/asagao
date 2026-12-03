package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

var ghNow = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// ghFieldsEnv keeps project amasok/1 (PVT_1, writable unless readOnly) with item PVTI_1 and
// its fields, synced by U_me.
func ghFieldsEnv(t *testing.T, readOnly bool) (*store.Store, *app.GitHubFields) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", Number: 1, Title: "p", CanUpdate: !readOnly,
		Fields: []ghmodel.ProjectField{
			{ID: "F_status", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{{ID: "O_todo", Name: "Todo"}, {ID: "O_done", Name: "Done"}}},
			{ID: "F_it", Name: "Iteration", Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{{ID: "I_1", Title: "It 1", Start: "2026-12-01", Days: 14}}},
			{ID: "F_due", Name: "Due", Type: ghmodel.FieldDate},
			{ID: "F_est", Name: "Estimate", Type: ghmodel.FieldNumber},
			{ID: "F_note", Name: "Note", Type: ghmodel.FieldText},
		}}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p1", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 1, Title: "item one",
			Values: map[string]ghmodel.FieldValue{"F_status": {Option: "O_todo"}}}}}}
	gen, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}},
		State: map[string]string{"viewer_id": "U_me", "viewer_login": "me"}}, ghNow)
	if err != nil || gen != 0 {
		t.Fatal(gen, err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil))
	return st, uc.GitHubFields(func() time.Time { return ghNow }, "mcp:claude-code")
}

// Each type's value is read from the definition, and queued with who asked and for whom.
func TestGitHubFieldsSet(t *testing.T) {
	ctx := context.Background()
	st, g := ghFieldsEnv(t, false)
	q, err := g.Set(ctx, []app.GitHubFieldChange{
		{Item: "gh:PVTI_1", Field: "status", Value: "done"},
		{Item: "gh:PVTI_1", Field: "Iteration", Value: "It 1"},
		{Item: "gh:PVTI_1", Field: "Due", Value: "+2d"},
		{Item: "gh:PVTI_1", Field: "F_est", Value: "3.5"},
		{Item: "gh:PVTI_1", Field: "Note", Value: "見積もり済み"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 5 {
		t.Fatalf("queued %+v", q)
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"F_status": "O_done", "F_it": "I_1", "F_due": "2026-12-05", "F_est": 3.5, "F_note": "見積もり済み"}
	for _, op := range ops {
		p, err := outbox.PayloadOf[outbox.GitHubSetField](op)
		if err != nil {
			t.Fatal(err)
		}
		if want[p.Field] != p.Value || p.By != "mcp:claude-code" || p.Viewer != "U_me" || p.ItemName != "item one" || p.Project != "gh:PVT_1" {
			t.Errorf("entry %+v", p)
		}
	}
	// Clearing.
	if _, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Clear: true}}); err != nil {
		t.Fatal(err)
	}
}

// What is not of the cache is refused, and nothing is queued.
func TestGitHubFieldsRefused(t *testing.T) {
	ctx := context.Background()
	st, g := ghFieldsEnv(t, false)
	for _, tc := range []struct {
		c    app.GitHubFieldChange
		want error
	}{
		{app.GitHubFieldChange{Item: "gh:PR_1", Field: "Status", Value: "Done"}, app.ErrGitHubNotAnItem},
		{app.GitHubFieldChange{Item: "1234", Field: "Status", Value: "Done"}, app.ErrGitHubNotAnItem},
		{app.GitHubFieldChange{Item: "gh:PVTI_other", Field: "Status", Value: "Done"}, readmodel.ErrGitHubItemGone},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Nope", Value: "Done"}, app.ErrGitHubUnknownField},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Status", Value: "O_made_up"}, app.ErrGitHubUnknownOption},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Iteration", Value: "It 9"}, app.ErrGitHubUnknownOption},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Due", Value: "someday"}, app.ErrGitHubBadValue},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Estimate", Value: "NaN"}, app.ErrGitHubBadValue},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Note", Value: "a\nb"}, outbox.ErrGitHubText},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Note", Value: "\x1b[31mred"}, outbox.ErrGitHubText},
		{app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Note", Value: strings.Repeat("x", 1025)}, outbox.ErrGitHubText},
	} {
		if _, err := g.Set(ctx, []app.GitHubFieldChange{tc.c}); !errors.Is(err, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.c, err, tc.want)
		}
	}
	many := make([]app.GitHubFieldChange, app.MaxGitHubFieldChanges+1)
	if _, err := g.Set(ctx, many); !errors.Is(err, app.ErrGitHubTooMany) {
		t.Errorf("51 changes: %v", err)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Errorf("queued %+v", ops)
	}
}

// A project the viewer may not change is refused.
func TestGitHubFieldsReadOnlyProject(t *testing.T) {
	_, g := ghFieldsEnv(t, true)
	if _, err := g.Set(context.Background(), []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "Done"}}); !errors.Is(err, app.ErrGitHubReadOnly) {
		t.Fatalf("err %v", err)
	}
}
