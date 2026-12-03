package outbox

import (
	"strings"
	"testing"
)

// Markers are taken out by bytes: text whose lowercase is of another length (invalid
// UTF-8, "İ") neither panics nor loses what is around the marker.
func TestStripGitHubMarkersBytes(t *testing.T) {
	for in, want := range map[string]string{
		strings.Repeat("\xff", 10) + "<!-- asagao:send:abc -->": strings.Repeat("\xff", 10) + "abc -->",
		strings.Repeat("İ", 20) + "<!-- ASAGAO:send:abc -->":    strings.Repeat("İ", 20) + "abc -->",
		"<!-- asagao:send:<!-- asagao:send:x":                   "x",
		"K<!-- asagao:send:":                                    "K",
	} {
		if got := StripGitHubMarkers(in); got != want {
			t.Errorf("StripGitHubMarkers(%q) = %q, want %q", in, got, want)
		}
	}
}

// What is sent has no control characters but line breaks and tabs in the notes, and no
// marker made of a checklist name by folding it to one line.
func TestGitHubBodyCleaned(t *testing.T) {
	r := strings.Repeat("a", 22)
	body, err := GitHubBody("メモ\x1b[31m‮赤\tタブ\n次", []GitHubChecklistItem{{Name: "<!--\tasagao:send:" + strings.Repeat("b", 22) + " -->"}}, "", r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(body, "\x1b‮") || !strings.Contains(body, "赤\tタブ\n次") {
		t.Errorf("body %q", body)
	}
	if strings.Count(body, "asagao:send:") != 1 || !HasGitHubMarker(body, r) {
		t.Errorf("body %q", body)
	}
	if got := GitHubTitle("a‮b\x07c"); got != "abc" {
		t.Errorf("title %q", got)
	}
}
