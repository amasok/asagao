package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of a batch's approval (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch
// design-batch.md 6・7 章): its reason, how many entries, what was sent, and a batch that
// failed to be built.
var (
	tApvOps         = i18n.NewN("%d 件", "%d entry", "%d entries")
	tApvWhyHead     = i18n.New("承認してほしい理由 (%s が書いた文。asagao は中身を確かめていません)", "Why approve these (written by %s; asagao has not checked it)")
	tApvWhyMore     = i18n.New("(理由はあと %d 行。enter で全画面)", "(%d more lines of the reason: enter for the full screen)")
	tApvSentOf      = i18n.New("送った %d/%d", "sent %d/%d")
	tApvEntrySent   = i18n.New("送った", "sent")
	tApvEntryMaybe  = i18n.New("送ったかもしれない", "may have been sent")
	tApvStateBuild  = i18n.New("組み立てに失敗したまとめ (承認できません)", "batch that failed to be built (cannot be approved)")
	tApvBuildChip   = i18n.New("組み立てに失敗", "build failed")
	tApvBuildHelp   = i18n.New("このまとめは組み立ての途中で断られ、承認できません。%s で捨ててください", "This batch was refused while it was built and cannot be approved: discard it with %s")
	tApvOutsideHead = i18n.New("捨てると、次のものも消えるか、指していたセクションや選択肢が外れます:", "Discarding it removes these too, or the section or option they name from them:")
	tApvOutBackHead = i18n.New("次のものは消さずに、親のタスクと一緒にローカルに戻します:", "These are not removed: they go back to the desk with their parent task:")
	tApvOutNotKept  = i18n.New("%s（ローカルに置けないので外れます。要るなら付け直してください）", "%s (the desk cannot hold it: add it again if you need it)")
	tApvOutSomeOff  = i18n.New("%s（付いている %d 件は、ローカルに置けないので外れます。要るなら付け直してください）", "%s (the desk cannot hold %d of the things on it: add them again if you need them)")
	tApvOutTask     = i18n.New("ローカルのサブタスク「%s」(%s)  ― あなたが足したもの", "local subtask \"%s\" (%s)  ― one you added")
	tApvOutEntry    = i18n.New("%s「%s」(%s)  ― あなたが書いたもの", "%s \"%s\" (%s)  ― one you wrote")
	tApvOutOther    = i18n.New("%s「%s」(%s)  ― 承認待ち %s のもの", "%s \"%s\" (%s)  ― of approval %s")
	tApvGroup       = i18n.New("組 %s", "group %s")
)
