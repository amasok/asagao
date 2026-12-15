package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// #259/#260 attack: a full sync's pruning keeps what is not an Asana project's key (gh:,
// desk:, my, inbox, an empty id, a key with another prefix) and removes the gone Asana
// projects' keys, for the grouping and the cards' fields alike; a kept project's stay.
func TestPruneKeepsNonAsanaCardFieldsAndGrouping(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "A"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "111"}}, "me"); err != nil {
		t.Fatal(err)
	}
	kept := []string{"111", "gh:PVT_x", "gh:PVT_x:y", "desk:p1", "desk:123", "my", "inbox", "", "GH:upper", "x1", " 1"}
	gone := []string{"999", "1", "12345678901234567890", "1x"}
	for _, prefix := range []string{keyCardFields, keyGroupBy} {
		for _, id := range append(append([]string{}, kept...), gone...) {
			if err := st.SetSyncState(ctx, prefix+id, "v"); err != nil {
				t.Fatal(err)
			}
		}
	}
	other := []string{"ui:card_field", "ui:card_fields", "ui:group_by", "ui:card_fields_x:999"}
	for _, k := range other {
		if err := st.SetSyncState(ctx, k, "v"); err != nil {
			t.Fatal(err)
		}
	}
	// a full sync prunes the projects of the workspace
	if err := st.PruneProjects(ctx, "w1", []asana.Project{{GID: "111"}}); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{keyCardFields, keyGroupBy} {
		for _, id := range kept {
			if v, _ := st.SyncState(ctx, prefix+id); v == "" {
				t.Errorf("%s%q was removed", prefix, id)
			}
		}
		for _, id := range gone {
			if v, _ := st.SyncState(ctx, prefix+id); v != "" {
				t.Errorf("%s%q was kept", prefix, id)
			}
		}
	}
	for _, k := range other {
		if v, _ := st.SyncState(ctx, k); v == "" {
			t.Errorf("%q was removed", k)
		}
	}
	// pruning again changes nothing
	if err := st.PruneProjects(ctx, "w1", []asana.Project{{GID: "111"}}); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.CardFields(ctx, "gh:PVT_x"); v != "v" {
		t.Errorf("second prune: %q", v)
	}
}

// #259 attack: a hostile project id and value go through the store as data: kept as written,
// cleared exactly, and clearing one project's does not touch a prefix-sharing neighbor's.
func TestCardFieldsHostileIDsAndPrefixNeighbors(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	for _, p := range []string{"1", "11", "1%", "1' OR '1'='1"} {
		if err := st.SetCardFields(ctx, p, `{"fields":["`+p+`"]}`); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ClearCardFields(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.CardFields(ctx, "1"); v != "" {
		t.Errorf("1 not cleared: %q", v)
	}
	for _, p := range []string{"11", "1%", "1' OR '1'='1"} {
		if v, _ := st.CardFields(ctx, p); v == "" {
			t.Errorf("clearing 1 removed %q's", p)
		}
	}
	if err := st.ClearCardFields(ctx, "1%"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.CardFields(ctx, "11"); v == "" {
		t.Error("clearing 1% removed 11's (LIKE)")
	}
}
