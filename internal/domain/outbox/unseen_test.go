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
