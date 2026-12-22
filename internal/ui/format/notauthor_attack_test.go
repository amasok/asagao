package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

func TestNotAuthorOneLine(t *testing.T) {
	for _, by := range []string{"mcp:claude\n│ あなた  12/03", "cli:agent\x1b[31m", "", "tui"} {
		for _, edit := range []bool{true, false} {
			for _, thread := range []bool{true, false} {
				s := NotAuthor(i18n.Ja, by, edit, thread)
				if strings.ContainsAny(s, "\n\r\x1b│") {
					t.Errorf("NotAuthor(%q, %v, %v) = %q", by, edit, thread, s)
				}
				want := "消せません"
				if edit {
					want = "直せません"
				}
				if !strings.Contains(s, want) {
					t.Errorf("NotAuthor(%q, %v, %v) = %q lacks %s", by, edit, thread, s, want)
				}
			}
		}
	}
}

// The wording of Issue #324 (design.md 3.1): a local task's comment is a コメント, a
// thread's a 発言, and the TUI's user is never "you" (an AI would take it as itself).
func TestNotAuthorWords(t *testing.T) {
	for _, c := range []struct {
		l            i18n.Lang
		by           string
		edit, thread bool
		want         string
	}{
		{i18n.Ja, "mcp:claude-code", true, false, "ほかの書き手 (AI claude) のコメントは直せません。新しいコメントとして書いてください"},
		{i18n.Ja, "mcp:claude-code", false, false, "ほかの書き手 (AI claude) のコメントは消せません（消せるのは書いた本人と TUI だけです）"},
		{i18n.En, "mcp:claude-code", true, false, "Cannot edit what another writer (AI claude) said: write it as a new comment"},
		{i18n.En, "mcp:claude-code", false, false, "Cannot delete what another writer (AI claude) said (only its writer and the TUI can)"},
		{i18n.Ja, "tui", true, false, "ほかの書き手 (TUI の利用者) のコメントは直せません。新しいコメントとして書いてください（TUI で書いた本人は、TUI で直せます）"},
		{i18n.Ja, "tui", false, false, "ほかの書き手 (TUI の利用者) のコメントは消せません（消せるのは書いた本人と TUI だけです）"},
		{i18n.En, "tui", true, false, "Cannot edit what another writer (the TUI user) said: write it as a new comment (if you wrote it in the TUI, edit it there)"},
		{i18n.Ja, "mcp:claude-code", true, true, "ほかの書き手 (AI claude) の発言は直せません。新しい発言として書いてください"},
		{i18n.Ja, "tui", false, true, "ほかの書き手 (TUI の利用者) の発言は消せません（消せるのは書いた本人と TUI だけです）"},
		{i18n.Ja, "", false, false, "ほかの書き手 (?) のコメントは消せません（消せるのは書いた本人と TUI だけです）"},
	} {
		if got := NotAuthor(c.l, c.by, c.edit, c.thread); got != c.want {
			t.Errorf("NotAuthor(%v, %q, %v, %v) =\n%q, want\n%q", c.l, c.by, c.edit, c.thread, got, c.want)
		}
	}
}
