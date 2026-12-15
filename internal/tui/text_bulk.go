package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the changes to the marked tasks and of the field list (bulk.go,
// bulkedit.go; #184, design 3 章). The count of tasks is the first argument of the
// counted texts (counted, setBulk).

// Marks, the confirmation and the result.
var (
	tBulkGone          = i18n.New("対象のタスクが一覧から見えなくなったので取り消しました", "Cancelled: the tasks are no longer in the list")
	tBulkNoMarkNotif   = i18n.New("通知には印を付けられません", "Notifications cannot be marked")
	tBulkGroupEmpty    = i18n.New("このグループには、見えているタスクがありません", "This group has no task shown")
	tBulkGroupUnmarked = i18n.NewN("このグループの %d 件の印を外しました", "Unmarked %d task of this group", "Unmarked %d tasks of this group")
	tBulkGroupMarked   = i18n.NewN("このグループの %d 件に印を付けました", "Marked %d task of this group", "Marked %d tasks of this group")
	tBulkUnmarkedAll   = i18n.New("印をすべて外しました", "Unmarked all")
	tBulkMarked        = i18n.NewN("%d 件に印を付けました", "Marked %d task", "Marked %d tasks")
	// tBulkNote is a note after the question: "（1 件はすでに完了）"
	tBulkNote              = i18n.New("（%s）", " (%s)")
	tBulkDeskSkipped       = i18n.NewN("ローカルの %d 件は飛ばしました", "%d local task skipped", "%d local tasks skipped")
	tBulkResultDeskSkipped = i18n.NewN("%s。ローカルの %d 件は飛ばしました", "%s. Skipped %d local task", "%s. Skipped %d local tasks")
	tBulkMixed             = i18n.New("（Asana %d 件 (送ります)・ローカル %d 件 (送りません)）", " (Asana: %d, sent; local: %d, not sent)")
	tBulkConflicted        = i18n.NewN("（%d 件は競合中のため、解決するまで送られません）", " (%d is in conflict: not sent until it is resolved)", " (%d are in conflict: not sent until they are resolved)")
	tBulkReason            = i18n.NewN("%s (%d 件)", "%s (%d task)", "%s (%d tasks)")
	tBulkFailed            = i18n.NewN("%s。%d 件は変更できませんでした: %s", "%s. %d task could not be changed: %s", "%s. %d tasks could not be changed: %s")
	// tBulkReasonGID is how the errors of the store and the use cases name a task by its
	// gid ("タスク 123 は…"); reasonKind says it as tBulkReasonTask, to count the failures
	// of one reason together.
	tBulkReasonGID  = i18n.New("タスク %s は", "task %s is")
	tBulkReasonTask = i18n.New("タスクは", "the task is")
	tBulkDeskSent   = i18n.New("ローカルのタスク %s は Asana に送られました", "the local task %s was sent to Asana")
)

// The changes: question, result, what the tasks left out have, and all unchanged.
var (
	tBulkAskComplete     = i18n.NewN("%d 件を完了にします", "Complete %d task", "Complete %d tasks")
	tBulkDidComplete     = i18n.NewN("%d 件を完了にしました", "Completed %d task", "Completed %d tasks")
	tBulkAlreadyComplete = i18n.NewN("%d 件はすでに完了", "%d already complete", "%d already complete")
	tBulkAllComplete     = i18n.New("すべてすでに完了です", "All are complete already")
	tBulkAskReopen       = i18n.NewN("%d 件を未完了に戻します", "Reopen %d task", "Reopen %d tasks")
	tBulkDidReopen       = i18n.NewN("%d 件を未完了に戻しました", "Reopened %d task", "Reopened %d tasks")
	tBulkAlreadyOpen     = i18n.NewN("%d 件はすでに未完了", "%d already open", "%d already open")
	tBulkAllOpen         = i18n.New("すべてすでに未完了です", "All are open already")

	tBulkAskMove    = i18n.NewN("%d 件を「%s」に移動します", "Move %d task to \"%s\"", "Move %d tasks to \"%s\"")
	tBulkDidMove    = i18n.NewN("%d 件を「%s」に移動しました", "Moved %d task to \"%s\"", "Moved %d tasks to \"%s\"")
	tBulkAlreadyIn  = i18n.NewN("%d 件はすでに「%s」にある", "%d already in \"%s\"", "%d already in \"%s\"")
	tBulkAllIn      = i18n.New("すべてすでに「%s」にあります", "All are in \"%s\" already")
	tBulkNoProject  = i18n.New("どのプロジェクトのセクションに移動するか決められません（プロジェクトを開いてから選んでください）", "Cannot tell which project's sections to move to (open a project, then choose)")
	tBulkNoSections = i18n.New("このプロジェクトにはセクションがありません", "This project has no sections")

	tBulkAskAssign       = i18n.NewN("%d 件の担当者を %s にします", "Assign %d task to %s", "Assign %d tasks to %s")
	tBulkDidAssign       = i18n.NewN("%d 件の担当者を %s にしました", "Assigned %d task to %s", "Assigned %d tasks to %s")
	tBulkAlreadyAssigned = i18n.NewN("%d 件はすでに担当者が %s", "%d already assigned to %s", "%d already assigned to %s")
	tBulkAllAssigned     = i18n.New("すべてすでに担当者が %s です", "All are assigned to %s already")

	tBulkAskDue       = i18n.NewN("%d 件の期日を %s にします", "Set the due date of %d task to %s", "Set the due date of %d tasks to %s")
	tBulkDidDue       = i18n.NewN("%d 件の期日を %s にしました", "Set the due date of %d task to %s", "Set the due date of %d tasks to %s")
	tBulkAlreadyDue   = i18n.NewN("%d 件はすでに期日が %s", "%d already due %s", "%d already due %s")
	tBulkAllDue       = i18n.New("すべてすでに期日が %s です", "All are due %s already")
	tBulkAskNoDue     = i18n.NewN("%d 件の期日をなしにします", "Clear the due date of %d task", "Clear the due date of %d tasks")
	tBulkDidNoDue     = i18n.NewN("%d 件の期日をなしにしました", "Cleared the due date of %d task", "Cleared the due date of %d tasks")
	tBulkAlreadyNoDue = i18n.NewN("%d 件はすでに期日がない", "%d already without a due date", "%d already without a due date")
	tBulkAllNoDue     = i18n.New("すべてすでに期日がありません", "None has a due date already")

	tBulkAskStart       = i18n.NewN("%d 件の開始日を %s にします", "Set the start date of %d task to %s", "Set the start date of %d tasks to %s")
	tBulkDidStart       = i18n.NewN("%d 件の開始日を %s にしました", "Set the start date of %d task to %s", "Set the start date of %d tasks to %s")
	tBulkAlreadyStart   = i18n.NewN("%d 件はすでに開始日が %s", "%d already start %s", "%d already start %s")
	tBulkAllStart       = i18n.New("すべてすでに開始日が %s です", "All start %s already")
	tBulkAskNoStart     = i18n.NewN("%d 件の開始日をなしにします", "Clear the start date of %d task", "Clear the start date of %d tasks")
	tBulkDidNoStart     = i18n.NewN("%d 件の開始日をなしにしました", "Cleared the start date of %d task", "Cleared the start date of %d tasks")
	tBulkAlreadyNoStart = i18n.NewN("%d 件はすでに開始日がない", "%d already without a start date", "%d already without a start date")
	tBulkAllNoStart     = i18n.New("すべてすでに開始日がありません", "None has a start date already")

	tBulkAskTag          = i18n.NewN("%d 件に「%s」を付けます", "Add \"%[2]s\" to %[1]d task", "Add \"%[2]s\" to %[1]d tasks")
	tBulkDidTag          = i18n.NewN("%d 件に「%s」を付けました", "Added \"%[2]s\" to %[1]d task", "Added \"%[2]s\" to %[1]d tasks")
	tBulkAlreadyTagged   = i18n.NewN("%d 件はすでに付いている", "%d have it already", "%d have it already")
	tBulkAllTagged       = i18n.New("すべてすでに「%s」が付いています", "All have \"%s\" already")
	tBulkAskUntag        = i18n.NewN("%d 件から「%s」を外します", "Remove \"%[2]s\" from %[1]d task", "Remove \"%[2]s\" from %[1]d tasks")
	tBulkDidUntag        = i18n.NewN("%d 件から「%s」を外しました", "Removed \"%[2]s\" from %[1]d task", "Removed \"%[2]s\" from %[1]d tasks")
	tBulkAlreadyUntagged = i18n.NewN("%d 件はすでに付いていない", "%d are without it already", "%d are without it already")
	tBulkAllUntagged     = i18n.New("すべてすでに「%s」が付いていません", "None has \"%s\" already")

	tBulkAskField      = i18n.NewN("%d 件の「%s」を「%s」にします", "Set \"%[2]s\" of %[1]d task to \"%[3]s\"", "Set \"%[2]s\" of %[1]d tasks to \"%[3]s\"")
	tBulkDidField      = i18n.NewN("%d 件の「%s」を「%s」にしました", "Set \"%[2]s\" of %[1]d task to \"%[3]s\"", "Set \"%[2]s\" of %[1]d tasks to \"%[3]s\"")
	tBulkAlreadyField  = i18n.NewN("%d 件はすでに「%s」", "%d have \"%s\" already", "%d have \"%s\" already")
	tBulkAllField      = i18n.New("すべてすでに「%s」が「%s」です", "All have \"%s\" \"%s\" already")
	tBulkAskUnset      = i18n.NewN("%d 件の「%s」を未設定にします", "Clear \"%[2]s\" of %[1]d task", "Clear \"%[2]s\" of %[1]d tasks")
	tBulkDidUnset      = i18n.NewN("%d 件の「%s」を未設定にしました", "Cleared \"%[2]s\" of %[1]d task", "Cleared \"%[2]s\" of %[1]d tasks")
	tBulkAlreadyUnset  = i18n.NewN("%d 件はすでに未設定", "%d already cleared", "%d already cleared")
	tBulkAllUnset      = i18n.New("すべてすでに「%s」が未設定です", "None has \"%s\" already")
	tBulkAskReplace    = i18n.NewN("%d 件の「%s」を「%s」に置き換えます（ほかの値は外れます）", "Replace \"%[2]s\" of %[1]d task with \"%[3]s\" (the other values are removed)", "Replace \"%[2]s\" of %[1]d tasks with \"%[3]s\" (the other values are removed)")
	tBulkDidReplace    = i18n.NewN("%d 件の「%s」を「%s」に置き換えました", "Replaced \"%[2]s\" of %[1]d task with \"%[3]s\"", "Replaced \"%[2]s\" of %[1]d tasks with \"%[3]s\"")
	tBulkLost          = i18n.NewN("%d 件は一覧にない値も外れます", "%d loses a value not in the list", "%d lose a value not in the list")
	tBulkNotOneProject = i18n.New("対象が 1 つのプロジェクトにそろっていないため選べません（プロジェクトを開いてください）", "Not choosable: the tasks are not in one project (open a project)")
)

// The choosers for the marked tasks (their count first).
var (
	tBulkSectionTitle    = i18n.NewN("%d 件の移動先のセクション（%s）", "Section to move %d task to (%s)", "Section to move %d tasks to (%s)")
	tBulkAssigneeTitle   = i18n.NewN("%d 件の担当者", "Assignee of %d task", "Assignee of %d tasks")
	tBulkDueTitle        = i18n.NewN("%d 件の期日", "Due date of %d task", "Due date of %d tasks")
	tBulkStartTitle      = i18n.NewN("%d 件の開始日", "Start date of %d task", "Start date of %d tasks")
	tBulkNoStart         = i18n.New("開始日なし", "No start date")
	tBulkEditFieldsTitle = i18n.NewN("%d 件のフィールドを編集", "Edit the fields of %d task", "Edit the fields of %d tasks")
	tBulkDoneTitle       = i18n.NewN("%d 件の完了 / 未完了", "Complete / reopen %d task", "Complete / reopen %d tasks")
	tBulkFieldTitle      = i18n.NewN("%d 件の%s", "%[2]s of %[1]d task", "%[2]s of %[1]d tasks")
	tBulkTagsTitle       = i18n.NewN("%d 件のタグ", "Tags of %d task", "Tags of %d tasks")
	tBulkTagTitle        = i18n.NewN("%d 件に「%s」", "\"%[2]s\" on %[1]d task", "\"%[2]s\" on %[1]d tasks")
	tBulkNoTags          = i18n.New("タグがありません（1 件のタスクで space t から作れます）", "No tags (space t on one task makes one)")
	tBulkTagNone         = i18n.New("付いていない", "on none")
	tBulkTagOn           = i18n.NewN("%d 件に付いている", "on %d task", "on %d tasks")
	tBulkTagAdd          = i18n.NewN("付ける（%d 件に）", "Add (to %d task)", "Add (to %d tasks)")
	tBulkTagRemove       = i18n.NewN("外す（%d 件から）", "Remove (from %d task)", "Remove (from %d tasks)")
	tBulkMultiNote       = i18n.New("enter/space 選ぶ  選んだ値に置き換え（足す・外すではない）", "enter/space choose  replaces with the values chosen (not add / remove)")
	tBulkMultiApply      = i18n.New("→ 選んだ値に置き換える", "→ Replace with the values chosen")
	tBulkFieldUnset      = i18n.New("（未設定にする）", "(clear)")
	tBulkMultiNoneChosen = i18n.New("選択肢を選んでから置き換えてください（すべて外すときは「未設定にする」）", "Choose options, then replace (to remove all: \"clear\")")
	tBulkListSep         = i18n.New("、", ", ")
)

// The field list (bulkedit.go editFieldsPicker) and the chooser of completion.
var (
	tNone                 = i18n.New("なし", "none")
	tEditFieldsTitle      = i18n.New("フィールドを編集（%s）", "Edit fields (%s)")
	tEditFieldsTask       = i18n.New("タスクの項目", "Task")
	tEditFieldsUnassigned = i18n.New("未割り当て", "unassigned")
	tEditFieldsDue        = i18n.New("期日", "Due")
	tEditFieldsStart      = i18n.New("開始日", "Start")
	tEditFieldsDone       = i18n.New("完了 / 未完了", "Complete / open")
	tEditFieldsComplete   = i18n.New("完了", "complete")
	tEditFieldsOpen       = i18n.New("未完了", "open")
	tEditFieldsTags       = i18n.New("タグ", "Tags")
	tEditFieldsCustom     = i18n.New("カスタムフィールド", "Custom fields")
	tEditFieldsCustomIn   = i18n.New("カスタムフィールド（%s）", "Custom fields (%s)")
	tEditFieldsGroupBasis = i18n.New("グループ分けの基準", "grouped by")
	tEditFieldsMixed      = i18n.New("ばらばら", "mixed")
	tEditFieldsAll        = i18n.New("すべて%s", "all %s")
	tDoneTitle            = i18n.New("完了 / 未完了（%s）", "Complete / reopen (%s)")
	tDoneComplete         = i18n.New("完了にする", "Complete")
	tDoneReopen           = i18n.New("未完了に戻す", "Reopen")
)
