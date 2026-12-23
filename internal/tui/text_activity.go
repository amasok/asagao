package tui

import (
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The words of ⌂ ローカルの動き in verbs (activityverbs.go, board 9-1).
var (
	tActsPane     = i18n.New("動き", "Activity")
	tActsUnseen   = i18n.NewN("見ていない変更 %d", "%d unseen change", "%d unseen changes")
	tActsNew      = i18n.New("新しい", "New")
	tActsSide     = i18n.New("変わったところ", "What changed")
	tActsGone     = i18n.New("消えています", "It is gone")
	tActsDeleted  = i18n.New("消しました。%s で戻せます", "Deleted. %s puts it back")
	tActsUndoHere = i18n.New("消したものは %s で戻せます", "%s puts back what was deleted")
	tActsNoBefore = i18n.New("前の形は残していません。今の値:", "What it was before is not kept. Now:")
	tActsState    = i18n.New("状態", "State")
	tActsOpen     = i18n.New("まだ", "Open")
	tActsDone     = i18n.New("済み", "Done")
	tActsNotes    = i18n.New("説明", "Notes")

	// a change put back to what it was (activityundo.go, Issue #329)
	tActsUndoThis    = i18n.New("%s で前の値に戻せます", "%s puts it back to what it was before")
	tActsWas         = i18n.New("前: ", "was: ")
	tActsIs          = i18n.New("今: ", "now: ")
	tActsLater       = i18n.New("このあとも変わっています", "Changed again since")
	tActsTooBig      = i18n.New("長いので前の形は残していません", "Too long: what it was before is not kept")
	tActsAuthorOnly  = i18n.New("書いた人だけが直せます", "Only who wrote it can change it")
	tActsOnlyThese   = i18n.New("戻せるのは、消したものと、変えた欄だけです", "Only what was deleted, or a field that was changed, can be put back")
	tActsNotKept     = i18n.New("前の形は残していないので、戻せません", "What it was before is not kept, so it cannot be put back")
	tActsUndoAsk     = i18n.New("「%s」を前の値に戻しますか？", "Put \"%s\" back to what it was before?")
	tActsUndoWhat    = i18n.New("%s戻します。", "This puts back %s.")
	tActsUndoDate    = i18n.New("%sを %s に", "%s (to %s)")
	tActsUndoValue   = i18n.New("%sを「%s」に", "%s (to \"%s\")")
	tActsUndoText    = i18n.New("%sを前の文に", "%s (to the earlier text)")
	tActsUndoEmpty   = i18n.New("%sを空に", "%s (to nothing)")
	tActsLaterStays  = i18n.New("%sは、このあとも変わっているので戻しません。", "Changed again since, so left as it is now: %s.")
	tActsBigStays    = i18n.New("%sは、長いので前の形を残していません。", "Too long, so what it was is not kept: %s.")
	tActsUndone      = i18n.New("「%s」の%sを戻しました。", "Put back in \"%s\": %s.")
	tActsLaterStayed = i18n.New("%sは、このあとも変わっているので戻しませんでした。", "Changed again since, so left as it is: %s.")
	tActsName        = i18n.New("名前", "Name")
	tActsAssignee    = i18n.New("担当", "Assignee")
	tActsText        = i18n.New("発言", "Comment")
	tActsFieldSep    = i18n.New("・", ", ")
	tFootUndo        = i18n.New("元に戻す", "undo")

	tActsNoTalk     = i18n.New("返事を書けるのは、発言か、ローカルの会話のあるタスクの動きだけです", "Only a comment, or a task with a local conversation, can be replied to")
	tActsNoTask     = i18n.New("この動きには、開けるタスクがありません", "This change has no task to open")
	tActsPickOne    = i18n.New("動きの行を選んでください", "Choose a change first")
	tActsSeen       = i18n.New("ここまで見たことにしました", "Seen up to here")
	tActsSeenBefore = i18n.New("もう見たことにしてあります", "Seen already")
	tActsNarrowed   = i18n.New("合う動きがありません（f で変えます）", "No change matches (f changes it)")

	tFootSeen     = i18n.New("見た", "seen")
	tFootUndelete = i18n.New("消したものを戻す", "put back")

	tActsWho     = i18n.New("だれが", "By")
	tActsAll     = i18n.New("全部", "Everyone")
	tActsAI      = i18n.New("AI", "AI")
	tActsMe      = i18n.New("自分", "Me")
	tActsOnlyNew = i18n.New("新しいものだけ", "Only new ones")
	tActsNow     = i18n.New("今", "now")
	tActsNote    = i18n.New("覚えません。ほかの場所を開くと、全部に戻ります", "Not remembered: opening another place shows everything again")

	tCmdSeen      = i18n.New("この動きと、これより古いものを見たことにする", "Mark this change and the older ones seen")
	tCmdPutBack   = i18n.New("消したものか、変えた欄を元に戻す", "Put back what was deleted, or the fields that were changed")
	tCmdReplyHere = i18n.New("返事を書く (ローカルだけ)", "Reply (local only)")
	tCmdWhose     = i18n.New("だれの動きかと、新しいものだけかで絞る", "Filter by who made it, or to the new ones")
	tScreenActs   = i18n.New("ローカルの動きの画面", "Local activity")

	tActsCreateTask     = i18n.New("足した", "added")
	tActsUpdateTask     = i18n.New("変えた", "changed")
	tActsCompleteTask   = i18n.New("済みにした", "completed")
	tActsReopenTask     = i18n.New("まだに戻した", "reopened")
	tActsMoveTask       = i18n.New("移した", "moved")
	tActsSetParent      = i18n.New("親を変えた", "changed the parent")
	tActsDeleteTask     = i18n.New("消した", "deleted")
	tActsAddComment     = i18n.New("発言を書いた", "commented")
	tActsEditComment    = i18n.New("発言を直した", "edited a comment")
	tActsDeleteComment  = i18n.New("発言を消した", "deleted a comment")
	tActsDeleteAnchored = i18n.New("付けたものを全部消した", "deleted all that hung on it")
	tActsCreateProject  = i18n.New("プロジェクトを作った", "created the project")
	tActsUpdateProject  = i18n.New("プロジェクトを変えた", "changed the project")
	tActsDeleteProject  = i18n.New("プロジェクトを消した", "deleted the project")
	tActsCreateSection  = i18n.New("セクションを足した", "added the section")
	tActsRenameSection  = i18n.New("セクションの名前を変えた", "renamed the section")
	tActsMoveSection    = i18n.New("セクションを並べ替えた", "moved the section")
	tActsDeleteSection  = i18n.New("セクションを消した", "deleted the section")
	tActsRestore        = i18n.New("戻した", "put back")
)

// actsFields are the names of the fields a change can be put back of.
var actsFields = map[string]i18n.Text{
	readmodel.DeskFieldName:      tActsName,
	readmodel.DeskFieldCompleted: tActsState,
	readmodel.DeskFieldDueOn:     tPropDue,
	readmodel.DeskFieldStartOn:   tEditFieldsStart,
	readmodel.DeskFieldAssignee:  tActsAssignee,
	readmodel.DeskFieldNotes:     tActsNotes,
	readmodel.DeskFieldText:      tActsText,
}

// actsDid is what a change did, as a sentence says it (board 9-1); the other actions are
// said as in classic (deskActivityVerb).
var actsDid = map[desk.Action]i18n.Text{
	desk.ActionCreateTask:     tActsCreateTask,
	desk.ActionUpdateTask:     tActsUpdateTask,
	desk.ActionCompleteTask:   tActsCompleteTask,
	desk.ActionReopenTask:     tActsReopenTask,
	desk.ActionMoveTask:       tActsMoveTask,
	desk.ActionSetParent:      tActsSetParent,
	desk.ActionDeleteTask:     tActsDeleteTask,
	desk.ActionAddComment:     tActsAddComment,
	desk.ActionEditComment:    tActsEditComment,
	desk.ActionDeleteComment:  tActsDeleteComment,
	desk.ActionDeleteAnchored: tActsDeleteAnchored,
	desk.ActionCreateProject:  tActsCreateProject,
	desk.ActionUpdateProject:  tActsUpdateProject,
	desk.ActionDeleteProject:  tActsDeleteProject,
	desk.ActionCreateSection:  tActsCreateSection,
	desk.ActionRenameSection:  tActsRenameSection,
	desk.ActionMoveSection:    tActsMoveSection,
	desk.ActionDeleteSection:  tActsDeleteSection,
	desk.ActionRestore:        tActsRestore,
}
