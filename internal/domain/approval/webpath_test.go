package approval

import "testing"

// web_path is given only in the states asagao web may approve (Issue #247, design.md 5 章).
func TestWebPath(t *testing.T) {
	const id = "apv_abcdefghijklmnopqrst"
	for _, tc := range []struct {
		id    string
		state State
		want  string
	}{
		{id, StateAwaiting, "/a/" + id},
		{id, StateHeld, "/a/" + id},
		{id, StateFailed, "/a/" + id},
		{id, StateSending, ""},
		{id, StateDone, ""},
		{id, StateDiscarded, ""},
		{id, "", ""},
		{id + "#1", StateAwaiting, ""},
		{"apv_x", StateAwaiting, ""},
		{"../x", StateAwaiting, ""},
	} {
		if got := WebPath(tc.id, tc.state); got != tc.want {
			t.Errorf("WebPath(%q, %q) = %q, want %q", tc.id, tc.state, got, tc.want)
		}
	}
}
