package format

import (
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

var (
	tSummaryComment    = i18n.New("コメントを足す", "Add a comment")
	tSummaryUpdateTask = i18n.New("タスクを変える", "Change a task")
	tSummaryUpdateProj = i18n.New("プロジェクトを変える", "Change a project")
	tSummaryField      = i18n.New("カスタムフィールド", "Custom field")
	tSummaryGitHub     = i18n.New("GitHub の Projects のフィールド", "GitHub project field")
)

// summaryWords are the words of asagao's own in an approval's summary (approval.SummaryWords):
// the fields of a task and of a project, and the kinds.
var summaryWords = func() map[string]func(l i18n.Lang) string {
	words := map[string]func(l i18n.Lang) string{}
	for k := range fieldLabels {
		words[k] = func(l i18n.Lang) string { return PayloadLabel(l, k) }
	}
	for _, k := range []string{"html_notes", "owner", "color"} { // (a project's, besides those)
		words[k] = func(l i18n.Lang) string { return PayloadLabel(l, k) }
	}
	for k, t := range approvalKinds {
		words[string(k)] = t.In
	}
	for k, t := range map[outbox.Kind]i18n.Text{
		outbox.KindAddComment: tSummaryComment, outbox.KindMoveTask: tApproveSection, outbox.KindSetParent: tApproveParent,
		outbox.KindUpdateTask: tSummaryUpdateTask, outbox.KindUpdateProject: tSummaryUpdateProj,
		outbox.KindSetCustomField: tSummaryField, outbox.KindGitHubSetField: tSummaryGitHub,
	} {
		words[string(k)] = t.In
	}
	return words
}()

// ApprovalSummary is an approval's summary as a person reads it in l: the fields and the
// kinds it starts with by the names the screens give them (「説明: トップページ」 for "notes: トップ
// ページ"). The summary itself keeps asagao's own names, which --json and the MCP server give.
// A custom field's name is the user's own word and stays; one that is called as a field of
// asagao's ("notes") cannot be told from it here.
func ApprovalSummary(l i18n.Lang, summary string) string {
	words, rest := approval.SplitSummary(summary)
	var out, ours []string
	for _, w := range words {
		name := summaryWord(l, w)
		if name != w { // (notes and html_notes are one; a custom field of the same name is another)
			if slices.Contains(ours, name) {
				continue
			}
			ours = append(ours, name)
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ") + rest
}

// summaryWord is one word of a summary's head: a word of asagao's own by its name, also when
// it was cut ("custom_type_status_…").
func summaryWord(l i18n.Lang, w string) string {
	if f, ok := summaryWords[w]; ok {
		return f(l)
	}
	start, cut := strings.CutSuffix(w, "…")
	if !cut || len(start) < 4 { // (too little to tell it from a custom field's name)
		return w
	}
	name, n := "", 0
	for k, f := range summaryWords {
		if strings.HasPrefix(k, start) {
			name = f(l)
			n++
		}
	}
	switch n {
	case 0:
		return w
	case 1:
		return name
	}
	return "…" // (which one is not known)
}
