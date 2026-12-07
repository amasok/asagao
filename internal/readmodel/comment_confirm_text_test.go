package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Issue #194: both languages say the same thing, in words true of the CLI (--dry-run) and
// of MCP (dry_run) alike: start again from the dry run.
func TestCommentChangedSaysDryRunInBoth(t *testing.T) {
	ja, en := i18n.Message(i18n.Ja, ErrCommentChanged), i18n.Message(i18n.En, ErrCommentChanged)
	if !strings.Contains(ja, "dry run からやり直してください") {
		t.Errorf("ja %q", ja)
	}
	if !strings.Contains(en, "start again from the dry run") {
		t.Errorf("en %q", en)
	}
	for _, s := range []string{ja, en} {
		if strings.Contains(s, "--dry-run") || strings.Contains(s, "dry_run") {
			t.Errorf("%q names one entry point's spelling", s)
		}
	}
	// both say a used confirmation is refused too
	if !strings.Contains(ja, "使用済み") || !strings.Contains(en, "already used") {
		t.Errorf("ja %q en %q", ja, en)
	}
}
