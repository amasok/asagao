package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

func TestApprovalSummary(t *testing.T) {
	for _, c := range []struct{ in, ja, en string }{
		{"notes: トップページの文言", "説明: トップページの文言", "Description: トップページの文言"},
		{"add_comment: ログイン", "コメントを足す: ログイン", "Add a comment: ログイン"},
		{"due_on, notes: a, notes: b ほか 2 件", "期日, 説明: a, notes: b ほか 2 件", ""},
		{"html_notes, owner: x", "説明, 責任者: x", ""},
		{"作業ステータス, due_on: x", "作業ステータス, 期日: x", ""},
		{"create_task", "作成", "Create"},
		{"create_task ほか 2 件", "作成 ほか 2 件", ""},
		{"create_task, set_parent and 2 more", "", "Create, Parent and 2 more"},
		{"github.add_comment: x", "GitHub にコメント: x", ""},
		{"approval_status, assignee, complete…: x", "承認, 担当者, 完了: x", ""},
		{"custom_type_status_…: x", "ステータス: x", ""},
		{"due_on, create_…: x", "期日, …: x", ""},                // (which of them is not known)
		{"Priority level, o…: x", "Priority level, o…: x", ""}, // (a custom field's, maybe)
		{"担当者, assignee: x", "担当者, 担当者: x", ""},                // (a custom field, and the assignee)
		{"html_notes, notes: x", "説明: x", ""},
		{"長い名前の欄…: x", "長い名前の欄…: x", ""},
		{"from_a_newer_version: x", "from_a_newer_version: x", ""},
		{"", "", ""},
	} {
		if got := ApprovalSummary(i18n.Ja, c.in); c.ja != "" && got != c.ja {
			t.Errorf("%q: %q, want %q", c.in, got, c.ja)
		}
		if got := ApprovalSummary(i18n.En, c.in); c.en != "" && got != c.en {
			t.Errorf("%q: %q, want %q", c.in, got, c.en)
		}
	}
}

// No kind of entry is shown by asagao's own name for it.
func TestApprovalSummaryOfEveryKind(t *testing.T) {
	for _, k := range outbox.AllKinds() {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := ApprovalSummary(l, approval.SummaryOf("x", 0, approval.SummaryWords(outbox.Op{Kind: k})))
			if s == "x" || strings.Contains(s, "_") || strings.Contains(s, "…") {
				t.Errorf("%s is shown as %q", k, s)
			}
		}
	}
}
