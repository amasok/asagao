package gid

import "testing"

func TestIsLocal(t *testing.T) {
	for _, tc := range []struct {
		gid  string
		want bool
	}{
		{"local:0123456789abcdef", true},
		{"local:", true},
		{"local:local:x", true},
		{"1201234567890", false},
		{"", false},
		{"Local:abc", false},      // the prefix is case sensitive
		{" local:abc", false},     // not trimmed
		{"xlocal:abc", false},     // only at the start
		{"local", false},          // without the colon
		{"1200:local:abc", false}, // in the middle
	} {
		if got := IsLocal(tc.gid); got != tc.want {
			t.Errorf("IsLocal(%q) = %v, want %v", tc.gid, got, tc.want)
		}
	}
}

func TestNewLocal(t *testing.T) {
	for _, tc := range []struct{ id, want string }{
		{"0123456789abcdef", "local:0123456789abcdef"},
		{"", "local:"},
	} {
		got := NewLocal(tc.id)
		if got != tc.want {
			t.Errorf("NewLocal(%q) = %q, want %q", tc.id, got, tc.want)
		}
		if !IsLocal(got) {
			t.Errorf("IsLocal(NewLocal(%q)) = false", tc.id)
		}
	}
}

func TestIsDesk(t *testing.T) {
	for _, tc := range []struct {
		gid  string
		want bool
	}{
		{"desk:0123456789abcdef", true},
		{"desk:", true},
		{"Desk:abc", false},
		{" desk:abc", false},
		{"local:abc", false},
		{"1201234567890", false},
		{"", false},
		{"1200:desk:abc", false},
	} {
		if got := IsDesk(tc.gid); got != tc.want {
			t.Errorf("IsDesk(%q) = %v, want %v", tc.gid, got, tc.want)
		}
	}
	if IsLocal(NewDesk("0123456789abcdef")) {
		t.Error("a desk gid must not be a local gid: it never reaches Asana")
	}
	if IsDesk(NewLocal("0123456789abcdef")) {
		t.Error("a local gid must not be a desk gid")
	}
}

func TestNewDesk(t *testing.T) {
	got := NewDesk("0123456789abcdef")
	if got != "desk:0123456789abcdef" || !IsDesk(got) {
		t.Errorf("NewDesk = %q", got)
	}
}

func TestIsServer(t *testing.T) {
	for _, tc := range []struct {
		gid  string
		want bool
	}{
		{"1201234567890", true},
		{"p1", true},          // the fakes of the tests
		{"real-tag_1", true},  // ditto
		{"", false},           // nothing to ask
		{"local:abc", false},  // created offline, not in Asana yet
		{"desk:abc", false},   // local-only: never asked of Asana
		{"DESK:abc", false},   // any prefix
		{"12/../34", false},   // could change the path
		{"12%2F34", false},    // ditto, escaped
		{"..", false},         // ditto
		{"12 34", false},      // spaces
		{"12\n34", false},     // control characters
		{"１２３", false},        // not ASCII
		{"12?opt=1", false},   // a query
		{"12#frag", false},    // a fragment
		{"desk%3Aabc", false}, // an escaped prefix
		// Issue #107: an allow list. GitHub's ids have upper-case letters.
		{"gh:PVTI_lADOABCD", false},
		{"PVTI_lADOABCD", false},
		{"PR_kwDOABCD", false},
		{"MDU6SXNzdWUx", false},
		{"P1", false},
		{"-1", false},
		{"_1", false},
	} {
		if got := IsServer(tc.gid); got != tc.want {
			t.Errorf("IsServer(%q) = %v, want %v", tc.gid, got, tc.want)
		}
	}
}
