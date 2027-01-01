package outbox

import (
	"errors"
	"strings"
	"testing"
)

// A text pasted from a page is taken without its characters that have no width; those that
// were refused still are, and the joiners of an emoji stay.
func TestGitHubCommentLeavesOutWhatHasNoWidth(t *testing.T) {
	marker := GitHubMarker(commentMark)
	family := "\U0001f468\u200d\U0001f469"
	for in, want := range map[string]string{
		"a\u200bb\u2060c\u2064d\ufeff":              "abcd",
		"\ufeff\n\u200b\n本文":                        "本文",
		family + "\u200d 家族 \ufe0f\u200c":           family + " 家族",
		"a\u200d<!-- asagao:send:":                  "a",
		"<!-- \u200basagao:send:x":                  "x",
		"<!-- <!-- asagao:send:\ufe0fasagao:send:x": "x",
	} {
		got, err := GitHubCommentBody(in, "", commentMark)
		if err != nil || got != want+"\n\n"+marker {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
		edited, err := GitHubCommentEdited(in, commentMark)
		if err != nil || edited != got {
			t.Errorf("%q edited = %q, %v", in, edited, err)
		}
	}
	for in, want := range map[string]error{
		"\u200b \ufeff\u200d": ErrGitHubCommentEmpty,
		"a\u200b\u202eb":      ErrGitHubCommentControl,
		"a\u200e\u200bb":      ErrGitHubCommentControl,
		"a\u200b\U000e0041":   ErrGitHubCommentControl,
		"a\u200b\x1b[31m":     ErrGitHubCommentControl,
		"a\u200b\xff":         ErrGitHubCommentControl,
	} {
		if _, err := GitHubCommentBody(in, "", commentMark); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", in, err, want)
		}
	}
	// what has no width does not count
	if _, err := GitHubCommentBody(strings.Repeat("あ", MaxGitHubNotes)+"\u200b", "", commentMark); err != nil {
		t.Errorf("the longest: %v", err)
	}
}

// However the markers are put into each other, what is left has none, is not changed by the
// store's reads, and takes no more than a few looks at the text (far too long otherwise).
func TestStripGitHubMarkersNested(t *testing.T) {
	const n = 30_000
	for name, in := range map[string]string{
		"nested":  strings.Repeat("<!-- asagao:", n) + strings.Repeat("send:", n) + "x",
		"joiners": strings.Repeat("<!--\u200d", n) + "<!-- asagao:send:" + strings.Repeat(" asagao:send:", n) + "x",
		"many":    strings.Repeat("<!-- ASAGAO:send:", n) + "x",
	} {
		got := StripGitHubMarkers(in)
		if got != "x" {
			t.Errorf("%s: %d bytes left: %.60q", name, len(got), got)
		}
	}
	fence := "<!-- asagao:send:\ufe0f```\ncode"
	if got := GitHubNotes(fence); got != "```\ncode" {
		t.Errorf("notes = %q", got)
	}
	if got, err := GitHubMarkedBody(fence, commentMark); err != nil || got != "```\ncode\n\n"+GitHubMarker(commentMark) {
		t.Errorf("a body a person wrote = %q, %v", got, err)
	}
	if got := GitHubChecklistName("<!-- asagao:send:\ufe0fa"); got != "a" {
		t.Errorf("name = %q", got)
	}
}

// Of a text to append, only the selector out of its place is left out.
func TestCleanAppendLeavesOutSelectors(t *testing.T) {
	for in, want := range map[string]string{"\ufe0fa": "a", "a \ufe0fb": "a b", "❤\ufe0f": "❤\ufe0f", "a\ufe0f\ufe0f": "a\ufe0f"} {
		if got, err := CleanAppend(in); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, err := CleanAppend(" \ufe0f "); err == nil {
		t.Errorf("nothing seen = %q", got)
	}
}
