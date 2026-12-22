package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the keys by verb (Issue #326): the space window, what is said of keys that
// moved, the write windows and the help's tabs.

// The space window (spacewindow.go, verbkeys.go).
var (
	tMoreTitle  = i18n.New("ほかの操作", "More")
	tMoreFind   = i18n.New("名前で探す", "find by name")
	tMoreFindEg = i18n.New("名前で探す (例: 複製、メンバー、gid)", "find by name (e.g. duplicate, members, gid)")
	tMoreNone   = i18n.New("当たる操作がありません", "No action matches")
	tMoreMore   = i18n.New("↓ あと %d", "↓ %d more")
	tMoreArrows = i18n.New("「%s」はありません。↑ ↓ で選びます", "No %q here: choose with ↑ ↓")
	tMoreOff    = i18n.New("ここでは使えません", "not here")
	tMoreNeeds  = i18n.New("タスクを選ぶと使えます", "choose a task first")

	tGroupGo   = i18n.New("行き先", "Go to")
	tGroupRest = i18n.New("そのほか", "Other")
	tGroupKept = i18n.New("そのほか（今までのキーのまま）", "Other (keys as before)")

	tVerbDuplicate    = i18n.New("複製する", "Duplicate")
	tVerbTime         = i18n.New("作業時間", "Time spent")
	tVerbFromTemplate = i18n.New("テンプレートから作る", "New from a template")
	tActLinkPull      = i18n.New("PR を結び付ける", "Link a pull request")
	tVerbMembers      = i18n.New("メンバー", "Members")
	tVerbWriteStatus  = i18n.New("ステータスを書く", "Write a status")
	tVerbFields       = i18n.New("フィールド", "Fields")
	tVerbArchive      = i18n.New("アーカイブ", "Archive")
	tVerbOverview     = i18n.New("概要", "Overview")
	tVerbStatuses     = i18n.New("ステータスの一覧", "Status updates")
	tVerbTags         = i18n.New("タグの名前・色", "Tag names and colors")
	tVerbChats        = i18n.New("会話の一覧", "Conversations")
	tVerbGoals        = i18n.New("ゴール", "Goals")
	tVerbPortfolios   = i18n.New("ポートフォリオ", "Portfolios")
	tVerbReset        = i18n.New("キャッシュを初期化", "Reset local data")
	tActKeySettings   = i18n.New("キーの設定", "Key settings")
	tActPasskeys      = i18n.New("passkey", "Passkeys")
)

// Keys that moved, and keys lost to [keys] (verbkeys.go).
var (
	tMovedSubtask       = i18n.New("a のあと tab", "a, then tab")
	tMovedCommentEditor = i18n.New("c のあと ctrl+e", "c, then ctrl+e")
	tKeyMoved           = i18n.New("%s は %s に変わりました（元に戻す: [ui] keymap）", "%s is now %s (to go back: [ui] keymap)")
	tKeyLost            = i18n.New("「%s」は %s に割り当ててあるので、「%s」は space / から選んでください", "%q is bound to %s: choose %q with space /")
)

// The write windows (writewindow.go).
var (
	tAddTitle       = i18n.New("足す", "Add")
	tAddTask        = i18n.New("タスク", "Task")
	tAddSubtask     = i18n.New("サブタスク", "Subtask")
	tAddLocal       = i18n.New("ローカル", "Local")
	tAddPlace       = i18n.New("置く場所", "Place")
	tAddDue         = i18n.New("期日", "Due")
	tAddAssignee    = i18n.New("担当", "Assignee")
	tAddTags        = i18n.New("タグ", "Tags")
	tAddType        = i18n.New("種類", "Type")
	tAddNone        = i18n.New("なし", "none")
	tAddMe          = i18n.New("自分", "me")
	tAddUnder       = i18n.New("「%s」のサブタスク", "under \"%s\"")
	tAddHint        = i18n.New("日付・@名前・#タグは、書くと下の欄に入ります", "A date, @name and #tag you type go to the rows above")
	tAddLocalHint   = i18n.New("Asana には送りません。日付は、書くと下の欄に入ります", "Not sent to Asana. A date you type goes to the row above")
	tAddLocalOnly   = i18n.New("Asana には送りません", "Not sent to Asana")
	tAddNoTask      = i18n.New("サブタスクは、タスクを選んでから a で足せます", "Choose a task first to add a subtask")
	tAddUnread      = i18n.New("「%s」 %s", `"%s" %s`)
	tAddFindLater   = i18n.New("（足すときに Asana でも探します）", " (looked up in Asana when added)")
	tAddMidDue      = i18n.New("日付は最後に書くと読みます", "a date is read at the end only")
	tCommentTitle   = i18n.New("コメント", "Comment")
	tCommentToAsana = i18n.New("Asana に送る", "Send to Asana")
	tCommentToLocal = i18n.New("ローカルに置く", "Keep in Local")
	tCommentNotify  = i18n.NewN("フォロワー %d 人に通知が飛びます", "Notifies %d follower", "Notifies %d followers")
	tCommentNotify0 = i18n.New("通知が届くフォロワーはいません", "Notifies no one")
	tCommentNotifyQ = i18n.New("フォロワーに通知が飛びます", "Notifies the followers")
	tCommentLocal   = i18n.New("だれにも通知しません（Asana には送りません）", "Notifies no one (not sent to Asana)")
	tCommentHint    = i18n.New("@ で名前を呼ぶ   shift+enter 改行   ctrl+e エディタ", "@ mentions someone   shift+enter newline   ctrl+e editor")
	tCommentHintOld = i18n.New("@ で名前を呼ぶ   shift+enter 改行", "@ mentions someone   shift+enter newline")
	tCommentHintLoc = i18n.New("shift+enter 改行   ctrl+e エディタ", "shift+enter newline   ctrl+e editor")
	tCommentHintLo2 = i18n.New("shift+enter 改行", "shift+enter newline")
	tEscAgain       = i18n.New("もう一度 esc で捨てます", "Press esc again to discard")

	tFootAddOn     = i18n.New("足して続ける", "add and go on")
	tFootAddOnce   = i18n.New("足す", "add")
	tFootMarkDone  = i18n.New("済み", "done")
	tFootWhere     = i18n.New("作る場所", "where")
	tFootSendTo    = i18n.New("送り先", "where to")
	tFootSend      = i18n.New("送る", "send")
	tFootKeep      = i18n.New("置く", "keep")
	tFootQuitWrite = i18n.New("やめる", "cancel")
	tFootPutName   = i18n.New("名前を入れる", "put the name")
	tFootMore      = i18n.New("ほか", "more")
	tFootReconnect = i18n.New("つなぎ直す", "reconnect")
	tFootUnsent    = i18n.New("未送信を見る", "unsent")

	tQueuedComment = i18n.NewN("%s コメント %d 件は、つながったら送ります", "%s %d comment is sent once online", "%s %d comments are sent once online")
	tQueuedChanges = i18n.NewN("%s 変更 %d 件は、つながったら送ります", "%s %d change is sent once online", "%s %d changes are sent once online")
)

// The help (help.go).
var (
	tHelpTabHere  = i18n.New("この画面", "This screen")
	tHelpTabAll   = i18n.New("すべてのキー", "All keys")
	tHelpTabMarks = i18n.New("印と色", "Marks and colors")
	tHelpFind     = i18n.New("キーを探す", "find a key")
	tHelpWhere    = i18n.New("%s ・ %s", "%s · %s")
	tHelpDigits   = i18n.New("1〜9", "1-9")
	tHelpHead     = i18n.New("ヘルプ", "Help")
	tHelpDo       = i18n.New("する", "Do")
	tHelpSee      = i18n.New("見る", "See")
	tHelpAsk      = i18n.New("頼む・決める", "Ask and decide")
	tHelpWaiting  = i18n.New("待っているもので", "on what waits")
	tHelpNoKey    = i18n.New("当たるキーがありません", "No key matches")
	tHelpBefore   = i18n.New("今までのキー", "classic")
	tHelpNow      = i18n.New("新しいキー", "verbs")

	tHelpMoves = i18n.New("移動: j k 上下 ・ h l たたむ / 開く ・ g G 端 ・ ctrl+d/u 半ページ ・ enter 開く ・ esc 戻る ・ tab 次のペイン ・ q 終了",
		"Move: j k up / down · h l fold / open · g G ends · ctrl+d/u half a page · enter open · esc back · tab next pane · q quit")
	tHelpSettingsFile = i18n.New("設定ファイル: %s", "Settings file: %s")
	tHelpSettingsMap  = i18n.New(`[ui] keymap = "%s"   verbs（動詞ごとのキー）/ classic（今までのキー）`, `[ui] keymap = "%s"   verbs (a key per verb) / classic (the keys until now)`)
	tHelpSettingsKeys = i18n.New(`[keys] complete = "D"   操作の名前 = キー（名前は asagao keys で見られます）`, `[keys] complete = "D"   an action's name = its key (asagao keys lists the names)`)
	tHelpSettingsNote = i18n.New("書き換えたら、asagao を開き直すと効きます", "Open asagao again after changing it")
)
