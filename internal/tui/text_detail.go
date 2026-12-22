package tui

import "github.com/amasok/asagao/internal/i18n"

// The detail's tabs, and the detail as verbs draws it (detailtabs.go, detailverbs.go).
var (
	tTabFields = i18n.New("項目", "Fields")
	tTabTalk   = i18n.New("会話", "Comments")
	tTabLocal  = i18n.New("ローカル", "Local")
	tTabSubs   = i18n.New("サブ", "Subtasks")
	tTabPulls  = i18n.New("PR", "PR")

	tDetailPlace       = i18n.New("場所", "Place")
	tDetailName        = i18n.New("名前", "Name")
	tDetailRest        = i18n.New("ほか", "More")
	tDetailMoreProject = i18n.New("プロジェクト", "Projects")
	tDetailSubtasksN   = i18n.New("サブタスク %s", "Subtasks %s")
	tDetailAttachN     = i18n.New("添付 %d", "Attachments %d")
	tDetailAssignedBy  = i18n.New("担当の指定", "Assigned by")
	tDetailChangedBy   = i18n.New("変えた人", "Changed by")
	tDetailPictures    = i18n.New("画像", "Images")
	tDetailPicturesN   = i18n.NewN("%d 件（%s で全画面表示）", "%d (%s: full screen)", "%d (%s: full screen)")
	tDetailCommentsN   = i18n.New("コメント %d", "Comments %d")
	tDetailNoComment   = i18n.New("コメントはまだありません", "No comments yet")
	tDetailWriteWith   = i18n.New("%s で書く", "%s: write")
	tDetailOnlyHere    = i18n.New("ローカルだけ", "Local only")
	tDetailNotInAsana  = i18n.New(" ・ Asana には出ません", " · not in Asana")
	tGitHubByWhom      = i18n.New("書いた人", "By")
	tDetailPRIs        = i18n.New("PR %s", "PR: %s")

	// An agent's change awaiting approval, under the detail (board 2-3).
	tDetailAwaits     = i18n.New("AI がこのタスクの%sを変えたいと言っています (%s で決める)", "An agent wants to change this task's %s (%s to decide)")
	tDetailAwaitsSome = i18n.New("AI の変更が承認を待っています (%s で決める)", "An agent's change awaits your approval (%s to decide)")
	tDetailAnd        = i18n.New("と", " and ")
	tDetailComma      = i18n.New("・", ", ")
	tAwaitName        = i18n.New("名前", "name")
	tAwaitNotes       = i18n.New("説明", "notes")
	tAwaitDue         = i18n.New("期日", "due date")
	tAwaitStart       = i18n.New("開始日", "start date")
	tAwaitAssignee    = i18n.New("担当", "assignee")
	tAwaitDone        = i18n.New("完了", "completion")
	tAwaitField       = i18n.New("項目", "a field")

	// The ⌂ tab (board 7-4).
	tLocalNotSent     = i18n.New("ここにあるものは Asana に送りません", "Nothing here is sent to Asana")
	tLocalThreadN     = i18n.New("発言 %d", "Comments %d")
	tLocalDoneOnly    = i18n.New("済みにできるのはサブタスクだけです", "Only a subtask can be marked done")
	tLocalChooseFirst = i18n.New("サブタスクか発言を選んでください", "Choose a subtask or a comment first")
	tLocalNoAdd       = i18n.New("元のタスクが見つからないので、足せません", "Its task is not found: nothing can be added")
	tLocalUnderTask   = i18n.New("親のタスクに付いています", "It hangs on its task")

	tChipCIPassed = i18n.New("CI 成功", "CI passed")
	tRowUnsent    = i18n.New("%s 未送信", "%s unsent")
	tRowThread    = i18n.New("会話 %d", "Comments %d")

	tTalkChooseFirst = i18n.New("消すコメントを選んでください", "Choose the comment to delete")
	tTalkChooseEdit  = i18n.New("直すコメントを選んでください", "Choose the comment to edit")
	tSubsChooseFirst = i18n.New("サブタスクを選んでください", "Choose a subtask first")
	tTalkNotYours    = i18n.New("ほかの人のコメントは直せません", "Someone else's comment cannot be edited")
	tPullChooseFirst = i18n.New("外す PR を選んでください", "Choose the pull request to unlink")
	tPullUnlinkAsk   = i18n.New("%s の結び付けを外しますか？", "Unlink %s?")
	tPullUnlinkBody  = i18n.New("GitHub の PR はそのままです", "The pull request itself does not change")
	tPullNone        = i18n.New("結び付けた PR はありません", "No pull request is linked")

	tDelSubtask = i18n.New("サブタスク「%s」", "subtask \"%s\"")
	tDelThis    = i18n.New("%sを消しますか？", "Delete %s?")

	tFootNextTab  = i18n.New("次のタブ", "next tab")
	tFootReply    = i18n.New("返事を書く", "reply")
	tFootWriteIt  = i18n.New("書く", "write")
	tFootAddLocal = i18n.New("⌂ を足す", "add ⌂")
	tFootSendIt   = i18n.New("Asana に送る", "send to Asana")
	tFootLinkIt   = i18n.New("結び付ける", "link")
	tFootUnlink   = i18n.New("外す", "unlink")
	tFootOpenIt   = i18n.New("開く", "open")
	tNavDetailTab = i18n.New("詳細のタブを切り替える", "Turn the detail's tabs")
	tCmdDetailTab = i18n.New("詳細のタブ", "The detail's tabs")
)
