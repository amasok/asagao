package task

import "github.com/amasok/asagao/internal/i18n"

// The names of the task types and approval statuses, and the errors of the task rules, in
// both languages (Issue #184).
var (
	tSubtypeDefault   = i18n.New("タスク", "Task")
	tSubtypeMilestone = i18n.New("マイルストーン", "Milestone")
	tSubtypeApproval  = i18n.New("承認", "Approval")
	tSubtypeCustom    = i18n.New("カスタムタイプ", "Custom type")

	tApprovalPending  = i18n.New("承認待ち", "Pending")
	tApprovalApproved = i18n.New("承認済み", "Approved")
	tApprovalRejected = i18n.New("却下", "Rejected")
	tApprovalChanges  = i18n.New("要修正", "Changes requested")

	tChoiceLabel   = i18n.New("%s（%s）", "%s (%s)")
	tChoiceInvalid = i18n.New("%q は使えません。%s のどれかを指定してください", "%q cannot be used. Give one of %s")

	// tCopyName is written to Asana, in the language of the moment.
	tCopyName = i18n.New("%s のコピー", "Copy of %s")

	tTooLong     = i18n.New("長すぎます", "too long")
	tNameLong    = i18n.New("名前が%w（%d 文字まで、%d 文字あります）", "the name is %w (up to %d characters, it has %d)")
	tTitleLong   = i18n.New("タイトルが%w（%d 文字まで、%d 文字あります）", "the title is %w (up to %d characters, it has %d)")
	tNotesLong   = i18n.New("説明が%w（%d 文字まで、%d 文字あります）", "the description is %w (up to %d characters, it has %d)")
	tCommentLong = i18n.New("コメントが%w（%d 文字まで、%d 文字あります）", "the comment is %w (up to %d characters, it has %d)")
	tBodyLong    = i18n.New("本文が%w（%d 文字まで、%d 文字あります）", "the text is %w (up to %d characters, it has %d)")

	tNoChanges         = i18n.New("変更がありません", "there are no changes")
	tEmptyName         = i18n.New("タスク名が空です", "the task name is empty")
	tDateFormat        = i18n.New("%s は YYYY-MM-DD で書いてください: %q", "write %s as YYYY-MM-DD: %q")
	tSubtypeOneOf      = i18n.New("タスクの種類は %s のどれかです: %q", "the task type is one of %s: %q")
	tCustomEmpty       = i18n.New("%s が空です（カスタムタイプをやめるときは、種類をタスク・マイルストーン・承認のどれかにしてください）", "%s is empty (to stop using a custom type, set the type to a task, a milestone or an approval)")
	tApprovalOneOf     = i18n.New("承認の状態は %s のどれかです: %q", "the approval status is one of %s: %q")
	tNotApprovalTask   = i18n.New("承認タスクではないため、承認の状態は設定できません（種類を「承認」にすると設定できます）", "the task is not an approval, so it has no approval status (make its type Approval to set one)")
	tMilestoneStart    = i18n.New("マイルストーンには開始日を付けられません", "a milestone cannot have a start date")
	tMilestoneSetStart = i18n.New("%w（Asana が受け付けません。開始日を付けるには、種類を「タスク」に変えてください）", "%w (Asana does not accept it; change the type to Task to give it a start date)")
	tMilestoneHasStart = i18n.New("%w。開始日 (%s) があるため、マイルストーンにできません（開始日も一緒に外してください）", "%w: the task has a start date (%s), so it cannot become a milestone (remove the start date too)")
	tNotCustomType     = i18n.New("カスタムタイプのタスクではないため、カスタムタイプとそのステータスは設定できません", "the task is not of a custom type, so a custom type and its status cannot be set")
	tCustomTypeNeeded  = i18n.New("カスタムタイプを指定してください（resource_subtype が custom のタスクには種類が要ります）", "give a custom type (a task whose resource_subtype is custom needs one)")
	tStatusOtherType   = i18n.New("ステータス %q は、このタスクのカスタムタイプのものではありません", "status %q is not of this task's custom type")
	tDueNeededByStart  = i18n.New("開始日 (%s) があるため、期日だけを消すことはできません（開始日も一緒に消してください）", "the task has a start date (%s), so its due date cannot be removed alone (remove the start date too)")
	tStartNeedsDue     = i18n.New("開始日を付けるには期日も必要です", "a start date needs a due date")
	tStartAfterDue     = i18n.New("開始日 (%s) が期日 (%s) より後です", "the start date (%s) is after the due date (%s)")
)
