package format

import (
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub's outbox entries (Issue #106).

func init() {
	describe(outbox.KindGitHubSetField, func(l i18n.Lang, _ outbox.Op, p outbox.GitHubSetField) string {
		name := p.FieldName
		if name == "" {
			name = tGHField.In(l)
		}
		if p.Value == nil {
			return tGHClearField.F(l, clip(name, 40))
		}
		return tGHSetField.F(l, clip(name, 40), clip(p.Display, 40))
	})
	describe(outbox.KindGitHubCreateDraft, func(l i18n.Lang, _ outbox.Op, p outbox.GitHubCreate) string {
		return tGHCreateDraft.F(l, clip(p.Title, 40))
	})
	describe(outbox.KindGitHubCreateIssue, func(l i18n.Lang, _ outbox.Op, p outbox.GitHubCreate) string {
		return tGHCreateIssue.F(l, clip(p.Repo, 40), clip(p.Title, 40))
	})
	describe(outbox.KindGitHubAddComment, func(l i18n.Lang, _ outbox.Op, p outbox.GitHubAddComment) string {
		return tGHAddComment.F(l, clip(p.To(), 60))
	})
	describe(outbox.KindGitHubAddToProject, func(l i18n.Lang, _ outbox.Op, p outbox.GitHubAddToProject) string {
		if p.Repo != "" && p.Number > 0 {
			return tGHAddToProject.F(l, clip(p.Repo, 40), p.Number)
		}
		return tGHAddAnyToProj.In(l)
	})
}

// GitHubDiscardReason says, in l, why a change to GitHub was dropped ("" for a reason of
// Asana's).
func GitHubDiscardReason(l i18n.Lang, reason string) string {
	switch reason {
	case "github_item_gone":
		return tGitHubItemGone.In(l)
	case "github_option_gone":
		return tGitHubOptionGone.In(l)
	case readmodel.DiscardReasonGitHubLoggedOut:
		return tGitHubLoggedOut.In(l)
	case readmodel.DiscardReasonGitHubAccountChanged:
		return tGitHubAccountMoved.In(l)
	}
	return ""
}
