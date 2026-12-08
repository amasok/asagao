package outbox

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/oneline"
)

// Issue #209: a text value accepted is read back the same (GitHub's values are read through
// oneline.Fold), so that a value sent without an answer is not taken for a conflict.
func TestGitHubTextReadsBackTheSame(t *testing.T) {
	ok := []string{"東京\xe3\x80\x80本社", "a\xc2\xa0b", "plain value", "👩\xe2\x80\x8d💻"}
	for _, s := range ok {
		if err := CheckGitHubText(s); err != nil {
			t.Errorf("CheckGitHubText(%q) = %v", s, err)
		}
		if got := strings.TrimSpace(oneline.Fold(s)); got != s {
			t.Errorf("%q reads back as %q", s, got)
		}
	}
	bad := []string{"a\xe2\x80\xaeb", "a\xe2\x80\x8eb", "a\xd8\x9cb", "a\xe2\x81\xa6b", "a\U000E0041b", "a\x1bb", "a\u009bb"}
	for _, s := range bad {
		if CheckGitHubText(s) == nil {
			t.Errorf("CheckGitHubText(%q) accepted", s)
		}
	}
}

// Issue #209: a title keeps its spaces other than breaks (U+3000 stays) and drops controls.
func TestGitHubTitleKeepsWideSpace(t *testing.T) {
	if got := GitHubTitle(" 設計\xe3\x80\x80レビュー\n\x1b[2J "); got != "設計\xe3\x80\x80レビュー [2J" {
		t.Errorf("GitHubTitle = %q", got)
	}
}
