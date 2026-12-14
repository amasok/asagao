package sync

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #238: a store synced before #231 shows no fields for p1 without knowing whether
// Asana refused them (402). A sync that is not full fetches them once more and records
// the answer; later syncs do not ask again.
func TestOldStoreRefetchesFieldSettingsOnce(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		status  int
		refused bool
	}{
		{http.StatusPaymentRequired, true},
		{http.StatusForbidden, false},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			fs, s, st := setupFieldPush(t)
			// as a store synced before #231 left it: fetched, no fields, no 402 recorded
			if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
				t.Fatal(err)
			}
			if err := st.SetSyncState(ctx, "custom_fields_402:p1", ""); err != nil {
				t.Fatal(err)
			}
			if err := st.SetProjectCustomFieldsFetchedAt(ctx, "p1", time.Now()); err != nil {
				t.Fatal(err)
			}
			fs.settings, fs.settingsCalls = tc.status, 0
			for i := 0; i < 3; i++ {
				if err := s.Puller().syncCustomFields(ctx, "p1", false); err != nil {
					t.Fatal(err)
				}
			}
			if fs.settingsCalls != 1 {
				t.Fatalf("custom_field_settings asked %d times, want once", fs.settingsCalls)
			}
			if got, err := st.ProjectCustomFieldsRefused(ctx, "p1"); err != nil || got != tc.refused {
				t.Fatalf("refused = %v %v, want %v", got, err, tc.refused)
			}
		})
	}
}

// A project whose fields are cached, or whose answer is recorded, is not asked again on a
// sync that is not full.
func TestKnownFieldSettingsNotRefetched(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t) // fetched with field cf1
	if err := st.SetSyncState(ctx, "custom_fields_402:p1", ""); err != nil {
		t.Fatal(err)
	}
	fs.settingsCalls = 0
	if err := s.Puller().syncCustomFields(ctx, "p1", false); err != nil {
		t.Fatal(err)
	}
	if fs.settingsCalls != 0 {
		t.Fatalf("fields are cached: asked %d times", fs.settingsCalls)
	}
	// a 403 recorded by this version: no fields, but the answer is known
	fs.settings = http.StatusForbidden
	if err := s.Puller().syncCustomFields(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	fs.settingsCalls = 0
	if err := s.Puller().syncCustomFields(ctx, "p1", false); err != nil {
		t.Fatal(err)
	}
	if fs.settingsCalls != 0 {
		t.Fatalf("the answer is recorded: asked %d times", fs.settingsCalls)
	}
}
