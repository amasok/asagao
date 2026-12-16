package readmodel

import (
	"slices"
	"testing"
)

// Issue #271: a view's columns are compared in order; nil is "the view does not choose".
func TestSavedViewSameColumns(t *testing.T) {
	v := SavedView{Project: "1", Name: "a", Columns: []string{"due", "tags"}}
	for _, tc := range []struct {
		cols []string
		same bool
	}{
		{[]string{"due", "tags"}, true},
		{[]string{"tags", "due"}, false},
		{[]string{"due"}, false},
		{nil, false},
		{[]string{"none"}, false},
	} {
		w := SavedView{Project: "1", Name: "b", Columns: tc.cols}
		if got := v.Same(w); got != tc.same {
			t.Errorf("%q: Same %v, want %v", tc.cols, got, tc.same)
		}
	}
	if !(SavedView{Project: "1"}).Same(SavedView{Project: "1"}) {
		t.Error("nil and nil differ")
	}
	if !(SavedView{Project: "1", Columns: []string{}}).Same(SavedView{Project: "1"}) {
		t.Error("[] and nil differ")
	}
}

// Compact keeps the columns' order and values (repeats too: the check refuses them); an
// empty one is nil.
func TestSavedViewCompactColumns(t *testing.T) {
	cols := []string{"tags", "field:1203", "due", "tags"}
	if got := (SavedView{Columns: cols}).Compact().Columns; !slices.Equal(got, cols) {
		t.Errorf("Compact: %q", got)
	}
	if got := (SavedView{Columns: []string{}}).Compact().Columns; got != nil {
		t.Errorf("empty: %#v", got)
	}
}

func TestSavedViewConditionsColumns(t *testing.T) {
	v := SavedView{Project: "1", Name: "a", Where: "local", Columns: []string{"tags", "field:1209876543210"}}
	got := v.Conditions()
	if want := []string{"where=local", "columns=tags,field:1209876543210"}; !slices.Equal(got, want) {
		t.Errorf("Conditions %q, want %q", got, want)
	}
	if got := (SavedView{Columns: []string{"none"}}).Conditions(); !slices.Equal(got, []string{"columns=none"}) {
		t.Errorf("none: %q", got)
	}
	if got := (SavedView{}).Conditions(); got != nil {
		t.Errorf("no columns: %q", got)
	}
}
