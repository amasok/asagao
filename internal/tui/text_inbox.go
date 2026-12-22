package tui

import "github.com/amasok/asagao/internal/i18n"

// The inbox (inboxverbs.go, board 1-3).
var (
	tInboxCommented  = i18n.New("%s がコメント", "%s commented")
	tInboxAssigned   = i18n.New("%s があなたを担当者に", "%s assigned it to you")
	tInboxUnassigned = i18n.New("%s があなたを担当から外した", "%s unassigned you")
	tInboxCompleted  = i18n.New("%s が完了", "%s completed it")
	tInboxReopened   = i18n.New("%s が未完了に戻した", "%s reopened it")
	tInboxDue        = i18n.New("%s が期日を変更", "%s changed the due date")
	tInboxDueTo      = i18n.New("%s が期日を %s に変更", "%s changed the due date to %s")
	tInboxLiked      = i18n.New("%s がいいね", "%s liked it")
	tInboxFollower   = i18n.New("%s がフォロワーに追加", "%s added a follower")
	tInboxProject    = i18n.New("%s がプロジェクトに追加", "%s added it to a project")
	tInboxMention    = i18n.New("%s が @ で名前を書いた", "%s mentioned you")
	tInboxAttached   = i18n.New("%s がファイルを添付", "%s attached a file")

	tInboxUnreadChip  = i18n.New("未読", "Unread")
	tInboxUnreadHead  = i18n.New("未読 %d", "%d unread")
	tInboxPane        = i18n.New("通知", "Notifications")
	tInboxNewComments = i18n.New("新しいコメント", "New comments")
	tInboxReplyHere   = i18n.New("%s でそのまま返事を書けます", "%s: write a reply here")
	tInboxNotCached   = i18n.New("このタスクはまだ取得していません。enter で開くと取得します", "This task is not fetched yet: enter opens and fetches it")
	tInboxOpenFirst   = i18n.New("受信トレイの一覧では使えません。enter でタスクを開くと使えます", "Not in the inbox's list: enter opens the task, where it works")
	tInboxAllUnread   = i18n.NewN("%d 件を未読に戻しました", "Marked %d unread", "Marked %d unread")
	tInboxMarked      = i18n.NewN("%d 件に印を付けました", "Marked %d", "Marked %d")

	tFootRead   = i18n.New("既読", "read")
	tFootUnread = i18n.New("未読に戻す", "unread")
	tFootAnswer = i18n.New("返事", "reply")
)
