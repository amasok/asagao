package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func TestSkippedProjects(t *testing.T) {
	if got := SkippedProjects(i18n.En, nil); got != "" {
		t.Errorf("none skipped: %q", got)
	}
	one := []readmodel.SkippedProject{{GID: "p1", Name: "Work", Status: 403, Reason: readmodel.SkipForbidden}}
	if got, want := SkippedProjects(i18n.En, one), "Could not sync 1 project (the next sync tries again): Work (no access)"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	two := append(one, readmodel.SkippedProject{GID: "p2", Name: "Home\x1b[31m\nx", Status: 503, Reason: readmodel.SkipServerError})
	got := SkippedProjects(i18n.Ja, two)
	if want := "2 件のプロジェクトを同期できませんでした (次の同期でもう一度試します): Work (権限がありません)、Home[31m x (Asana のエラー 503)"; got != want {
		t.Errorf("ja: %q, want %q", got, want)
	}
	var many []readmodel.SkippedProject
	for range 7 {
		many = append(many, readmodel.SkippedProject{GID: "g", Reason: readmodel.SkipNotFound, Status: 404})
	}
	got = SkippedProjects(i18n.En, many)
	if !strings.HasPrefix(got, "Could not sync 7 projects") || !strings.HasSuffix(got, "g (not found), 2 more") {
		t.Errorf("many: %q", got)
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("control characters shown: %q", got)
	}
}
