package tui

import (
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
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

	tActsOnlyDeleted = i18n.New("戻せるのは消したものだけです", "Only what was deleted can be put back")
	tActsNoTalk      = i18n.New("返事を書けるのは、発言か、ローカルの会話のあるタスクの動きだけです", "Only a comment, or a task with a local conversation, can be replied to")
	tActsNoTask      = i18n.New("この動きには、開けるタスクがありません", "This change has no task to open")
	tActsPickOne     = i18n.New("動きの行を選んでください", "Choose a change first")
	tActsSeen        = i18n.New("ここまで見たことにしました", "Seen up to here")
	tActsSeenBefore  = i18n.New("もう見たことにしてあります", "Seen already")
	tActsNarrowed    = i18n.New("合う動きがありません（f で変えます）", "No change matches (f changes it)")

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
	tCmdPutBack   = i18n.New("消したものを戻す", "Put back what was deleted")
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
