package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #238: ProjectCustomFieldsRefusalUnknown is true only for fetched + no marker + no fields.
func TestAttackRefusalUnknownTable(t *testing.T) {
	ctx := context.Background()
	field := []model.CustomFieldSetting{{GID: "s1", CustomField: model.CustomField{GID: "cf1", Name: "F", ResourceSubtype: "text"}}}
	for _, tc := range []struct {
		name    string
		fetched bool
		marker  string
		fields  bool
		unknown bool
		refused bool
	}{
		{"old store", true, "", false, true, false},
		{"never fetched", false, "", false, false, false},
		{"marker 0", true, "0", false, false, false},
		{"marker 1", true, "1", false, false, true},
		{"fields cached", true, "", true, false, false},
		{"fields cached, marker 1", true, "1", true, false, true},
		{"stray marker", true, "x", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
			if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1"}, {GID: "p2"}}, "me"); err != nil {
				t.Fatal(err)
			}
			if tc.fetched {
				if err := st.SetProjectCustomFieldsFetchedAt(ctx, "p1", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if tc.marker != "" {
				if err := st.SetSyncState(ctx, keyCustomFieldsRefused+"p1", tc.marker); err != nil {
					t.Fatal(err)
				}
			}
			if tc.fields {
				if err := st.ReplaceProjectCustomFields(ctx, "p1", field); err != nil {
					t.Fatal(err)
				}
			}
			// another project's state must not leak
			if err := st.ReplaceProjectCustomFields(ctx, "p2", field); err != nil {
				t.Fatal(err)
			}
			if got, err := st.ProjectCustomFieldsRefusalUnknown(ctx, "p1"); err != nil || got != tc.unknown {
				t.Fatalf("unknown = %v %v, want %v", got, err, tc.unknown)
			}
			if got, err := st.ProjectCustomFieldsRefused(ctx, "p1"); err != nil || got != tc.refused {
				t.Fatalf("refused = %v %v, want %v", got, err, tc.refused)
			}
		})
	}
}

// Set(false) records "0", Set(true) "1"; both are known answers; the old "" deletion is gone.
func TestAttackRefusedSetterValues(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if err := st.SetProjectCustomFieldsFetchedAt(ctx, "p1", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []bool{true, false, true} {
		if err := st.SetProjectCustomFieldsRefused(ctx, "p1", refused); err != nil {
			t.Fatal(err)
		}
		want := "0"
		if refused {
			want = "1"
		}
		if v, _ := st.SyncState(ctx, keyCustomFieldsRefused+"p1"); v != want {
			t.Fatalf("value %q, want %q", v, want)
		}
		if unknown, _ := st.ProjectCustomFieldsRefusalUnknown(ctx, "p1"); unknown {
			t.Fatal("answer recorded but unknown")
		}
	}
}

// The "0" marker goes away with its project (prune), like "1".
func TestAttackPruneDeletesZeroMarker(t *testing.T) {
	ctx := context.Background()
	st := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "A"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "111"}, {GID: "222"}}, "me"); err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{"111", "222"} {
		if err := st.SetProjectCustomFieldsRefused(ctx, g, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PruneProjects(ctx, "w1", []asana.Project{{GID: "111"}}); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.SyncState(ctx, keyCustomFieldsRefused+"222"); v != "" {
		t.Fatalf("marker of the gone project kept: %q", v)
	}
	if v, _ := st.SyncState(ctx, keyCustomFieldsRefused+"111"); v != "0" {
		t.Fatalf("marker of the kept project: %q", v)
	}
}
