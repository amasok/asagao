package cli

import (
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// task show's section of pull requests says a PR field's mismatch (Issue #167), also when
// no pull request is linked, and is not there when there is neither.
func TestPrintTaskPullsFieldMismatch(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	gh := readmodel.GitHubView{InUse: true, SyncedAt: now}
	var b strings.Builder
	printTaskPulls(&b, i18n.Ja, usecase.TaskPullsView{GitHub: gh}, now)
	if b.String() != "" {
		t.Fatalf("a section without pull requests or a mismatch:\n%s", b.String())
	}
	printTaskPulls(&b, i18n.Ja, usecase.TaskPullsView{GitHub: gh, FieldMismatch: &readmodel.PRFieldMismatch{Field: "PR",
		OnlyInField: []string{"https://github.com/owner/repo/pull/13"}}}, now)
	out := b.String()
	for _, want := range []string{"プルリクエスト:", "  ! PR 欄と食い違い: PR 欄だけ owner/repo#13\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}
