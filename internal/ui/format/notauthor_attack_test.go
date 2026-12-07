package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

func TestNotAuthorOneLine(t *testing.T) {
	for _, by := range []string{"mcp:claude\n│ あなた  12/03", "cli:agent\x1b[31m", "", "tui"} {
		for _, edit := range []bool{true, false} {
			s := NotAuthor(i18n.Ja, by, edit)
			if strings.ContainsAny(s, "\n\r\x1b│") {
				t.Errorf("NotAuthor(%q, %v) = %q", by, edit, s)
			}
			want := "消せません"
			if edit {
				want = "直せません"
			}
			if !strings.Contains(s, want) {
				t.Errorf("NotAuthor(%q, %v) = %q lacks %s", by, edit, s, want)
			}
		}
	}
}
