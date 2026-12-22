package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of what waits for the user (waiting.go), in its four tabs.
var (
	tWaitTitle = i18n.New("待っているもの", "Waiting")
	tWaitCount = i18n.New("%d 件", "%d")

	tWaitConflicts = i18n.New("競合 %d", "conflict %d")
	tWaitFailed    = i18n.New("失敗 %d", "failed %d")

	tWaitTabApprovals   = i18n.New("承認待ち", "To approve")
	tWaitTabReplies     = i18n.New("返事待ち", "To reply")
	tWaitTabAgents      = i18n.New("AI が待っている", "AI is waiting")
	tWaitTabAgentsShort = i18n.New("AI", "AI")
	tWaitTabUnsent      = i18n.New("未送信", "Not sent")

	// (classic: the line as it was, with the two tabs new)
	tWaitClassicTabs = i18n.New("承認待ち (%s)    返事待ち (%d)    AI が待っている (%d)    未送信 (%d)    [tab で切り替え]",
		"Awaiting approval (%s)    To reply (%d)    AI is waiting (%d)    Unsent (%d)    [tab switches]")

	tWaitRepliesNote = i18n.New("AI があなたの返事を待っています。古い順。", "AI is waiting for your reply. Oldest first.")
	tWaitAgentsNote  = i18n.New("あなたが終えると、AI が次に進めます。", "AI goes on once you finish these.")
	tWaitLegend      = i18n.New("承認待ち: AI の書き込みを見て決める ・ AI が待っている: あなたが終えると AI が動ける ・ 未送信: Asana に届いていない変更",
		"To approve: decide on what AI wants to write · AI is waiting: it goes on once you finish · Not sent: changes that have not reached Asana")
	tWaitThreadOf = i18n.New("%s の ⌂ 会話", "⌂ thread of %s")
	tWaitThread   = i18n.New("⌂ 会話", "⌂ thread")

	tWaitNow   = i18n.New("今", "just now")
	tWaitMin   = i18n.New("%d 分前", "%dm ago")
	tWaitHours = i18n.New("%d 時間前", "%dh ago")
	tWaitDays  = i18n.New("%d 日前", "%dd ago")
	tWaitDay   = i18n.New("昨日", "yesterday")

	tWaitMoreItems = i18n.New("ほか %d 件", "and %d more")

	tWaitWaived     = i18n.New("返事は不要にしました（もう一度 x で戻します）", "Marked as needing no reply (x again puts it back)")
	tWaitWaivedHere = i18n.New("返事は不要にしました", "Marked as needing no reply")
	tWaitUnwaived   = i18n.New("返事待ちに戻しました", "It awaits your reply again")
	tWaitGoneOn     = i18n.New("会話が進んでいたので、印は付けていません。読み直しました", "The conversation went on: nothing was marked, and it was read again")
	tWaitOnlyAsked  = i18n.New("返事は不要にできるのは、返事待ちの発言だけです", "Only the comment awaiting your reply can be marked")
	tWaitChipWaived = i18n.New("返事は不要", "no reply needed")

	tWaitYes       = i18n.New("はい", "yes")
	tWaitStopped   = i18n.New("やめました", "Cancelled")
	tWaitNoSection = i18n.New("プロジェクトの一覧で移せます", "from its project's list")

	tFootNoReply  = i18n.New("返事は不要", "no reply needed")
	tFootThread   = i18n.New("会話を開く", "open")
	tFootDetail   = i18n.New("詳細", "detail")
	tFootWaitTabs = i18n.New("次のタブ", "next tab")

	tCmdWaitTab   = i18n.New("次 / 前のタブ", "Next / previous tab")
	tCmdReply     = i18n.New("返事を書く", "Reply")
	tCmdWaive     = i18n.New("返事は不要 / 戻す", "No reply needed / put it back")
	tCmdAskIt     = i18n.New("AI に頼む", "Ask an agent")
	tCmdOut       = i18n.New("外で開く・コピー", "Open or copy")
	tCmdSet       = i18n.New("項目を変える", "Set a field")
	tCmdMoveIt    = i18n.New("移す", "Move")
	tCmdDeleteIt  = i18n.New("消す", "Delete")
	tCmdEditTask  = i18n.New("エディタで直す", "Edit in the editor")
	tCmdCommentIt = i18n.New("コメントを書く", "Write a comment")

	tScreenReplies = i18n.New("返事待ちの画面", "To reply")
	tScreenAgents  = i18n.New("AI が待っているタスクの画面", "AI is waiting")
)
