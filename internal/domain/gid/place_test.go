package gid

import (
	"encoding/json"
	"testing"
)

func TestPlaceOf(t *testing.T) {
	for _, tc := range []struct {
		gid  string
		want Place
	}{
		{"1201234567890", PlaceAsana},
		{"p1", PlaceAsana},
		{"local:0123456789abcdef", PlaceAsana}, // becomes an Asana gid when it is sent
		{"desk:0123456789abcdef", PlaceDesk},
		{"desk:", PlaceDesk},
		{"gh:PVTI_lADOABCD", PlaceUnknown}, // GitHub (#104): not Asana's
		{"PVTI_lADOABCD", PlaceUnknown},    // GitHub's own id, without the prefix
		{"jira:ABC-1", PlaceUnknown},
		{"DESK:abc", PlaceUnknown},
		{"local:", PlaceUnknown},
		{"local:../x", PlaceUnknown},
		{"local:desk:x", PlaceUnknown},
		{"", PlaceUnknown},
		{"1 2", PlaceUnknown},
	} {
		if got := PlaceOf(tc.gid); got != tc.want {
			t.Errorf("PlaceOf(%q) = %v, want %v", tc.gid, got, tc.want)
		}
	}
	if PlaceOf(NewDesk("0123456789abcdef")) != PlaceDesk || PlaceOf(NewLocal("0123456789abcdef")) != PlaceAsana {
		t.Error("NewDesk / NewLocal")
	}
}

func TestPrefixOf(t *testing.T) {
	for _, tc := range []struct{ id, want string }{
		{"desk:1", "desk:"},
		{"local:1", "local:"},
		{"gh:PVTI_x", "gh:"},
		{"GH:x", "gh:"},
		{"desk:", "desk:"},
		{"1201234567890", ""},
		{"PVTI_x", ""},
		{"a b:c", ""},
		{":x", ""},
		{"1a:x", ""},
		{"メモ: x", ""},
		{"", ""},
	} {
		if got := PrefixOf(tc.id); got != tc.want {
			t.Errorf("PrefixOf(%q) = %q, want %q", tc.id, got, tc.want)
		}
	}
}

// A place is written as the "local_only" flag of the views' JSON, left out for Asana's
// things (omitempty), and read back.
func TestPlaceJSON(t *testing.T) {
	type view struct {
		Place Place `json:"local_only,omitempty"`
	}
	for _, tc := range []struct {
		p    Place
		want string
		back Place
	}{
		{PlaceAsana, `{}`, PlaceAsana},
		{PlaceDesk, `{"local_only":true}`, PlaceDesk},
		{PlaceUnknown, `{"local_only":false}`, PlaceAsana},
	} {
		b, err := json.Marshal(view{tc.p})
		if err != nil || string(b) != tc.want {
			t.Errorf("Marshal(%v) = %s %v, want %s", tc.p, b, err, tc.want)
		}
		var v view
		if err := json.Unmarshal(b, &v); err != nil || v.Place != tc.back {
			t.Errorf("Unmarshal(%s) = %v %v, want %v", b, v.Place, err, tc.back)
		}
	}
	var v view
	if err := json.Unmarshal([]byte(`{"local_only":"yes"}`), &v); err == nil {
		t.Error("a local_only that is not a bool was read")
	}
}
