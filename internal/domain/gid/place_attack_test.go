package gid

import (
	"strings"
	"testing"
)

// The edges of a GitHub id: 1 and 100 characters of the node-id alphabet are GitHub's; 0,
// 101, a newline, NUL, non-ASCII digits and other look-alikes are not, and are never the
// desk's or Asana's either.
func TestAttackGitHubIDEdges(t *testing.T) {
	for id, want := range map[string]Place{
		"gh:a":                           PlaceGitHub,
		"gh:" + strings.Repeat("Z", 100): PlaceGitHub,
		"gh:PR_kwDO-a=b_":                PlaceGitHub,
		"gh:" + strings.Repeat("Z", 101): PlaceUnknown,
		"gh:":                            PlaceUnknown,
		"gh:a\n":                         PlaceUnknown,
		"gh:a\x00":                       PlaceUnknown,
		"gh:١٢":                          PlaceUnknown, // Arabic-Indic digits
		"gh:ａ":                           PlaceUnknown, // full-width
		"GH:a":                           PlaceUnknown,
		"gh:a:b":                         PlaceUnknown,
		"gh:a b":                         PlaceUnknown,
		"gh:a/b":                         PlaceUnknown,
		"gh:desk:x":                      PlaceUnknown,
		"desk:gh:a":                      PlaceDesk,
		"gh:123456789":                   PlaceGitHub, // digits only: still not an Asana gid
		"123456789":                      PlaceAsana,
		"local:gh:a":                     PlaceUnknown,
		"gh:" + strings.Repeat("9", 100): PlaceGitHub,
		"gh:" + strings.Repeat("é", 3):   PlaceUnknown,
		" gh:a":                          PlaceUnknown,
		"gh:new:1":                       PlaceUnknown,
		"gh:PVTI_lADOABC":                PlaceGitHub, // a project item node id with the prefix is GitHub's, read-only
		"PVTI_lADOABC":                   PlaceUnknown,
		"gh:" + strings.Repeat("a", 100) + "\xff": PlaceUnknown,
	} {
		if got := PlaceOf(id); got != want {
			t.Errorf("PlaceOf(%q) = %v, want %v", id, got, want)
		}
		if IsGitHub(id) != (want == PlaceGitHub) {
			t.Errorf("IsGitHub(%q) = %v", id, IsGitHub(id))
		}
		if want == PlaceGitHub && (IsServer(id) || IsDesk(id) || IsLocal(id)) {
			t.Errorf("%q is also another place's", id)
		}
	}
	for _, p := range []Place{PlaceAsana, PlaceDesk, PlaceGitHub} {
		if q, ok := ParsePlace(p.String()); !ok || q != p {
			t.Errorf("ParsePlace(%q) = %v, %v", p.String(), q, ok)
		}
	}
	for _, s := range []string{"GitHub", "github ", "unknown", "", "gh"} {
		if _, ok := ParsePlace(s); ok {
			t.Errorf("ParsePlace(%q) accepted", s)
		}
	}
	if (PlaceGitHub).IsDesk() || !PlaceGitHub.IsZero() {
		t.Error("GitHub is not the desk")
	}
	if b, _ := PlaceGitHub.MarshalJSON(); string(b) != "false" {
		t.Errorf("GitHub marshals as %s", b)
	}
}
