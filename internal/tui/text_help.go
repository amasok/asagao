package tui

import "github.com/amasok/asagao/internal/i18n"

// The help's list of the marks and colors (help.go): in short what docs/tui.md's 印と色の一覧
// says of each mark of marks.go.
var markWords = []struct {
	mark  string
	means i18n.Text
}{
	{markLocal, tMarkLocal}, {markGitHub, tMarkGitHub}, {markSending, tMarkSending}, {markPending, tMarkPending},
	{markAwaiting, tMarkAwaiting}, {markConflict, tMarkConflict}, {markFailed, tMarkFailed},
	{markUnfetched, tMarkUnfetched}, {markMyTasks, tMarkMyTasks}, {markInbox, tMarkInbox}, {markRecent, tMarkRecent},
	{markDot, tMarkDot}, {markOpen, tMarkOpen}, {markDone, tMarkDone}, {markSubtasks, tMarkSubtasks},
	{markExpanded, tMarkExpanded}, {markFolded, tMarkFolded}, {markChild, tMarkChild}, {markParent, tMarkParent},
	{markLink, tMarkLink}, {markMoving, tMarkMoving}, {markMilestone, tMarkMilestone}, {markLike, tMarkLike}, {markNoLike, tMarkNoLike},
	{markSyncing, tMarkSyncing}, {markOffline, tMarkOffline}, {markWatch, tMarkWatch}, {markPull, tMarkPull},
}

var (
	tMarkLocal     = i18n.New("ローカルだけのもの（Asana には送りません）", "Local only (never sent to Asana)")
	tMarkGitHub    = i18n.New("GitHub の Project とその Item", "A GitHub Project and its items")
	tMarkSending   = i18n.New("Asana に上げている途中のローカルのタスク", "A local task being sent to Asana")
	tMarkPending   = i18n.New("まだ Asana に送っていない変更", "A change not sent to Asana yet")
	tMarkAwaiting  = i18n.New("あなたの承認を待っているエージェントの変更", "An agent's change awaiting your approval")
	tMarkConflict  = i18n.New("競合: Asana でも変わっていて、どちらを採るか選ぶ変更", "Conflict: changed in Asana too, you choose which to keep")
	tMarkFailed    = i18n.New("失敗: Asana が受け付けなかった変更", "Failed: a change Asana refused")
	tMarkUnfetched = i18n.New("まだタスクを取っていないプロジェクト", "A project whose tasks are not fetched yet")
	tMarkMyTasks   = i18n.New("マイタスク・お気に入り", "My Tasks, favorites")
	tMarkInbox     = i18n.New("受信トレイ", "The inbox")
	tMarkRecent    = i18n.New("最近の更新", "Recent changes")
	tMarkDot       = i18n.New("まとめて操作の印・未読の通知・Asana の色・同期済み", "Marked, an unread notification, an Asana color, synced")
	tMarkOpen      = i18n.New("未完了のタスク", "An incomplete task")
	tMarkDone      = i18n.New("完了したタスク", "A completed task")
	tMarkSubtasks  = i18n.New("サブタスクの数（閉じている）", "How many subtasks (folded)")
	tMarkExpanded  = i18n.New("開いているサブタスク・見出し", "Subtasks or a heading, open")
	tMarkFolded    = i18n.New("たたんだ見出し", "A folded heading")
	tMarkChild     = i18n.New("開いたサブタスク", "A subtask shown under its task")
	tMarkParent    = i18n.New("サブタスクの親", "The parent of a subtask")
	tMarkLink      = i18n.New("ローカルのプロジェクトに参照で並べた Asana のタスク", "An Asana task listed in a local project by reference")
	tMarkMoving    = i18n.New("上下に動かしている途中のタスク", "A task being moved up and down")
	tMarkMilestone = i18n.New("マイルストーン", "A milestone")
	tMarkLike      = i18n.New("いいねの数", "How many liked it")
	tMarkNoLike    = i18n.New("いいねはまだ無い", "No one liked it yet")
	tMarkSyncing   = i18n.New("同期中", "Syncing")
	tMarkOffline   = i18n.New("オフライン（Asana に届かない）", "Offline (Asana is not reached)")
	tMarkWatch     = i18n.New("見張っている（あなたの頼みごとを待っている）エージェント", "An agent that watches (waits for what you ask)")
	tMarkPull      = i18n.New("結び付いた PR の状態（[PR 要修正 2] など）", "The state of its pull requests ([PR changes 2] and so on)")
)

// What the colors say, in the same list.
var (
	tColorRed    = i18n.New("赤: 期限切れ・失敗・競合・オフライン", "red: overdue, failed, conflict, offline")
	tColorOrange = i18n.New("橙: 今日・まだ送っていないもの・あなたを待つもの", "orange: today, not sent yet, waiting for you")
	tColorBlue   = i18n.New("青: ローカルだけのもの（⌂ と一緒に出ます）", "blue: local only (always with ⌂)")
	tColorPurple = i18n.New("紫: GitHub（◇ と一緒に出ます）", "purple: GitHub (always with ◇)")
	tColorDim    = i18n.New("薄い字: 補足・完了したもの・ここでは使えないもの", "dim: details, what is done, what cannot be used here")
)

// screenTitles are the names of the screens with keys of their own (screenkeys.go).
var screenTitles = map[screenID]i18n.Text{
	screenOutbox:       tScreenOutbox,
	screenReplies:      tScreenReplies,
	screenAgents:       tScreenAgents,
	screenApprovals:    tScreenApprovals,
	screenApprovalEdit: tScreenApprovalEdit,
	screenAnchor:       tScreenAnchor,
	screenAsk:          tScreenAsk,
	screenBoard:        tScreenBoard,
	screenTimeline:     tScreenTimeline,
	screenCalendar:     tScreenCalendar,
	screenProposals:    tScreenProps,
	screenChatList:     tScreenChats,
	screenActivity:     tScreenActs,
	screenAskWait:      tScreenAskWait,
}

var (
	tScreenOutbox       = i18n.New("未送信・競合の画面", "Unsent changes and conflicts")
	tScreenApprovals    = i18n.New("承認待ちの画面", "Awaiting approval")
	tScreenApprovalEdit = i18n.New("承認待ちの書き換え", "Rewriting an approval")
	tScreenAnchor       = i18n.New("ローカルのサブタスクと会話の画面", "Local subtasks and notes")
	tScreenAsk          = i18n.New("エージェントとの会話の画面", "A conversation with the agent")
	tScreenBoard        = i18n.New("ボードの画面", "The board")
	tScreenTimeline     = i18n.New("タイムラインの画面", "The timeline")
	tScreenCalendar     = i18n.New("カレンダーの画面", "The calendar")
)

// The lines of the help's この画面 (helpVerbs).
var (
	tVerbAdd      = i18n.New("足す", "add")
	tVerbAddOn    = i18n.New("enter で続けて", "enter goes on")
	tVerbEdit     = i18n.New("直す", "edit")
	tVerbEditor   = i18n.New("エディタ", "editor")
	tVerbComment  = i18n.New("コメント", "comment")
	tVerbDone     = i18n.New("済みにする", "mark done")
	tVerbMove     = i18n.New("移す", "move")
	tVerbSection  = i18n.New("セクション", "section")
	tVerbMark     = i18n.New("印を付ける", "mark")
	tVerbMarkAll  = i18n.New("* 全部", "* all")
	tVerbFilter   = i18n.New("絞る", "filter")
	tVerbClear    = i18n.New("外す", "clear")
	tVerbView     = i18n.New("見せ方", "view")
	tVerbNextForm = i18n.New("次の形", "next layout")
	tVerbViews    = i18n.New("ビュー", "views")
	tVerbSearch   = i18n.New("検索", "search")
	tVerbHeadings = i18n.New("前後の見出し", "previous / next heading")
	tVerbWidth    = i18n.New("詳細の幅", "width of the detail")
	tVerbFold     = i18n.New("たたむ / 全部 / 開く", "fold / all / open")
	tVerbOutside  = i18n.New("外で開く", "open outside")
	tVerbBrowser  = i18n.New("ブラウザ", "browser")
	tVerbAsk      = i18n.New("エージェントに頼む", "ask the agent")
	tVerbTalks    = i18n.New("会話の一覧", "conversations")
	tVerbWaiting  = i18n.New("待っているもの", "waiting")
	tVerbGoAhead  = i18n.New("承認して送る", "approve and send")
	tVerbDrop     = i18n.New("捨てる", "drop")
	tVerbSync     = i18n.New("同期", "sync")
	tVerbMore     = i18n.New("ほかの操作", "more")
	tVerbHelp     = i18n.New("ヘルプ", "help")
)

// The names of the screens' commands (screenkeys.go).
var (
	tCmdKeepMine      = i18n.New("こちらの値で上書き（競合）", "Overwrite with mine (conflict)")
	tCmdTakeAsana     = i18n.New("Asana の値を採る（競合）", "Take Asana's value (conflict)")
	tCmdUndoChange    = i18n.New("変更を取り消す", "Discard the change")
	tCmdRetry         = i18n.New("もう一度送る（失敗）", "Send again (failed)")
	tCmdOtherTab      = i18n.New("次のタブ", "Next tab")
	tCmdPrevTab       = i18n.New("前のタブ", "Previous tab")
	tCmdCloseScreen   = i18n.New("閉じる", "Close")
	tCmdApprove       = i18n.New("承認する", "Approve")
	tCmdDrop          = i18n.New("捨てる", "Discard")
	tCmdEditApproval  = i18n.New("書き換える", "Rewrite")
	tCmdPick          = i18n.New("選ぶ / 外す", "Choose / unchoose")
	tCmdLane          = i18n.New("レーンで絞る", "Filter by lane")
	tCmdPreview       = i18n.New("中身を送る", "Scroll what it changes")
	tCmdEditAll       = i18n.New("まとめてエディタで書き換える", "Rewrite all in the editor")
	tCmdFixValue      = i18n.New("その欄の値を直す", "Change the field's value")
	tCmdDropField     = i18n.New("その欄を送らない", "Leave the field out")
	tCmdUndoField     = i18n.New("送らない欄を戻す（もう一度）", "Put a field left out back (again)")
	tCmdAddField      = i18n.New("欄や変更を足す（薄い字の欄・＋ の行）", "Add a field or a change (a dim field, the + line)")
	tCmdApproveSent   = i18n.New("送る中身を見て承認する", "See what is sent and approve")
	tCmdToApprovals   = i18n.New("一覧に戻る（書き換えは残る）", "Back to the list (what is rewritten stays)")
	tCmdMoreHere      = i18n.New("ほかの操作", "More")
	tCmdAddLocal      = i18n.New("ローカルのサブタスクを足す", "Add a local subtask")
	tCmdCommentLocal  = i18n.New("ローカルの会話に書く", "Write a local note")
	tCmdCommentEditor = i18n.New("エディタで書く", "Write in the editor")
	tCmdComplete      = i18n.New("完了 / 未完了", "Complete / reopen")
	tCmdEditLocal     = i18n.New("書き直す", "Edit")
	tCmdMoveLocal     = i18n.New("ローカルのプロジェクトへ動かす", "Move to a local project")
	tCmdSendNote      = i18n.New("Asana に送る", "Send to Asana")
	tCmdPageDown      = i18n.New("先へ送る", "Scroll on")
	tCmdTurns         = i18n.New("前 / 次のやりとり", "Previous / next turn")
	tCmdPutLocal      = i18n.New("ローカルの会話に置く", "Put in the local notes")
	tCmdProposals     = i18n.New("案を選ぶ", "Choose proposals")
	tCmdAskOn         = i18n.New("続けて聞く", "Ask on")
	tCmdNewChat       = i18n.New("新しい会話", "New conversation")
	tCmdChats         = i18n.New("会話の一覧", "Conversations")
	tCmdColumnWidth   = i18n.New("列の幅を狭く / 広く", "Narrower / wider columns")
	tCmdEndColumn     = i18n.New("最初 / 最後の列", "First / last column")
	tCmdColumn        = i18n.New("前の列 / 次の列", "Previous / next column")
	tCmdMoveCard      = i18n.New("カードを隣の列へ", "Move the card to the next column")
	tCmdPeriod        = i18n.New("前後の期間 (見えている日数)", "The days before / after those shown")
	tCmdWeek          = i18n.New("1 週間ずらす", "Shift by a week")
	tCmdDayWidth      = i18n.New("1 日の幅を狭く / 広く", "Narrower / wider days")
	tCmdToday         = i18n.New("今日へ", "To today")
	tCmdMonth         = i18n.New("前 / 次の月", "Previous / next month")
)
