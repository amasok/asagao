package store

import (
	"context"
	"strings"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The display of a conflict's GitHub value, for values a definition cannot name: none,
// numbers, other types, an unknown id, control characters.
func TestAttackConflictDisplayBoundaries(t *testing.T) {
	ctx := context.Background()
	w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
	w.Project.CanUpdate = true
	w.Project.Fields = []ghmodel.ProjectField{{ID: "F_status", Name: "Status", Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O_a", Name: "Todo"}, {ID: "O_i", Name: "Ite\x1b[31mr"}}}}
	w.Items[0].Item.Values = map[string]ghmodel.FieldValue{"F_status": {Option: "O_a"}}
	fresh := func(t *testing.T) (*Store, int64) {
		st := openGH(t)
		_, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
			Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow)
		must(t, err)
		return st, queue(t, st, statusWrite("O_b"))[0].ID
	}
	cases := []struct {
		name   string
		server map[string]any
		want   *string // nil: only the control characters are checked
	}{
		{"nil map", nil, ptr("")},
		{"no value key", map[string]any{}, ptr("")},
		{"nil value", map[string]any{"value": nil}, ptr("")},
		{"integer-valued float", map[string]any{"value": 3.0}, ptr("3")},
		{"fraction", map[string]any{"value": 2.5}, ptr("2.5")},
		{"int", map[string]any{"value": 7}, ptr("7")},
		{"bool", map[string]any{"value": true}, ptr("true")},
		{"known id", map[string]any{"value": "O_a"}, ptr("Todo")},
		{"known id hostile name", map[string]any{"value": "O_i"}, nil},
		{"unknown id", map[string]any{"value": "O_zzz"}, ptr("O_zzz")},
		{"hostile unknown", map[string]any{"value": "a\x1b]52;c;x\x07b\nc"}, nil},
		{"list", map[string]any{"value": []any{"x", "\x1b"}}, nil},
		{"map", map[string]any{"value": map[string]any{"a": "\x07"}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, id := fresh(t)
			must(t, st.MarkGitHubOpConflict(ctx, id, "O_b", c.server))
			op, err := st.GetOp(ctx, id)
			must(t, err)
			d, _ := op.Conflict["display"].(string)
			if strings.ContainsAny(d, "\x1b\x07\x00\n\r") {
				t.Errorf("display %q has control characters", d)
			}
			if c.want != nil && d != *c.want {
				t.Errorf("display %q, want %q (conflict %+v)", d, *c.want, op.Conflict)
			}
		})
	}
}

// A conflict of an entry that is not asking the value, or of one that does not exist:
// nothing changes (no panic, no conflict).
func TestAttackConflictOfStaleEntry(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.MarkGitHubOpConflict(ctx, q[0].ID, "O_other", map[string]any{"value": "O_x"}))
	if op, _ := st.GetOp(ctx, q[0].ID); op.State != OpPending || len(op.Conflict) != 0 {
		t.Errorf("a stale conflict was taken: %+v", op)
	}
	must(t, st.MarkGitHubOpConflict(ctx, 999999, "O_b", map[string]any{"value": "O_x"}))
}
