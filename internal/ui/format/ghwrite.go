package format

import (
	"fmt"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub's outbox entries (Issue #106).

func init() {
	describe(outbox.KindGitHubSetField, func(_ outbox.Op, p outbox.GitHubSetField) string {
		name := p.FieldName
		if name == "" {
			name = "フィールド"
		}
		if p.Value == nil {
			return fmt.Sprintf("GitHub の %s を空に", clip(name, 40))
		}
		return fmt.Sprintf("GitHub の %s を「%s」に", clip(name, 40), clip(p.Display, 40))
	})
}

// GitHubDiscardReason says why a change to GitHub was dropped ("" for a reason of Asana's).
func GitHubDiscardReason(reason string) string {
	switch reason {
	case "github_item_gone":
		return "Item が Project から外されていました"
	case "github_option_gone":
		return "フィールドか選択肢が Project から消えていました"
	case readmodel.DiscardReasonGitHubLoggedOut:
		return "GitHub からログアウトしました"
	case readmodel.DiscardReasonGitHubAccountChanged:
		return "GitHub のアカウントが変わりました"
	}
	return ""
}
