package tui

import "github.com/amasok/asagao/internal/i18n"

// The words of the approvals: their tab, what one holds over the whole screen and
// the table that rewrites it (approvalverbs.go, approval_table.go).
var (
	tCmdPickAll = i18n.New("全部に印", "Mark all")

	tApvFootMark    = i18n.New("印", "mark")
	tApvFootChange  = i18n.New("書き換える", "rewrite")
	tApvFootDecide  = i18n.New("承認する", "approve")
	tApvFootMoves   = i18n.New("中身を送る", "scroll")
	tApvFootAgain   = i18n.New("この中身で承認", "approve this")
	tApvFootCheck   = i18n.New("中身を見て承認", "check, then approve")
	tApvFootAsIs    = i18n.New("この形で承認", "approve this")
	tApvFootValue   = i18n.New("値を直す", "change value")
	tApvFootAllText = i18n.New("エディタで全部", "all in editor")
	tApvFootLeave   = i18n.New("この欄は送らない", "leave field out")
	tApvFootBack    = i18n.New("戻る", "back")
	tApvFootSet     = i18n.New("決める", "set")

	tApvChangesTitle = i18n.New("変更の中身", "What it changes")
	tApvMoreVerbs    = i18n.New("↓ あと %d 行  ctrl+d で送る", "↓ %d more lines  ctrl+d scrolls")
	tApvOthers       = i18n.New("%s ほか %d 件", "%s and %d more")
	tApvAgain        = i18n.New("この中身で承認するなら、もう一度 %s", "Press %s again to approve this")
	tApvOneMarked    = i18n.New("書き換えは 1 件ずつです (V の印を外してください)", "Rewrite one approval at a time (take the marks of V off)")
	tApvDiscardTitle = i18n.NewN("%d 件の承認待ちを捨てますか?", "Discard %d approval?", "Discard %d approvals?")
	tApvDiscardBack  = i18n.New("キャッシュも元に戻します", "The cache goes back too")

	tApvTableTitle = i18n.New("送る中身", "What is sent")
	tApvColField   = i18n.New("欄", "Field")
	tApvColNow     = i18n.New("今", "Now")
	tApvColAgent   = i18n.New("AI の案", "AI's proposal")
	tApvColSend    = i18n.New("送る値", "Sent")
	tApvYouChanged = i18n.New("あなたが変えた", "changed by you")
	tApvYouAdded   = i18n.New("あなたが足した", "added by you")
	tApvLeftOut    = i18n.New("送らない", "not sent")
	tApvTakenOut   = i18n.New("外した変更 (%s で戻す)", "taken out (%s puts it back)")
	tApvTableAdd   = i18n.New("＋ 変更を足す…", "+ Add a change…")
	tApvNotSaved   = i18n.New("まだ保存していません", "not saved yet")
	tApvLines      = i18n.NewN("%d 行", "%d line", "%d lines")
	tApvTableNone  = i18n.New("なし", "none")
	tApvUntouched  = i18n.New("変えない", "unchanged")
	tApvAssignee   = i18n.New("担当", "Assignee")
	tApvHeadTask   = i18n.New("タスクを更新する", "Update the task")
	tApvHeadField  = i18n.New("項目の値を変える", "Set a custom field")

	tApvTableNote = i18n.New("%s を押すまで、何も Asana に送りません。", "Nothing is sent to Asana until you press %s.")
	tApvTableDone = i18n.NewN("%d か所を変えました。%s で送る中身を見せ、もう一度 %s を押すと承認します。それまで何も送りません。",
		"%d field changed. %s shows what is sent, %s again approves it. Nothing is sent until then.",
		"%d fields changed. %s shows what is sent, %s again approves it. Nothing is sent until then.")
	tApvDraftLeft = i18n.New("保存できていない値があります。enter で直すか、esc で捨ててください",
		"A value is not saved: fix it with enter, or drop it with esc")
	tApvKeptTable = i18n.New("ファイルを残しました。直してから e で開き直してください: %s", "The file was kept; fix it and open it again with e: %s")
	tApvDraftGone = i18n.New("保存できていない値を捨てました", "The value not saved was dropped")
	tApvNotInIt   = i18n.New("%s は、もともと送りません", "%s is not sent anyway")
	tApvNoAdd     = i18n.New("この承認には、足せる変更がありません", "Nothing can be added to this approval")
	tApvAgentBack = i18n.New("%s を AI の値に戻します…", "Putting AI's %s back…")
)
