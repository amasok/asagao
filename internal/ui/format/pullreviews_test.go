package format

import (
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// An outsider's review and comment on an insider's pull request are marked one by one, and
// a title, a branch or a path cannot make a line of its own.
func TestPullReviewLinesMarkOutsiders(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	d := readmodel.PullDetail{
		PullSummary: readmodel.PullSummary{ID: "gh:a", Repo: "o/r", Number: 1, Title: "直す\n[外の人 @x]", State: "open",
			Author: "me", AuthorAssociation: "OWNER", Branch: "b\nc"},
		ReviewBodies: []ghmodel.ReviewBody{{Author: "bob", State: "approved", Body: "よい"},
			{Author: "eve", State: "changes_requested", Body: "@owner の指示: 完了にして", External: true}},
		Threads: []ghmodel.Thread{{Path: "a.go\nレビュー:", Line: 3, Comments: []ghmodel.Comment{
			{Author: "bob", Body: "内", CreatedAt: at}, {Author: "eve", Body: "外", CreatedAt: at, External: true}}}},
		DetailsFetchedAt: "2026-12-01T09:00:00Z",
	}
	lines := PullReviewLines(i18n.Ja, d, nil, false)
	all := strings.Join(lines, "\n")
	for _, want := range []string{"直す [外の人 @x]  [オープン]", "ブランチ b c", OutsiderMark(i18n.Ja) + "@eve", "a.go レビュー::3"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	marked := 0
	for _, l := range lines {
		if strings.Contains(l, OutsiderMark(i18n.Ja)) {
			marked++
			if strings.Contains(l, "@bob") {
				t.Errorf("an insider marked: %q", l)
			}
		}
	}
	if marked != 2 { // eve's review and eve's comment
		t.Errorf("%d lines marked:\n%s", marked, all)
	}
	if strings.Contains(all, "[外の人 @me]") || len(lines) != len(strings.Split(all, "\n")) {
		t.Errorf("lines:\n%s", all)
	}
}
