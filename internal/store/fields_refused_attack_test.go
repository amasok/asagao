package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// Issue #231: the 402 flag is per project; PruneWorkspaces removes the flag of the
// projects of a workspace that is gone, and keeps the others.
func TestAttackRefusedFlagPerProjectAndPruneWorkspaces(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "A"}, {GID: "w2", Name: "B"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "111"}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w2", []asana.Project{{GID: "333"}}, "me"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"111", "333"} {
		if err := st.SetProjectCustomFieldsRefused(ctx, p, true); err != nil {
			t.Fatal(err)
		}
	}
	// per project: setting and clearing one does not touch the other
	if err := st.SetProjectCustomFieldsRefused(ctx, "111", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "111"); got {
		t.Fatal("111 should be forgotten")
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "333"); !got {
		t.Fatal("333 should be kept")
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "unknown"); got {
		t.Fatal("unknown project is not refused")
	}
	if err := st.SetProjectCustomFieldsRefused(ctx, "111", true); err != nil {
		t.Fatal(err)
	}
	if err := st.PruneWorkspaces(ctx, []asana.Workspace{{GID: "w1"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "333"); got {
		t.Fatal("333 belongs to a removed workspace: flag should be deleted")
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "111"); !got {
		t.Fatal("111 should be kept")
	}
}
