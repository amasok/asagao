package settings

import (
	"strings"
	"testing"
)

// The edges of an owner/name: owner 39/40, name 100/101, newline, dots, and look-alikes.
func TestAttackValidGitHubRepo(t *testing.T) {
	for s, want := range map[string]bool{
		"o/r":                                  true,
		strings.Repeat("o", 39) + "/r":         true,
		strings.Repeat("o", 40) + "/r":         false,
		"o/" + strings.Repeat("r", 100):        true,
		"o/" + strings.Repeat("r", 101):        false,
		"o/r\n":                                false,
		"o/r\x00":                              false,
		"\no/r":                                false,
		"o/.":                                  false,
		"o/..":                                 false,
		"o/...":                                false,
		"o/.git":                               true,
		"o/a.b":                                true,
		"/r":                                   false,
		"o/":                                   false,
		"o//r":                                 false,
		"o/r/s":                                false,
		"o\\r":                                 false,
		"o/r s":                                false,
		"o/ｒ":                                  false,
		"ｏ/r":                                  false,
		"o_x/r":                                false, // '_' is not allowed in an owner
		"o/r;rm -rf":                           false,
		"o/r\"}) { id } query X { viewer { id": false,
		"":                                     false,
	} {
		if got := ValidGitHubRepo(s); got != want {
			t.Errorf("ValidGitHubRepo(%q) = %v, want %v", s, got, want)
		}
	}
}
