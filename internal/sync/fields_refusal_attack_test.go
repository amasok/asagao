package sync

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func mustT(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A 5xx or 401 on the one-off refetch records nothing: the next sync asks again, until
// Asana answers; the first 402 then settles it for good.
func TestAttackRefusalUnknownRetriedOnTransientFailure(t *testing.T) {
	ctx := context.Background()
	for _, transient := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusUnauthorized, http.StatusTooManyRequests} {
		fs, s, st := setupFieldPush(t)
		mustT(t, st.ReplaceProjectCustomFields(ctx, "p1", nil))
		mustT(t, st.SetSyncState(ctx, "custom_fields_402:p1", ""))
		mustT(t, st.SetProjectCustomFieldsFetchedAt(ctx, "p1", time.Now()))
		fs.settings, fs.settingsCalls = transient, 0
		for i := 0; i < 3; i++ {
			mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
		}
		if fs.settingsCalls != 3 {
			t.Fatalf("%d: asked %d times, want 3 (nothing was learned)", transient, fs.settingsCalls)
		}
		if v, _ := st.SyncState(ctx, "custom_fields_402:p1"); v != "" {
			t.Fatalf("%d: marker %q recorded on a transient failure", transient, v)
		}
		if unknown, _ := st.ProjectCustomFieldsRefusalUnknown(ctx, "p1"); !unknown {
			t.Fatalf("%d: no longer unknown", transient)
		}
		fs.settings, fs.settingsCalls = http.StatusPaymentRequired, 0
		for i := 0; i < 3; i++ {
			mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
		}
		if fs.settingsCalls != 1 {
			t.Fatalf("%d: after the 402, asked %d times, want 1", transient, fs.settingsCalls)
		}
		if got, _ := st.ProjectCustomFieldsRefused(ctx, "p1"); !got {
			t.Fatalf("%d: 402 not recorded", transient)
		}
	}
}

// A successful refetch that finds fields settles it: "0", and never again unknown even if
// the fields are later removed (a project with no field, answer known).
func TestAttackRefusalUnknownSuccessThenFieldsRemoved(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t)
	mustT(t, st.ReplaceProjectCustomFields(ctx, "p1", nil))
	mustT(t, st.SetSyncState(ctx, "custom_fields_402:p1", ""))
	fs.settingsCalls = 0
	mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
	if fs.settingsCalls != 1 {
		t.Fatalf("asked %d times", fs.settingsCalls)
	}
	if v, _ := st.SyncState(ctx, "custom_fields_402:p1"); v != "0" {
		t.Fatalf("marker = %q, want 0", v)
	}
	mustT(t, st.ReplaceProjectCustomFields(ctx, "p1", nil))
	mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
	if fs.settingsCalls != 1 {
		t.Fatalf("asked again (%d) though the answer was recorded", fs.settingsCalls)
	}
}

// A full sync always asks, records the answer, and a later non-full sync does not ask.
// "0" turns to "1" and back as Asana's answer changes.
func TestAttackFullSyncRecordsAndFlips(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t)
	steps := []struct {
		status int
		want   string
	}{{http.StatusPaymentRequired, "1"}, {0, "0"}, {http.StatusForbidden, "0"}, {http.StatusPaymentRequired, "1"}}
	for _, step := range steps {
		fs.settings, fs.settingsCalls = step.status, 0
		mustT(t, s.Puller().syncCustomFields(ctx, "p1", true))
		if fs.settingsCalls != 1 {
			t.Fatalf("status %d: full sync asked %d times", step.status, fs.settingsCalls)
		}
		if v, _ := st.SyncState(ctx, "custom_fields_402:p1"); v != step.want {
			t.Fatalf("status %d: marker %q, want %q", step.status, v, step.want)
		}
		mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
		if fs.settingsCalls != 1 {
			t.Fatalf("status %d: non-full sync asked again", step.status)
		}
	}
	// a 5xx on a full sync keeps the recorded answer
	fs.settings = http.StatusInternalServerError
	mustT(t, s.Puller().syncCustomFields(ctx, "p1", true))
	if v, _ := st.SyncState(ctx, "custom_fields_402:p1"); v != "1" {
		t.Fatalf("marker %q after a 5xx", v)
	}
}

// A project never fetched is fetched by a non-full sync (as before), whatever the marker.
func TestAttackNeverFetchedIsFetched(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t)
	mustT(t, st.SetSyncState(ctx, "custom_fields_402:p1", "0"))
	mustT(t, st.SetSyncState(ctx, "custom_fields:p1", ""))
	fs.settingsCalls = 0
	mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
	if fs.settingsCalls != 1 {
		t.Fatalf("asked %d times", fs.settingsCalls)
	}
}

// A project with cached fields is not refetched even when the marker is absent or a stray value.
func TestAttackCachedFieldsNeverRefetched(t *testing.T) {
	ctx := context.Background()
	for _, marker := range []string{"", "0", "1", "x"} {
		fs, s, st := setupFieldPush(t)
		mustT(t, st.SetSyncState(ctx, "custom_fields_402:p1", marker))
		fs.settingsCalls = 0
		for i := 0; i < 2; i++ {
			mustT(t, s.Puller().syncCustomFields(ctx, "p1", false))
		}
		if fs.settingsCalls != 0 {
			t.Fatalf("marker %q: asked %d times", marker, fs.settingsCalls)
		}
	}
}

// The push of a field setting (the project's fields fetched again) records "0" over a 402.
func TestAttackPushFieldSettingClearsRefusal(t *testing.T) {
	ctx := context.Background()
	_, s, st := setupOptions(t)
	mustT(t, st.SetProjectCustomFieldsRefused(ctx, "p1", true))
	mustT(t, st.SetProjectFieldLocal(ctx, "p1", "cf3", true, now))
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if v, _ := st.SyncState(ctx, "custom_fields_402:p1"); v != "0" {
		t.Fatalf("marker = %q, want 0", v)
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "p1"); got {
		t.Fatal("still refused")
	}
}
