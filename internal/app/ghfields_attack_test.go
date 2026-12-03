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

// ghAttackEnv is ghFieldsEnv with the definition fields given (and the scope's projects).
func ghAttackEnv(t *testing.T, fields []ghmodel.ProjectField, scope []string, viewer string) (*store.Store, *app.GitHubFields) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", Number: 1, Title: "p", CanUpdate: true, Fields: fields}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p1", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 1,
			Title: "item\x1b[31m one", Values: map[string]ghmodel.FieldValue{"F_status": {Option: "O_todo"}}}}}}
	state := map[string]string{}
	if viewer != "" {
		state["viewer_id"], state["viewer_login"] = viewer, "me"
	}
	if _, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}},
		State: state}, ghNow); err != nil {
		t.Fatal(err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope(scope, nil, nil))
	return st, uc.GitHubFields(func() time.Time { return ghNow }, "cli:agent")
}

func attackFields() []ghmodel.ProjectField {
	return []ghmodel.ProjectField{
		{ID: "F_status", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
			{ID: "O_todo", Name: "Todo"}, {ID: "O_done", Name: "Done"}, {ID: "O_done2", Name: "done"}, {ID: "O_esc", Name: "Wip\x1b[31m\nred"}}},
		{ID: "F_due", Name: "Due", Type: ghmodel.FieldDate},
		{ID: "F_est", Name: "Estimate", Type: ghmodel.FieldNumber},
		{ID: "F_note", Name: "Note", Type: ghmodel.FieldText},
		{ID: "F_title", Name: "Title", Type: "title"},
		{ID: "F_assignees", Name: "Assignees", Type: "assignees"},
	}
}

func queuedCount(t *testing.T, st *store.Store) int {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ops)
}

// Values a hostile agent could give are refused and nothing is queued.
func TestAttackGitHubFieldsHostileValues(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	for _, c := range []app.GitHubFieldChange{
		{Item: "gh:PVTI_1", Field: "Note", Value: "a\tb"},
		{Item: "gh:PVTI_1", Field: "Note", Value: "a b"},
		{Item: "gh:PVTI_1", Field: "Note", Value: "a b"},
		{Item: "gh:PVTI_1", Field: "Note", Value: "a\x00b"},
		{Item: "gh:PVTI_1", Field: "Note", Value: "a\xffb"},
		{Item: "gh:PVTI_1", Field: "Note", Value: strings.Repeat("あ", 400)}, // 1200 bytes
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "inf"},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "-Inf"},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "Infinity"},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "nan"},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "1e999"},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: ""},
		{Item: "gh:PVTI_1", Field: "Estimate", Value: "three"},
		{Item: "gh:PVTI_1", Field: "Due", Value: "2026-02-30"},
		{Item: "gh:PVTI_1", Field: "Due", Value: "2026-13-01"},
		{Item: "gh:PVTI_1", Field: "Due", Value: ""},
		{Item: "gh:PVTI_1", Field: "Due", Value: "tomorrow-ish"},
		{Item: "gh:PVTI_1", Field: "Status", Value: "O_nope"},
		{Item: "gh:PVTI_1", Field: "Status", Value: ""},
		{Item: "gh:PVTI_1", Field: "Status", Value: "DONE"}, // Done and done: two names but for case
		{Item: "gh:PVTI_1", Field: "Title", Value: "x"},     // a kind asagao does not set
		{Item: "gh:PVTI_1", Field: "F_title", Value: "x"},
		{Item: "gh:PVTI_1", Field: "Assignees", Value: "me"},
		{Item: "gh:PVTI_1", Field: "", Value: "x"},
		{Item: "gh:PVTI_1", Field: "Status\x00", Value: "Todo"},
		{Item: "gh:PVTI_1", Field: strings.Repeat("S", 100000), Value: "Todo"},
		{Item: "gh:PVTI_1", Field: "Status", Value: strings.Repeat("D", 100000)},
		{Item: "gh:PVT_1", Field: "Status", Value: "Todo"},
		{Item: "gh:PR_kwDO1", Field: "Status", Value: "Todo"},
		{Item: "gh:", Field: "Status", Value: "Todo"},
		{Item: "", Field: "Status", Value: "Todo"},
		{Item: "PVTI_1", Field: "Status", Value: "Todo"}, // without the gh: prefix
		{Item: "gh:PVTI_1 ", Field: "Status", Value: "Todo"},
		{Item: "gh:PVTI_1\n", Field: "Status", Value: "Todo"},
		{Item: "gh:PVTI_missing", Field: "Status", Value: "Todo"},
	} {
		_, err := g.Set(context.Background(), []app.GitHubFieldChange{c})
		if err == nil {
			t.Errorf("%.60q %.40q: accepted", c.Field, c.Value)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x1b\x00") && !strings.Contains(c.Field+c.Value+c.Item, "\x00") {
			t.Errorf("%.40q: control character from GitHub in the error: %q", c.Field, err.Error())
		}
	}
	if n := queuedCount(t, st); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// What is exact and what is only different in case: an exact name or id wins; the one
// name but for case is taken; spaces around a value are not minded.
func TestAttackGitHubFieldsMatching(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	ctx := context.Background()
	for _, tc := range []struct{ field, value, want string }{
		{"Status", "done", "O_done2"},
		{"Status", "Done", "O_done"},
		{"Status", "  Done  ", "O_done"},
		{"Status", "O_done", "O_done"},
		{"STATUS", "done", "O_done2"},
		{"  status ", "Done", "O_done"},
		{"F_status", "o_done2", ""}, // an id is exact: not folded (but the name "o_done2" is not one either)
	} {
		_, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: tc.field, Value: tc.value}})
		if tc.want == "" {
			if err == nil {
				t.Errorf("%+v: accepted", tc)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", tc, err)
			continue
		}
		ops, _ := st.PendingGitHubOps(ctx)
		if len(ops) == 0 {
			t.Errorf("%+v: nothing queued", tc)
			continue
		}
		p, _ := outbox.PayloadOf[outbox.GitHubSetField](ops[len(ops)-1])
		if p.Value != tc.want {
			t.Errorf("%+v: queued %v", tc, p.Value)
		}
	}
}

// A name GitHub gave with control characters never reaches what is shown back.
func TestAttackGitHubFieldsShownNamesSafe(t *testing.T) {
	_, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	ctx := context.Background()
	q, err := g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "O_esc"}})
	if err != nil {
		t.Fatal(err)
	}
	shown := q[0].Value + q[0].Field + q[0].Repo + q[0].Draft
	if strings.ContainsAny(shown, "\x1b\n") {
		t.Errorf("shown %q", shown)
	}
	_, err = g.Set(ctx, []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "nope"}})
	if err == nil || strings.ContainsAny(err.Error(), "\x1b\n") {
		t.Errorf("error %q", err)
	}
}

// An item of a project that the settings do not sync (gone from them since) is refused,
// whatever the cache holds.
func TestAttackGitHubFieldsOutOfScope(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/other"}, "U_me")
	if _, err := g.Set(context.Background(), []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "Done"}}); err == nil {
		t.Error("an item out of the settings' projects changed")
	}
	if queuedCount(t, st) != 0 {
		t.Error("queued")
	}
	_, g = ghAttackEnv(t, attackFields(), nil, "U_me")
	if _, err := g.Set(context.Background(), []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "Done"}}); err == nil {
		t.Error("changed with no GitHub project in the settings")
	}
}

// Before any sync tells who the token is, nothing is queued.
func TestAttackGitHubFieldsNoViewer(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "")
	_, err := g.Set(context.Background(), []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "Done"}})
	if !errors.Is(err, app.ErrGitHubNotSynced) || queuedCount(t, st) != 0 {
		t.Errorf("err %v, %d queued", err, queuedCount(t, st))
	}
}

// 50 changes are the most; one request, one project; an empty request is nothing.
func TestAttackGitHubFieldsBoundaries(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	ctx := context.Background()
	if q, err := g.Set(ctx, nil); err != nil || len(q) != 0 {
		t.Errorf("empty: %v %v", q, err)
	}
	many := make([]app.GitHubFieldChange, app.MaxGitHubFieldChanges)
	for i := range many {
		many[i] = app.GitHubFieldChange{Item: "gh:PVTI_1", Field: "Note", Value: "v" + strings.Repeat("x", i)}
	}
	if _, err := g.Set(ctx, many); err != nil {
		t.Fatalf("50 changes: %v", err)
	}
	if n := queuedCount(t, st); n != 1 {
		t.Errorf("50 changes of one field: %d entries", n)
	}
	// An invalid change among valid ones: none is queued.
	bad := []app.GitHubFieldChange{{Item: "gh:PVTI_1", Field: "Status", Value: "Done"}, {Item: "gh:PVTI_1", Field: "Estimate", Value: "x"}}
	if _, err := g.Set(ctx, bad); err == nil {
		t.Fatal("accepted")
	}
	ops, _ := st.PendingGitHubOps(ctx)
	if len(ops) != 1 {
		t.Errorf("queued %d", len(ops))
	}
}

// Clearing a field that has no value, and setting what GitHub has, queue nothing.
func TestAttackGitHubFieldsNoOps(t *testing.T) {
	st, g := ghAttackEnv(t, attackFields(), []string{"amasok/1"}, "U_me")
	q, err := g.Set(context.Background(), []app.GitHubFieldChange{
		{Item: "gh:PVTI_1", Field: "Due", Clear: true},
		{Item: "gh:PVTI_1", Field: "Status", Value: "Todo"},
	})
	if err != nil || len(q) != 2 || q[0].ID != 0 || q[1].ID != 0 || !q[0].Unchanged || !q[1].Unchanged {
		t.Fatalf("%+v %v", q, err)
	}
	if queuedCount(t, st) != 0 {
		t.Error("queued")
	}
}
