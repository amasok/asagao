package format

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The projects a sync skipped (#222).
var (
	tSkippedProjects = i18n.NewN("%d 件のプロジェクトを同期できませんでした (次の同期でもう一度試します): %s",
		"Could not sync %d project (the next sync tries again): %s",
		"Could not sync %d projects (the next sync tries again): %s")
	tSkippedMore        = i18n.New("ほか %d 件", "%d more")
	tSkipForbidden      = i18n.New("権限がありません", "no access")
	tSkipNotFound       = i18n.New("見つかりません", "not found")
	tSkipRateLimited    = i18n.New("Asana の回数制限", "Asana's rate limit")
	tSkipServerError    = i18n.New("Asana のエラー %d", "Asana error %d")
	tSkipOther          = i18n.New("エラー %d", "error %d")
	tSkippedListSep     = i18n.New("、", ", ")
	tSkippedReasonParen = i18n.New("%s (%s)", "%s (%s)")
)

// skippedShown is how many skipped projects are named; the rest are counted.
const skippedShown = 5

// SkippedProjects tells, in one line, which projects a sync could not sync and why
// (readmodel.SyncResult.Skipped). "" when none was skipped.
func SkippedProjects(l i18n.Lang, skipped []readmodel.SkippedProject) string {
	if len(skipped) == 0 {
		return ""
	}
	var parts []string
	for i, sk := range skipped {
		if i == skippedShown {
			parts = append(parts, tSkippedMore.F(l, len(skipped)-skippedShown))
			break
		}
		name := Line(termsafe.String(sk.Name))
		if name == "" {
			name = Line(termsafe.String(sk.GID))
		}
		parts = append(parts, tSkippedReasonParen.F(l, name, SkipReason(l, sk)))
	}
	return tSkippedProjects.N(l, len(skipped), len(skipped), strings.Join(parts, tSkippedListSep.In(l)))
}

// SkipReason is why a project was skipped, in l.
func SkipReason(l i18n.Lang, sk readmodel.SkippedProject) string {
	switch sk.Reason {
	case readmodel.SkipForbidden:
		return tSkipForbidden.In(l)
	case readmodel.SkipNotFound:
		return tSkipNotFound.In(l)
	case readmodel.SkipRateLimited:
		return tSkipRateLimited.In(l)
	case readmodel.SkipServerError:
		return tSkipServerError.F(l, sk.Status)
	}
	return tSkipOther.F(l, sk.Status)
}
