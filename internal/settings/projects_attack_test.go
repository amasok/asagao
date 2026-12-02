package settings

import (
	"strings"
	"testing"
)

// The edges of owner/number: number 9 digits, leading zeros, signs, newline, look-alikes,
// owner 39/40 and the characters of an owner.
func TestAttackValidGitHubProject(t *testing.T) {
	for s, want := range map[string]bool{
		"o/1":                          true,
		"o/007":                        true,
		"o/999999999":                  true,
		"o/1000000000":                 false,
		"o/0":                          false,
		"o/000":                        false,
		"o/+1":                         false,
		"o/-1":                         false,
		"o/1\n":                        false,
		"\no/1":                        false,
		"o/1 ":                         false,
		" o/1":                         false,
		"o/1.0":                        false,
		"o/0x10":                       false,
		"o/１":                          false,
		"ｏ/1":                          false,
		"o/":                           false,
		"/1":                           false,
		"o":                            false,
		"o/1/2":                        false,
		"o//1":                         false,
		"o\\1":                         false,
		"o_x/1":                        false,
		"o.x/1":                        false,
		"o\x00/1":                      false,
		strings.Repeat("o", 39) + "/1": true,
		strings.Repeat("o", 40) + "/1": false,
		"":                             false,
	} {
		if got := ValidGitHubProject(s); got != want {
			t.Errorf("ValidGitHubProject(%q) = %v, want %v", s, got, want)
		}
	}
}
