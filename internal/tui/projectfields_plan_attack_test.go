package tui

import (
	"context"
	"strings"
	"testing"
)

// A project with no marker at all (old store) still says "not fetched yet", and a project
// whose marker is "0" does too; only "1" mentions the plan.
func TestAttackProjectFieldsMarkerValues(t *testing.T) {
	for _, tc := range []struct {
		marker string
		plan   bool
	}{{"", false}, {"0", false}, {"1", true}} {
		st, ctx := fixtureStore(t), context.Background()
		if err := st.ReplaceProjectCustomFields(ctx, "p1", nil); err != nil {
			t.Fatal(err)
		}
		if tc.marker != "" {
			if err := st.SetSyncState(ctx, "custom_fields_402:p1", tc.marker); err != nil {
				t.Fatal(err)
			}
		}
		h := projectHarness(t, st, nil)
		h.run(h.m.loadProjectFields("p1"))
		if got := strings.Contains(h.m.status, "無料プラン"); got != tc.plan {
			t.Fatalf("marker %q: status %q", tc.marker, h.m.status)
		}
	}
}
