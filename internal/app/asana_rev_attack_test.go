package app

import (
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// AsanaChangedElsewhere at its borders (Issue #283, design.md 3 章).
func TestAsanaChangedElsewhereBorders(t *testing.T) {
	cases := []struct {
		name  string
		known int64
		ok    bool
		revs  readmodel.Revs
		want  bool
	}{
		{"first read", 0, false, readmodel.Revs{Asana: 0}, true},
		{"first read, mine", 5, false, readmodel.Revs{Asana: 5, AsanaMine: true, AsanaStart: 5}, true},
		{"unchanged", 5, true, readmodel.Revs{Asana: 5}, false},
		{"unchanged, other started at it", 5, true, readmodel.Revs{Asana: 5, AsanaMine: false}, false},
		{"went down (another store)", 5, true, readmodel.Revs{Asana: 3, AsanaMine: true, AsanaStart: 1}, true},
		{"mine since known", 5, true, readmodel.Revs{Asana: 7, AsanaMine: true, AsanaStart: 5}, false},
		{"mine, started before known", 5, true, readmodel.Revs{Asana: 7, AsanaMine: true, AsanaStart: 2}, false},
		{"mine, but started after known (other's before)", 5, true, readmodel.Revs{Asana: 7, AsanaMine: true, AsanaStart: 6}, true},
		{"another's", 5, true, readmodel.Revs{Asana: 6}, true},
		{"broken asana_rev_by (not mine, start 0)", 5, true, readmodel.Revs{Asana: 6, AsanaMine: false, AsanaStart: 0}, true},
		{"mine flag false even with small start", 5, true, readmodel.Revs{Asana: 6, AsanaStart: 5}, true},
	}
	for _, c := range cases {
		if got := AsanaChangedElsewhere(c.known, c.ok, c.revs); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Query.Revs with no stores at all gives zeros, not an error or a panic.
func TestQueryRevsWithoutStores(t *testing.T) {
	r, err := Query{}.Revs(t.Context())
	if err != nil || r != (readmodel.Revs{}) {
		t.Fatalf("Revs = %+v, %v", r, err)
	}
}
