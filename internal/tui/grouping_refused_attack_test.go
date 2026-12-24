package tui

import (
	"strings"
	"testing"
)

// Issue #231: a stale 402 flag on a project that has fields says nothing of the plan.
func TestAttackGroupByChooserStaleRefusedWithFields(t *testing.T) {
	st := groupingStore(t)
	if err := st.SetProjectCustomFieldsRefused(t.Context(), "p1", true); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.key("v", "g")
	if h.m.picker == nil || h.m.picker.kind != pickGroupBy {
		t.Fatalf("| should open the chooser, status %q", h.m.status)
	}
	if strings.Contains(h.m.status, "無料プラン") {
		t.Fatalf("status %q", h.m.status)
	}
}
