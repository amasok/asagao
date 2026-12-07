package config

import (
	"strings"
	"testing"
)

// [ui] language: only auto, ja, en (and nothing) are accepted; look-alikes are not.
func TestValidateLanguageAttack(t *testing.T) {
	for _, tc := range []struct {
		body string
		bad  bool
	}{
		{"[ui]\nlanguage = \" ja\"\n", true},
		{"[ui]\nlanguage = \"ja \"\n", true},
		{"[ui]\nlanguage = \"en\\n\"\n", true},
		{"[ui]\nlanguage = \"en-US\"\n", true},
		{"[ui]\nlanguage = \"japanese\"\n", true},
		{"[ui]\nlanguage = \"Auto\"\n", true},
		{"[ui]\nlanguage = \"ja\\u0000\"\n", true},
		{"[ui]\nlanguage = \"\\u001b[2Jen\"\n", true},
		{"[ui]\nlanguage = \"ja\"\ntheme = \"dark\"\n", false},
		{"[ui]\ntheme = \"dark\"\n", false}, // absent
	} {
		body := tc.body
		_, err := loadWith(t, &body)
		if tc.bad && (err == nil || !strings.Contains(err.Error(), "ui.language")) {
			t.Errorf("%q: err = %v, want ui.language error", tc.body, err)
		}
		if !tc.bad && err != nil {
			t.Errorf("%q: unexpected error %v", tc.body, err)
		}
	}
	// A value that is not a string is refused (as a parse error or a language error).
	for _, body := range []string{"[ui]\nlanguage = 1\n", "[ui]\nlanguage = true\n", "[ui]\nlanguage = [\"ja\"]\n"} {
		b := body
		if _, err := loadWith(t, &b); err == nil {
			t.Errorf("%q: accepted", body)
		}
	}
}
