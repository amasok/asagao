package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// names of the JSON (`approval show --json`, get_approval) are people and workspaces only;
// those of the projects and sections are apart, for the text, and not in the JSON.
func TestApprovalShowNamesInJSON(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居"}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}}); err != nil {
		t.Fatal(err)
	}
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, store.NewTask{Name: "new", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: "s1"}, e.now)
		return err
	})
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Ops[0].PlaceNames; len(got) != 2 || got["p1"] != "新居" || got["s1"] != "家具" {
		t.Errorf("place names = %v", got)
	}
	b, err := json.Marshal(d.Ops[0])
	if err != nil {
		t.Fatal(err)
	}
	var op map[string]json.RawMessage
	if err := json.Unmarshal(b, &op); err != nil {
		t.Fatal(err)
	}
	if got := string(op["names"]); got != `{"w1":"WS"}` {
		t.Errorf("names = %s", got)
	}
	if keys := slices.Sorted(maps.Keys(op)); !slices.Equal(keys, []string{"names", "op", "payload", "place", "seq", "target"}) {
		t.Errorf("the keys are %q", keys)
	}
}
