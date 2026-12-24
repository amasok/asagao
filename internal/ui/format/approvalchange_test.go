package format

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func TestApprovalChange(t *testing.T) {
	val := func(v any) *any { return &v }
	type field = readmodel.ApprovalChangeField
	for _, tc := range []struct {
		op     string
		fields []field
		ja, en string
	}{
		{"update_task", []field{{Name: "due_on", Before: val("a"), After: "b"}, {Name: "name", After: "c"}}, "期日 a → b, 名前 → c", ""},
		{"update_task", []field{{Name: "due_on", Before: val("a")}}, "期日 a → （空）", ""},
		{"update_task", []field{{Name: "assignee", Before: val("111"), After: "222"}}, "担当者を変える", "Change the assignee"},
		{"update_task", nil, "", ""},
		{"set_custom_field", []field{{Name: "name", Before: val(nil), After: 1.2e6}}, "name → 1200000", "name → 1200000"},
		{"set_custom_field", []field{{Name: "メモ", Append: []string{"x", "y"}}}, "メモ + x y", ""},
		{"move_task", []field{{Name: "section", Before: val("前半"), After: "後半"}}, "セクション 前半 → 後半", ""},
		{"set_parent", []field{{Name: "parent", Before: val(nil), After: "親"}}, "親タスク → 親", ""},
		// what adds or takes off something is not a change of a name or a text
		{"upload_attachment", []field{{Name: "name", Before: val(nil), After: "report.txt"}}, "添付: report.txt", "Attach: report.txt"},
		{"add_comment", []field{{Name: "text", Before: val(nil), After: "hello"}}, "コメント: hello", "Comment: hello"},
		{"remove_tag", []field{{Name: "tag", Before: val("急ぎ")}}, "タグを外す: 急ぎ", ""},
		{"create_task", []field{{Name: "name", Before: val(nil), After: "撮る"}, {Name: "assignee", Before: val(nil), After: "111"}}, "作成: 撮る", "Create: 撮る"},
		{"delete_task", nil, "削除", "Delete"},
		{"update_project_brief", []field{{Name: "delete", Before: val(false), After: true}}, "プロジェクトの概要: 消す", ""},
		{"github.add_comment", []field{{Name: "to", Before: val(nil), After: "o/r#7"}, {Name: "text", Before: val(nil), After: "ok"}}, "GitHub にコメント: o/r#7, ok", ""},
		{"later_kind", []field{{Name: "x", After: "y"}}, "later_kind: y", ""},
	} {
		c := readmodel.ApprovalChange{Op: tc.op, Fields: tc.fields}
		if got := ApprovalChange(i18n.Ja, c); got != tc.ja {
			t.Errorf("%s: got %q, want %q", tc.op, got, tc.ja)
		}
		if got := ApprovalChange(i18n.En, c); tc.en != "" && got != tc.en {
			t.Errorf("%s: got %q, want %q", tc.op, got, tc.en)
		}
	}
}
